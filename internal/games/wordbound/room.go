package wordbound

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/RizqiPangestu/game-room-server/internal/core/port"
)

type player struct {
	token    string
	nickname string
	hero     HeroID
	// A logged-in player; refreshed from the account each time they get ready.
	account *Profile
	// Getting ready while the account is being read.
	checking bool
	client   port.Client
	ready    bool
	// Turns missed in a row.
	missed int
	// Running while the player is disconnected.
	drop timer
}

type match struct {
	id    int
	round int
	wins  [2]int
	stage StageID
	first Seat
	state Round
	// Kept with the match, so its result still shows after a player has left.
	names    [2]string
	heroes   [2]HeroID
	loadouts [2]Loadout
	// Gold each player put in, and whose accounts pay; 0 and nil for a free match.
	bet         int
	bettors     *[2]string
	roundWinner *Seat
	roundEnd    *string
	winner      *Seat
}

var lastMatchID atomic.Int64

// timer is a time.AfterFunc that can be cancelled safely: a callback that already started waiting for the
// room's lock does nothing once the timer was stopped or set again.
type timer struct {
	t   *time.Timer
	gen uint64
}

func (r *room) setTimer(tm *timer, d time.Duration, run func()) {
	r.stopTimer(tm)
	gen := tm.gen
	tm.t = time.AfterFunc(d, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.closed || tm.gen != gen {
			return
		}

		run()
	})
}

func (r *room) stopTimer(tm *timer) {
	if tm.t != nil {
		tm.t.Stop()
		tm.t = nil
	}

	tm.gen++
}

// room is two players and the match they're in. It lives in memory only: if the server stops, so does the
// match. Every exported method takes the lock; everything else runs with it held.
type room struct {
	mu             sync.Mutex
	game           *Game
	code           string
	lang           Lang
	bestOf         int
	dict           *Dictionary
	cfg            Config
	closedCallback func()

	players [2]*player
	host    Seat
	bet     int
	phase   string
	match   *match
	// The turn clock, or the pause between rounds. timerOn stays true after it fires, until it's cleared.
	turnTimer timer
	timerOn   bool
	timerEnds time.Time
	idle      timer
	closed    bool
}

func newRoom(g *Game, code string, lang Lang, bestOf int, closed func()) *room {
	r := &room{
		game:           g,
		code:           code,
		lang:           lang,
		bestOf:         bestOf,
		dict:           g.dicts[lang],
		cfg:            g.cfg,
		closedCallback: closed,
		phase:          phaseLobby,
	}

	r.mu.Lock()
	r.touch()
	r.mu.Unlock()
	return r
}

func (r *room) rng() float64 {
	return r.game.rng()
}

func newToken() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}

	return hex.EncodeToString(b[:])
}

/* ---------------------------------------------------------------- players */

// Join implements port.Room: takes the free seat.
func (r *room) Join(client port.Client, message port.Message[clientMessage], account *Profile) (Seat, bool) {
	var nickname string
	var hero HeroID
	switch body := message.Body.(type) {
	case createMessage:
		nickname, hero = body.Nickname, body.Hero
	case joinMessage:
		nickname, hero = body.Nickname, body.Hero
	default:
		return 0, false
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	seat := -1
	if r.players[0] == nil {
		seat = 0
	} else if r.players[1] == nil {
		seat = 1
	}

	if seat < 0 || r.closed {
		return 0, false
	}

	// A logged-in player fights as their adventure's hero; only guests pick one.
	if account != nil {
		hero = account.Hero
	}

	p := &player{token: newToken(), nickname: nickname, hero: hero, account: account, client: client}
	r.players[seat] = p
	if r.players[other(seat)] == nil {
		r.host = seat
	}

	if r.phase == phaseOver {
		// Someone new: the last match, and the board in it, belonged to the player who left.
		r.phase = phaseLobby
		r.match = nil
	}

	r.touch()
	client.Send(welcomeMessage{Type: "welcome", Token: p.token, Code: r.code})
	r.broadcast(nil)
	return seat, true
}

// Rejoin implements port.Room: gives a returning player their seat back. A second connection with the same token
// takes over from the first.
func (r *room) Rejoin(client port.Client, token string) (Seat, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	seat := -1
	for s, p := range r.players {
		if p != nil && p.token == token {
			seat = s
			break
		}
	}

	if seat < 0 || r.closed {
		return 0, false
	}

	p := r.players[seat]
	r.stopTimer(&p.drop)
	old := p.client
	p.client = client
	if old != nil {
		old.Bye(byeReplaced)
	}

	r.touch()
	client.Send(welcomeMessage{Type: "welcome", Token: token, Code: r.code})
	r.broadcast(nil)
	return seat, true
}

// Disconnect implements port.Room: the player has some time to come back.
func (r *room) Disconnect(seat Seat, client port.Client) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.players[seat]
	if p == nil || p.client != client {
		return
	}

	p.client = nil
	p.ready = false
	r.setTimer(&p.drop, r.cfg.Reconnect, func() {
		r.remove(seat, endDisconnected)
	})

	r.broadcast(nil)
}

