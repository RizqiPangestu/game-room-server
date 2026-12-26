package snackrumble

import (
	"crypto/rand"
	mathrand "math/rand/v2"
	"sync"
	"time"

	"github.com/RizqiPangestu/game-room-server/internal/core/port"
)

type player struct {
	token    string
	nickname string
	hero     int
	client   port.Client
	score    int
	gained   int
	ready    bool
	total    int
	// The final score of this round is in, or the player joined during the round and sits it out.
	finished bool
	// Running while the player is disconnected.
	drop timer
}

// timer can be cancelled safely: a callback already waiting for the room's lock does nothing once the timer was
// stopped or set again.
type timer struct {
	t   *time.Timer
	gen uint64
}

// room is up to six players and their match. It lives in memory only. Every exported method takes the lock;
// everything else runs with it held.
type room struct {
	mu             sync.Mutex
	cfg            Config
	code           string
	closedCallback func()
	closed         bool

	players [maxPlayers]*player
	host    port.Seat
	rounds  int
	phase   string
	match   int
	// The current round, from 1, and the minigames of this match in order.
	round int
	deck  []minigame
	seed  int32

	phaseTimer timer
	phaseEnds  time.Time
	idle       timer
}

func newRoom(cfg Config, code string, closed func()) *room {
	r := &room{cfg: cfg, code: code, closedCallback: closed, rounds: roundOptions[0], phase: phaseLobby}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.touch()
	return r
}

func (r *room) setTimer(tm *timer, d time.Duration, run func()) {
	stopTimer(tm)
	gen := tm.gen
	tm.t = time.AfterFunc(d, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if !r.closed && tm.gen == gen {
			run()
		}
	})
}

func stopTimer(tm *timer) {
	if tm.t != nil {
		tm.t.Stop()
		tm.t = nil
	}

	tm.gen++
}

// touch restarts the idle clock.
func (r *room) touch() {
	r.setTimer(&r.idle, r.cfg.Idle, func() {
		r.close(byeIdle)
	})
}

/* ---------------------------------------------------------------- players */

// Join implements port.Room. Someone who joins during a match plays from the next round.
func (r *room) Join(client port.Client, message port.Message[clientMessage], _ Profile) (port.Seat, bool) {
	body, ok := message.Body.(enterMessage)
	if !ok {
		return 0, false
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	seat := -1
	for i, p := range r.players {
		if p == nil {
			seat = i
			break
		}
	}

	if seat < 0 || r.closed {
		return 0, false
	}

	p := &player{token: rand.Text(), nickname: body.Nickname, hero: body.Hero, client: client, finished: r.phase != phaseHowTo}
	r.players[seat] = p
	r.touch()
	client.Send(welcomeMessage{Type: "welcome", Token: p.token, Code: r.code})
	r.broadcast()
	return seat, true
}

// Rejoin implements port.Room. A second connection with the same token takes over from the first.
func (r *room) Rejoin(client port.Client, token string) (port.Seat, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return 0, false
	}

	for seat, p := range r.players {
		if p == nil || p.token != token {
			continue
		}

		stopTimer(&p.drop)
		old := p.client
		p.client = client
		if old != nil {
			old.Bye(byeReplaced)
		}

		r.touch()
		client.Send(welcomeMessage{Type: "welcome", Token: token, Code: r.code})
		r.broadcast()
		return seat, true
	}

	return 0, false
}

// Disconnect implements port.Room: the player has some time to come back.
func (r *room) Disconnect(seat port.Seat, client port.Client) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.players[seat]
	if r.closed || p == nil || p.client != client {
		return
	}

	p.client = nil
	r.setTimer(&p.drop, r.cfg.Reconnect, func() {
		r.remove(seat)
	})

	r.broadcast()
	r.goOnIfDone()
}

// remove lets a player go for good. A match needs at least two players to go on.
func (r *room) remove(seat port.Seat) {
	stopTimer(&r.players[seat].drop)
	r.players[seat] = nil
	left := 0
	for i := maxPlayers - 1; i >= 0; i-- {
		if r.players[i] == nil {
			continue
		}

		left++
		if r.players[r.host] == nil {
			r.host = i
		}
	}

	if left == 0 {
		r.close("")
		return
	}

	if left < minPlayers && r.phase != phaseLobby && r.phase != phaseOver {
		r.endMatch()
		return
	}

	r.broadcast()
	r.goOnIfDone()
}

/* ---------------------------------------------------------------- messages */

// Handle implements port.Room.
func (r *room) Handle(seat port.Seat, message port.Message[clientMessage]) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.players[seat]
	if r.closed || p == nil {
		return
	}

	r.touch()
	switch body := message.Body.(type) {
	case roundsMessage:
		if seat == r.host && r.phase == phaseLobby {
			r.rounds = body.Rounds
			r.broadcast()
		}

	case startMessage:
		if seat == r.host && r.phase == phaseLobby && r.connected() >= minPlayers {
			r.startMatch()
		}

	case readyMessage:
		if r.phase != phaseHowTo || body.Round != r.round || p.ready {
			return
		}

		p.ready = true
		r.broadcast()
		r.goOnIfDone()
	case scoreMessage:
		if r.phase != phasePlaying || body.Round != r.round || p.finished {
			return
		}

		p.score, p.finished = body.Score, body.Final
		r.sendScores()
		r.goOnIfDone()
	case againMessage:
		if seat == r.host && r.phase == phaseOver {
			r.phase = phaseLobby
			r.broadcast()
		}

	case leaveMessage:
		client := p.client
		r.remove(seat)
		if client != nil {
			client.Bye(byeLeft)
		}
	}
}

