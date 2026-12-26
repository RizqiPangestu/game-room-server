package snackrumble

import (
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/RizqiPangestu/game-room-server/internal/core/port"
)

type fakeClient struct {
	mu    sync.Mutex
	view  roomView
	token string
	bye   string
}

func (c *fakeClient) Send(message any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch m := message.(type) {
	case roomMessage:
		c.view = m.Room
	case welcomeMessage:
		c.token = m.Token
	}
}

func (c *fakeClient) Bye(reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.bye = reason
}

func (c *fakeClient) room() roomView {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.view
}

func say(body clientMessage) port.Message[clientMessage] {
	return port.Message[clientMessage]{Body: body}
}

func seated(t *testing.T, n int) (*room, []*fakeClient, *bool) {
	t.Helper()
	closed := false
	r := newRoom(Defaults, "BCDFG", func() {
		closed = true
	})

	clients := make([]*fakeClient, n)
	for i := range clients {
		clients[i] = &fakeClient{}
		seat, ok := r.Join(clients[i], say(enterMessage{Nickname: "P", Hero: i}), Profile{})
		if !ok || seat != i {
			t.Fatalf("Join %d = %d, %v", i, seat, ok)
		}
	}

	return r, clients, &closed
}

func wantPhase(t *testing.T, c *fakeClient, phase string, round int) {
	t.Helper()
	if v := c.room(); v.Phase != phase || v.Round != round {
		t.Fatalf("phase %q round %d, want %q round %d", v.Phase, v.Round, phase, round)
	}
}

// wait lets d pass, and every timer due by then finish.
func wait(d time.Duration) {
	time.Sleep(d)
	synctest.Wait()
}

func TestFullMatch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, c, closed := seated(t, 2)
		r.Handle(1, say(startMessage{}))
		wantPhase(t, c[0], phaseLobby, 0)
		r.Handle(0, say(startMessage{}))
		var games []string
		for round := 1; round <= 5; round++ {
			wantPhase(t, c[0], phaseHowTo, round)
			r.Handle(0, say(readyMessage{Round: round}))
			r.Handle(1, say(readyMessage{Round: round - 1}))
			wantPhase(t, c[0], phaseHowTo, round)
			r.Handle(1, say(readyMessage{Round: round}))
			wantPhase(t, c[0], phaseIntro, round)
			v := c[0].room()
			games = append(games, v.Game)
			if other := c[1].room(); other.Seed != v.Seed || other.Game != v.Game || other.You != 1 {
				t.Fatalf("players see different rounds: %+v and %+v", v, other)
			}

			// Too early, and for another round: both ignored.
			r.Handle(0, say(scoreMessage{Round: round, Score: 900, Final: true}))
			wait(Defaults.Intro)
			wantPhase(t, c[0], phasePlaying, round)
			r.Handle(0, say(scoreMessage{Round: round - 1, Score: 900, Final: true}))
			r.Handle(1, say(scoreMessage{Round: round, Score: 40, Final: true}))
			r.Handle(1, say(scoreMessage{Round: round, Score: 900, Final: true}))
			wantPhase(t, c[0], phasePlaying, round)
			r.Handle(0, say(scoreMessage{Round: round, Score: 70, Final: true}))
			wantPhase(t, c[0], phaseResults, round)
			wait(Defaults.Results)
		}

		wantPhase(t, c[0], phaseOver, 5)
		v := c[0].room()
		if v.Players[0].Total != 25 || v.Players[1].Total != 15 {
			t.Fatalf("totals %d and %d, want 25 and 15", v.Players[0].Total, v.Players[1].Total)
		}

		slices.Sort(games)
		if len(slices.Compact(games)) != 5 {
			t.Fatal("a minigame came up twice")
		}

		r.Handle(0, say(againMessage{}))
		wantPhase(t, c[1], phaseLobby, 5)
		r.Handle(0, say(leaveMessage{}))
		if c[0].bye != byeLeft || c[1].room().Host != 1 {
			t.Fatal("the host should pass to the player who stays")
		}

		r.Handle(1, say(leaveMessage{}))
		synctest.Wait()
		if !*closed {
			t.Fatal("an empty room should close")
		}
	})
}