// remove lets a player go for good. During a match the other one wins.
func (r *room) remove(seat Seat, how string) {
	p := r.players[seat]
	if p == nil {
		return
	}

	r.stopTimer(&p.drop)
	r.players[seat] = nil
	if r.host == seat {
		r.host = other(seat)
	}

	if r.phase == phasePlaying || r.phase == phaseBreak {
		r.endMatch(other(seat), how)
	}

	rest := r.players[other(seat)]
	if rest == nil {
		r.close("")
		return
	}

	rest.ready = false
	r.broadcast(nil)
}

/* ---------------------------------------------------------------- messages */

// Handle implements port.Room.
func (r *room) Handle(seat Seat, message port.Message[clientMessage]) {
	r.mu.Lock()
	defer r.mu.Unlock()
	p := r.players[seat]
	if p == nil {
		return
	}

	r.touch()
	between := r.phase == phaseLobby || r.phase == phaseOver
	switch body := message.Body.(type) {
	case bestOfMessage:
		if seat != r.host || !between {
			return
		}

		r.bestOf = body.BestOf
		// The other player agreed to the old rules, so they have to confirm again.
		r.unready()
		r.broadcast(nil)
	case betMessage:
		if seat != r.host || !between {
			return
		}

		if body.Bet > 0 && !r.game.accounts.Enabled() {
			r.sendError(p, errBet)
			return
		}

		r.bet = body.Bet
		r.unready()
		r.broadcast(nil)
	case heroMessage:
		if !between || p.ready || p.account != nil {
			return
		}

		p.hero = body.Hero
		r.broadcast(nil)
	case readyMessage:
		if !between || p.checking {
			return
		}

		if !body.Ready {
			p.ready = false
			r.broadcast(nil)
			return
		}

		if p.account != nil {
			r.refreshThenReady(p)
			return
		}

		r.getReady(p)
	case wordMessage:
		r.act(seat, func() (Step, string) {
			check := checkWord(r.current(), seat, body.Tiles, r.dict)
			if check != wordOK {
				return Step{}, check
			}

			return playWord(r.current(), body.Tiles, r.dict, r.rng), ""
		})

	case swapMessage:
		r.act(seat, func() (Step, string) {
			return swapLetters(r.current(), r.dict, r.rng), ""
		})

	case leaveMessage:
		client := p.client
		r.remove(seat, endLeft)
		if client != nil {
			client.Bye(byeLeft)
		}
	}
}

func (r *room) unready() {
	for _, p := range r.players {
		if p != nil {
			p.ready = false
		}
	}
}

func (r *room) sendError(p *player, err string) {
	if p.client != nil {
		p.client.Send(errorMessage{Type: "error", Error: err})
	}
}

func (r *room) seated(p *player) bool {
	return r.players[0] == p || r.players[1] == p
}

// refreshThenReady reads the account again, so the stats, charms, pet and gold are the ones it has now.
func (r *room) refreshThenReady(p *player) {
	auth := p.account.Auth
	p.checking = true
	go func() {
		info, _ := r.game.LoadPlayer(context.Background(), auth)
		r.mu.Lock()
		defer r.mu.Unlock()
		p.checking = false
		if r.closed || !r.seated(p) || !(r.phase == phaseLobby || r.phase == phaseOver) {
			return
		}

		if info != nil {
			p.account = info
			p.hero = info.Hero
		}

		r.getReady(p)
	}()
}

// getReady: a gold match needs an account with enough gold.
func (r *room) getReady(p *player) {
	if r.bet > 0 && (p.account == nil || p.account.Gold < float64(r.bet)) {
		r.sendError(p, errBet)
		return
	}

	p.ready = true
	if r.players[0] != nil && r.players[0].ready && r.players[1] != nil && r.players[1].ready {
		r.startMatch()
		return
	}

	r.broadcast(nil)
}