func (r *room) connected() int {
	n := 0
	for _, p := range r.players {
		if p != nil && p.client != nil {
			n++
		}
	}

	return n
}

/* ---------------------------------------------------------------- the match */

func (r *room) startMatch() {
	r.match++
	r.round = 0
	r.deck = append([]minigame(nil), minigames...)
	mathrand.Shuffle(len(r.deck), func(i, j int) {
		r.deck[i], r.deck[j] = r.deck[j], r.deck[i]
	})

	for _, p := range r.players {
		if p != nil {
			p.total = 0
		}
	}

	r.nextRound()
}

func (r *room) nextRound() {
	r.round++
	r.seed = mathrand.Int32()
	for _, p := range r.players {
		if p != nil {
			p.score, p.gained, p.ready, p.finished = 0, 0, false, false
		}
	}

	r.enter(phaseHowTo, r.cfg.HowTo, r.countDown)
}

func (r *room) countDown() {
	r.enter(phaseIntro, r.cfg.Intro, r.play)
}

func (r *room) play() {
	r.enter(phasePlaying, r.deck[r.round-1].play+r.cfg.Grace, r.endRound)
}

// enter starts a phase and says what happens when its time is up.
func (r *room) enter(phase string, length time.Duration, next func()) {
	r.phase = phase
	r.phaseEnds = time.Now().Add(length)
	r.setTimer(&r.phaseTimer, length, next)
	r.broadcast()
}

// goOnIfDone moves on early once everyone is ready, or everyone still connected has sent a final score. Someone who
// lost connection while reading how to play keeps their say until they're removed, so a reload doesn't skip it.
func (r *room) goOnIfDone() {
	if r.phase != phaseHowTo && r.phase != phasePlaying {
		return
	}

	for _, p := range r.players {
		if p == nil {
			continue
		}

		if r.phase == phaseHowTo && !p.ready || r.phase == phasePlaying && p.client != nil && !p.finished {
			return
		}
	}

	if r.phase == phaseHowTo {
		r.countDown()
		return
	}

	r.endRound()
}

func (r *room) endRound() {
	var scores [maxPlayers]int
	for i, p := range r.players {
		if p != nil {
			scores[i] = p.score
		}
	}

	points := award(scores[:])
	for i, p := range r.players {
		if p != nil {
			p.gained = points[i]
			p.total += points[i]
		}
	}

	next := r.nextRound
	if r.round >= r.rounds {
		next = r.endMatch
	}

	r.enter(phaseResults, r.cfg.Results, next)
}

func (r *room) endMatch() {
	stopTimer(&r.phaseTimer)
	r.phase = phaseOver
	r.broadcast()
}

/* ---------------------------------------------------------------- sending */

func (r *room) sendScores() {
	message := scoresMessage{Type: "scores"}
	for i, p := range r.players {
		if p != nil {
			message.Scores[i] = p.score
		}
	}

	for _, p := range r.players {
		if p != nil && p.client != nil {
			p.client.Send(message)
		}
	}
}

func (r *room) broadcast() {
	view := roomView{Code: r.code, Phase: r.phase, Host: r.host, Rounds: r.rounds, Match: r.match, Round: r.round}
	if r.phase != phaseLobby && r.phase != phaseOver {
		view.Game = r.deck[r.round-1].id
		view.Seed = r.seed
		view.PlayMS = r.deck[r.round-1].play.Milliseconds()
		view.TimeLeft = max(0, time.Until(r.phaseEnds).Milliseconds())
	}

	for i, p := range r.players {
		if p == nil {
			continue
		}

		view.Players[i] = &playerView{
			Nickname:  p.nickname,
			Hero:      p.hero,
			Connected: p.client != nil,
			Ready:     p.ready,
			Finished:  p.finished,
			Score:     p.score,
			Gained:    p.gained,
			Total:     p.total,
		}
	}

	for i, p := range r.players {
		if p != nil && p.client != nil {
			view.You = i
			p.client.Send(roomMessage{Type: "room", Room: view})
		}
	}
}

// Close implements port.Room.
func (r *room) Close(reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.close(reason)
}

func (r *room) close(reason string) {
	if r.closed {
		return
	}

	r.closed = true
	stopTimer(&r.phaseTimer)
	stopTimer(&r.idle)
	for i, p := range r.players {
		if p == nil {
			continue
		}

		stopTimer(&p.drop)
		if p.client != nil && reason != "" {
			p.client.Bye(reason)
		}

		r.players[i] = nil
	}

	// Not while holding the lock: the hub takes its own lock to forget the room.
	go r.closedCallback()
}
