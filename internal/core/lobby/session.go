package lobby

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/RizqiPangestu/game-room-server/internal/core/port"
)

// Session is one player's connection: it gets them into a room and passes their messages on. It is the
// port.Client the room talks back to.
//
// Lock order: a room may call Send and Bye while holding its own lock, so a session never calls a room while
// holding s.mu.
type Session[BodyT, ProfileT any] struct {
	hub  *Hub[BodyT, ProfileT]
	conn port.Conn

	mu         sync.Mutex
	room       port.Room[BodyT, ProfileT]
	seat       port.Seat
	entering   bool
	wrongCodes int
	sent       int
	window     int64
	started    time.Time
	hello      *time.Timer

	alive atomic.Bool
}

func newSession[BodyT, ProfileT any](h *Hub[BodyT, ProfileT], conn port.Conn) *Session[BodyT, ProfileT] {
	return &Session[BodyT, ProfileT]{hub: h, conn: conn, started: time.Now()}
}

func (s *Session[BodyT, ProfileT]) start() {
	s.alive.Store(true)
	s.mu.Lock()
	s.hello = time.AfterFunc(s.hub.cfg.Hello, func() {
		s.mu.Lock()
		inRoom := s.room != nil
		s.mu.Unlock()
		if !inRoom {
			s.conn.Close(port.CloseNormal)
		}
	})

	s.mu.Unlock()
}

// Send implements port.Client. The message is written as JSON, without HTML escaping or a trailing newline.
func (s *Session[BodyT, ProfileT]) Send(message any) {
	if !s.conn.Open() {
		return
	}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(message); err != nil {
		panic(fmt.Sprintf("lobby: can't encode %T: %v", message, err))
	}

	s.conn.Send(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
}

// Bye implements port.Client.
func (s *Session[BodyT, ProfileT]) Bye(reason string) {
	s.mu.Lock()
	s.room = nil
	s.mu.Unlock()
	s.Send(byeMessage{Type: "bye", Reason: reason})
	s.conn.Close(port.CloseNormal)
}

func (s *Session[BodyT, ProfileT]) fail(err string) {
	s.Send(ErrorMessage{Type: "error", Error: err})
}

// Pong is called when the connection answers a ping.
func (s *Session[BodyT, ProfileT]) Pong() {
	s.alive.Store(true)
}

// Closed is called once, when the connection has ended.
func (s *Session[BodyT, ProfileT]) Closed() {
	s.hub.forget(s)
	s.mu.Lock()
	if s.hello != nil {
		s.hello.Stop()
	}

	room, seat := s.room, s.seat
	s.mu.Unlock()
	if room != nil {
		room.Disconnect(seat, s)
	}
}

// Receive handles one message from the player.
func (s *Session[BodyT, ProfileT]) Receive(raw []byte) {
	s.mu.Lock()
	// Counted per window of RateWindow since the connection opened.
	if w := int64(time.Since(s.started) / rateWindow); w != s.window {
		s.window, s.sent = w, 0
	}

	s.sent++
	flood := s.sent > s.hub.cfg.MaxMessages
	s.mu.Unlock()
	if flood {
		s.conn.Close(port.ClosePolicy)
		return
	}

	message, ok := s.hub.game.Parse(raw)
	if !ok {
		s.fail(errBadRequest)
		return
	}

	s.mu.Lock()
	room, seat, busy := s.room, s.seat, s.room != nil || s.entering
	s.mu.Unlock()
	entry := message.Entry
	if entry == nil {
		if room != nil {
			room.Handle(seat, message)
		}

		return
	}

	if busy {
		s.fail(errBadRequest)
		return
	}

	// A client built for another version may not understand this server, or the other way around.
	if entry.Version != s.hub.game.Protocol() {
		s.fail(errVersion)
		return
	}

	switch entry.Kind {
	case port.Rejoin:
		found := s.hub.findRoom(entry.Code)
		if found == nil {
			s.fail(errNoRoom)
			s.wrongCode()
			return
		}

		taken, ok := found.Rejoin(s, entry.Token)
		if failed := s.enter(found, taken, ok, errNoRoom); failed != "" {
			s.fail(failed)
		}

		return
	case port.Join:
		if s.hub.findRoom(entry.Code) == nil {
			s.fail(errNoRoom)
			s.wrongCode()
			return
		}
	}

	if entry.Auth == nil {
		var guest ProfileT
		if failed := s.finishEntry(message, guest, true); failed != "" {
			s.fail(failed)
		}

		return
	}

	// A logged-in player's account is read first: it takes a moment, so nothing else is accepted meanwhile.
	s.mu.Lock()
	s.entering = true
	s.mu.Unlock()
	go func() {
		profile, ok := s.hub.game.LoadPlayer(context.Background(), *entry.Auth)
		s.mu.Lock()
		s.entering = false
		s.mu.Unlock()
		if !s.conn.Open() {
			return
		}

		if failed := s.finishEntry(message, profile, ok); failed != "" {
			s.fail(failed)
		}
	}()
}

// finishEntry creates or joins the room. It returns the error to send the player, or "" if they're in.
func (s *Session[BodyT, ProfileT]) finishEntry(message port.Message[BodyT], profile ProfileT, ok bool) string {
	if !ok {
		return errAccount
	}

	if message.Entry.Kind == port.Create {
		created := s.hub.createRoom(message)
		if created == nil {
			return errServerFull
		}

		seat, ok := created.Join(s, message, profile)
		return s.enter(created, seat, ok, errRoomFull)
	}

	found := s.hub.findRoom(message.Entry.Code)
	if found == nil {
		return errNoRoom
	}

	seat, ok := found.Join(s, message, profile)
	return s.enter(found, seat, ok, errRoomFull)
}

// enter puts the player in the seat the room gave them. If the room said no (ok is false), it returns full, the
// error to send the player; otherwise "".
func (s *Session[BodyT, ProfileT]) enter(room port.Room[BodyT, ProfileT], seat port.Seat, ok bool, full string) string {
	if !ok {
		return full
	}

	s.mu.Lock()
	s.room, s.seat = room, seat
	s.mu.Unlock()
	return ""
}

// wrongCode counts a room code that led nowhere, and drops a connection that keeps guessing.
func (s *Session[BodyT, ProfileT]) wrongCode() {
	s.mu.Lock()
	s.wrongCodes++
	tooMany := s.wrongCodes >= maxWrongCodes
	s.mu.Unlock()
	if tooMany {
		s.conn.Close(port.ClosePolicy)
	}
}