func (r *room) current() Round {
	if r.match == nil {
		panic("wordbound: no match")
	}

	return r.match.state
}

func (r *room) act(seat Seat, play func() (Step, string)) {
	p := r.players[seat]
	if r.phase != phasePlaying || r.current().Turn != seat {
		r.sendError(p, errNotYourTurn)
		return
	}

	step, err := play()
	if err != "" {
		r.sendError(p, err)
		return
	}

	p.missed = 0
	r.applyStep(step)
}

/* ---------------------------------------------------------------- match */

func (r *room) startMatch() {
	a, b := r.players[0], r.players[1]
	a.ready, b.ready = false, false
	first := r.coin()
	heroes := [2]HeroID{a.hero, b.hero}
	loadouts := [2]Loadout{loadoutOf(a), loadoutOf(b)}
	var bettors *[2]string
	if r.bet > 0 && a.account != nil && b.account != nil {
		bettors = &[2]string{a.account.Username, b.account.Username}
	}

	bet := 0
	if bettors != nil {
		bet = r.bet
	}

	id := int(lastMatchID.Add(1))
	stage := stages[int(math.Floor(r.rng()*float64(len(stages))))]
	r.match = &match{
		id:       id,
		round:    1,
		stage:    stage,
		first:    first,
		state:    createRound(heroes, first, r.dict, r.lang, r.rng, loadouts),
		names:    [2]string{a.nickname, b.nickname},
		heroes:   heroes,
		loadouts: loadouts,
		bet:      bet,
		bettors:  bettors,
	}

	r.startRound()
}

func loadoutOf(p *player) Loadout {
	if p.account != nil {
		return p.account.Loadout
	}

	return noLoadout()
}

func (r *room) nextRound(first Seat) {
	m := *r.match
	m.id = int(lastMatchID.Add(1))
	m.round++
	m.first = first
	m.state = createRound(m.heroes, first, r.dict, r.lang, r.rng, m.loadouts)
	m.roundWinner = nil
	m.roundEnd = nil
	r.match = &m
	r.startRound()
}

func (r *room) coin() Seat {
	if r.rng() < 0.5 {
		return 0
	}

	return 1
}

func (r *room) startRound() {
	for _, p := range r.players {
		if p != nil {
			p.missed = 0
		}
	}

	r.phase = phasePlaying
	r.startTurn()
	r.broadcast(nil)
}

func (r *room) startTurn() {
	r.setClock(r.cfg.Turn+r.cfg.Animation, r.timeUp)
}

func (r *room) timeUp() {
	seat := r.current().Turn
	p := r.players[seat]
	if p != nil {
		p.missed++
		if p.missed >= r.cfg.MaxMissedTurns {
			r.endMatch(other(seat), endIdle)
			r.broadcast([]Event{SkipEvent{Type: "skip", Target: seat, Reason: "timeout"}})
			return
		}
	}

	r.applyStep(skipTurn(r.current(), r.dict, r.rng))
}

func (r *room) applyStep(step Step) {
	r.match.state = step.Round
	if step.Round.Winner == noWinner {
		r.startTurn()
	} else {
		r.endRound(step.Round.Winner)
	}

	r.broadcast(step.Events)
}

func (r *room) endRound(winner Seat) {
	m := r.match
	m.wins[winner]++
	if float64(m.wins[winner]) > float64(r.bestOf)/2 {
		r.endMatch(winner, endKO)
		return
	}

	m.roundWinner = &winner
	ko := endKO
	m.roundEnd = &ko
	r.phase = phaseBreak
	// Round 1 is random, round 2 goes to the other player, a deciding round 3 is random again.
	var first Seat
	if m.round == 1 {
		first = other(m.first)
	} else {
		first = r.coin()
	}

	r.setClock(r.cfg.Break, func() {
		r.nextRound(first)
	})
}

func (r *room) endMatch(winner Seat, how string) {
	m := r.match
	m.roundWinner = &winner
	m.roundEnd = &how
	m.winner = &winner
	r.phase = phaseOver
	r.clearClock()
	if m.bettors != nil {
		r.settle(*m.bettors, m.bet, winner)
	}
}