func TestSilentPlayerDoesNotBlockRound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, c, _ := seated(t, 2)
		r.Handle(0, say(startMessage{}))
		wait(Defaults.HowTo)
		wantPhase(t, c[0], phaseIntro, 1)
		wait(Defaults.Intro)
		r.Handle(0, say(scoreMessage{Round: 1, Score: 30}))
		wait(time.Duration(c[0].room().PlayMS)*time.Millisecond + Defaults.Grace)
		wantPhase(t, c[0], phaseResults, 1)
		if p := c[0].room().Players[0]; p.Score != 30 || p.Total != 5 {
			t.Fatalf("the last score sent should count: %+v", p)
		}

		r.Close("restart")
	})
}

func TestDisconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, c, _ := seated(t, 3)
		r.Handle(0, say(startMessage{}))
		wait(Defaults.HowTo)
		wantPhase(t, c[0], phaseIntro, 1)
		wait(Defaults.Intro)
		r.Disconnect(1, c[1])
		back := &fakeClient{}
		if seat, ok := r.Rejoin(back, c[1].token); !ok || seat != 1 {
			t.Fatalf("Rejoin = %d, %v", seat, ok)
		}

		if _, ok := r.Rejoin(back, "wrong"); ok {
			t.Fatal("a wrong token got a seat")
		}

		// The old connection closing late must not drop the new one.
		r.Disconnect(1, c[1])
		if !c[0].room().Players[1].Connected {
			t.Fatal("the new connection was dropped")
		}

		r.Disconnect(1, back)
		r.Handle(2, say(leaveMessage{}))
		wait(Defaults.Reconnect)
		if v := c[0].room(); v.Phase != phaseOver || v.Players[1] != nil {
			t.Fatalf("one player left: the match should be over, got %q", v.Phase)
		}

		r.Close("restart")
	})
}

func TestReadyDoesNotWaitForSomeoneWhoLeft(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, c, _ := seated(t, 3)
		r.Handle(0, say(startMessage{}))
		r.Handle(0, say(readyMessage{Round: 1}))
		late := &fakeClient{}
		r.Join(late, say(enterMessage{Nickname: "Late"}), Profile{})
		r.Handle(1, say(readyMessage{Round: 1}))
		r.Handle(3, say(readyMessage{Round: 1}))
		wantPhase(t, c[0], phaseHowTo, 1)
		r.Disconnect(2, c[2])
		wantPhase(t, c[0], phaseHowTo, 1)
		wait(Defaults.Reconnect)
		wantPhase(t, c[0], phaseIntro, 1)
		if late.room().Players[3].Finished {
			t.Fatal("someone who joins before the countdown should get to play")
		}

		r.Close("restart")
	})
}

func TestJoinLimitsAndIdle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, c, closed := seated(t, maxPlayers)
		if _, ok := r.Join(&fakeClient{}, say(enterMessage{Nickname: "P"}), Profile{}); ok {
			t.Fatal("a seventh player got in")
		}

		wait(Defaults.Idle)
		if !*closed || c[0].bye != byeIdle {
			t.Fatal("an idle room should close")
		}
	})
}

func TestAward(t *testing.T) {
	got := award([]int{10, 50, 50, 0, 20, 5})
	if want := []int{1, 5, 5, 0, 2, 0}; !slices.Equal(got, want) {
		t.Fatalf("award = %v, want %v", got, want)
	}
}

func TestParse(t *testing.T) {
	for raw, want := range map[string]bool{
		`{"type":"create","v":1,"nickname":" Ana ","hero":5}`:          true,
		`{"type":"create","v":1,"nickname":" ","hero":0}`:              false,
		`{"type":"create","v":1,"nickname":"A","hero":6}`:              false,
		`{"type":"join","v":1,"code":"bcdfg","nickname":"A","hero":0}`: true,
		`{"type":"rejoin","v":1,"code":"BCDFG"}`:                       false,
		`{"type":"rounds","rounds":6}`:                                 false,
		`{"type":"score","round":1,"score":1000,"final":true}`:         true,
		`{"type":"score","round":1,"score":1001}`:                      false,
		`{"type":"score","round":1,"score":"9"}`:                       false,
		`{"type":"dance"}`:                                             false,
		`nope`:                                                         false,
	} {
		if _, ok := parseMessage([]byte(raw)); ok != want {
			t.Errorf("parse %s = %v, want %v", raw, ok, want)
		}
	}
}