// settle pays a gold match: the loser's bet goes to the winner, who also keeps their own.
func (r *room) settle(bettors [2]string, bet int, winner Seat) {
	accounts := r.game.accounts
	go func() {
		ctx := context.Background()
		loser := other(winner)
		pay := func(username string, delta float64) *float64 {
			gold, err := accounts.AddGold(ctx, username, delta)
			if err != nil {
				return nil
			}

			return &gold
		}

		lost := pay(bettors[loser], -float64(bet))
		won := pay(bettors[winner], float64(bet))
		gold := [2]*float64{lost, won}
		if winner == 0 {
			gold = [2]*float64{won, lost}
		}

		r.mu.Lock()
		defer r.mu.Unlock()
		for seat, p := range r.players {
			if p == nil || p.account == nil || p.account.Username != bettors[seat] {
				continue
			}

			if gold[seat] != nil {
				p.account.Gold = *gold[seat]
			}

			if p.client != nil {
				p.client.Send(settledMessage{Type: "settled", Gold: gold[seat], Won: seat == winner, Bet: bet})
			}
		}

		if !r.closed {
			r.broadcast(nil)
		}
	}()
}

func (r *room) setClock(d time.Duration, run func()) {
	r.timerOn = true
	r.timerEnds = time.Now().Add(d)
	r.setTimer(&r.turnTimer, d, run)
}

func (r *room) clearClock() {
	r.stopTimer(&r.turnTimer)
	r.timerOn = false
}

/* ---------------------------------------------------------------- views */

func (r *room) broadcast(events []Event) {
	for seat, p := range r.players {
		if p == nil || p.client == nil {
			continue
		}

		// A reshuffle would tell the other player how bad this board is.
		visible := []Event{}
		for _, e := range events {
			if s, ok := e.(SimpleEvent); ok && s.Type == "reshuffle" && s.By != seat {
				continue
			}

			visible = append(visible, e)
		}

		p.client.Send(roomMessage{Type: "room", Room: r.view(seat), Events: visible})
	}
}

// view is what one player may see. The other player's board never leaves the server.
func (r *room) view(seat Seat) RoomView {
	var players [2]*PlayerView
	for s, p := range r.players {
		if p == nil {
			continue
		}

		v := &PlayerView{Nickname: p.nickname, Hero: p.hero, Ready: p.ready, Connected: p.client != nil, Account: p.account != nil, Loadout: loadoutOf(p)}
		// Only your own gold is shown.
		if s == seat && p.account != nil {
			gold := p.account.Gold
			v.Gold = &gold
		}

		players[s] = v
	}

	var mv *MatchView
	if r.match != nil {
		mv = r.matchView(r.match, seat)
	}

	return RoomView{Code: r.code, Lang: r.lang, BestOf: r.bestOf, Bet: r.bet, Phase: r.phase, You: seat, Host: r.host, Players: players, Match: mv}
}

func (r *room) matchView(m *match, seat Seat) *MatchView {
	fighter := func(s Seat) FighterView {
		f := m.state.Fighters[s]
		return FighterView{
			Nickname: m.names[s], Hero: f.Hero, HP: f.HP, MaxHP: f.MaxHP, Poison: f.Poison, Shatter: f.Shatter,
			ShatterStacks: f.ShatterStacks, Frozen: f.Frozen, Dodge: f.Dodge, Charms: f.Charms, Pet: f.Pet, PetCD: f.PetCD,
			Shield: f.Shield, Words: f.Words, LongestWord: f.LongestWord, BiggestHit: f.BiggestHit,
		}
	}

	var timeLeft int64
	if r.timerOn {
		timeLeft = max(0, time.Until(r.timerEnds).Milliseconds())
	}

	board := m.state.Fighters[seat].Board
	if board == nil {
		board = []Tile{}
	}

	return &MatchView{
		ID: m.id, Round: m.round, Wins: m.wins, Stage: m.stage, First: m.first, Turn: m.state.Turn, TimeLeft: timeLeft,
		Fighters: [2]FighterView{fighter(0), fighter(1)}, Board: board,
		RoundWinner: m.roundWinner, RoundEnd: m.roundEnd, Winner: m.winner,
	}
}

/* ---------------------------------------------------------------- closing */

func (r *room) touch() {
	r.setTimer(&r.idle, r.cfg.Idle, func() {
		r.close(byeIdle)
	})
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
	r.clearClock()
	r.stopTimer(&r.idle)
	for _, p := range r.players {
		if p == nil {
			continue
		}

		r.stopTimer(&p.drop)
		if reason != "" && p.client != nil {
			p.client.Bye(reason)
		}
	}

	r.players = [2]*player{}
	r.closedCallback()
}
