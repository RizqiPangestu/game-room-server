// Package lobby is the core of the server: it accepts players, hands out room codes, keeps a game's rooms, and
// passes each message to the right room. What happens in a room is up to the game (port.Game).
package lobby

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"sync"
	"time"

	"github.com/RizqiPangestu/game-room-server/internal/core/port"
)

// Room codes have no vowels, so they never spell a word, and no letters that are easy to mix up.
const (
	codeLetters = "BCDFGHJKMNPQRSTVWXZ"
	codeLength  = 5
)

// Errors the core sends as {"type":"error","error":...}.
const (
	errVersion    = "version"
	errBadRequest = "badRequest"
	errNoRoom     = "noRoom"
	errRoomFull   = "roomFull"
	errServerFull = "serverFull"
	// The login didn't work, or this server can't read accounts.
	errAccount = "account"
)

// byeRestart is sent to every player when the server shuts down.
const byeRestart = "restart"

// Hub runs one game: it keeps the game's rooms and every open connection to it.
type Hub[BodyT, ProfileT any] struct {
	cfg      Config
	game     port.Game[BodyT, ProfileT]
	mu       sync.Mutex
	rooms    map[string]port.Room[BodyT, ProfileT]
	sessions map[*Session[BodyT, ProfileT]]struct{}
	stop     chan struct{}
	stopped  bool
}

// New starts a hub for one game.
func New[BodyT, ProfileT any](cfg Config, game port.Game[BodyT, ProfileT]) (*Hub[BodyT, ProfileT], error) {
	if game == nil {
		return nil, errors.New("lobby: game is nil")
	}

	h := &Hub[BodyT, ProfileT]{
		cfg:      cfg,
		game:     game,
		rooms:    map[string]port.Room[BodyT, ProfileT]{},
		sessions: map[*Session[BodyT, ProfileT]]struct{}{},
		stop:     make(chan struct{}),
	}

	go h.pingLoop()
	return h, nil
}

// Status is the text the server answers plain HTTP requests with.
func (h *Hub[BodyT, ProfileT]) Status() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return fmt.Sprintf("%s: %d room(s)\n", h.game.Title(), len(h.rooms))
}

// Connect starts a session for a new connection. It returns nil if the server is full; the
// connection has been told and closed then.
func (h *Hub[BodyT, ProfileT]) Connect(conn port.Conn) *Session[BodyT, ProfileT] {
	s := newSession(h, conn)
	h.mu.Lock()
	full := h.stopped || len(h.sessions) >= h.cfg.MaxConnections
	if !full {
		h.sessions[s] = struct{}{}
	}

	h.mu.Unlock()
	if full {
		s.fail(errServerFull)
		conn.Close(port.CloseTryAgainLater)
		return nil
	}

	s.start()
	return s
}

func (h *Hub[BodyT, ProfileT]) forget(s *Session[BodyT, ProfileT]) {
	h.mu.Lock()
	delete(h.sessions, s)
	h.mu.Unlock()
}

func (h *Hub[BodyT, ProfileT]) findRoom(code string) port.Room[BodyT, ProfileT] {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.rooms[code]
}

// createRoom opens a room with a fresh code, or returns nil if there are too many rooms.
func (h *Hub[BodyT, ProfileT]) createRoom(create port.Message[BodyT]) port.Room[BodyT, ProfileT] {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.rooms) >= h.cfg.MaxRooms {
		return nil
	}

	// A fresh code: random letters until one isn't taken.
	var code string
	letters := big.NewInt(int64(len(codeLetters)))
	for code == "" || h.rooms[code] != nil {
		var b [codeLength]byte
		for i := range b {
			n, err := rand.Int(rand.Reader, letters)
			if err != nil {
				panic(err)
			}

			b[i] = codeLetters[n.Int64()]
		}

		code = string(b[:])
	}

	var room port.Room[BodyT, ProfileT]
	room = h.game.NewRoom(code, create, func() {
		h.mu.Lock()
		if h.rooms[code] == room {
			delete(h.rooms, code)
		}

		h.mu.Unlock()
	})

	h.rooms[code] = room
	return room
}

// Drops connections that stopped answering, e.g. a device that lost its network.
func (h *Hub[BodyT, ProfileT]) pingLoop() {
	ticker := time.NewTicker(h.cfg.Ping)
	defer ticker.Stop()
	for {
		select {
		case <-h.stop:
			return
		case <-ticker.C:
			for _, s := range h.allSessions() {
				// No answer to the last check: the connection is gone.
				if !s.alive.Swap(false) {
					s.conn.Terminate()
					continue
				}

				s.conn.Ping()
				s.Send(pingMessage{Type: "ping"})
			}
		}
	}
}

func (h *Hub[BodyT, ProfileT]) allSessions() []*Session[BodyT, ProfileT] {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]*Session[BodyT, ProfileT], 0, len(h.sessions))
	for s := range h.sessions {
		out = append(out, s)
	}

	return out
}

// Stop tells everyone the server is going away and closes every room. A second later, connections still
// open are dropped.
func (h *Hub[BodyT, ProfileT]) Stop() {
	h.mu.Lock()
	if h.stopped {
		h.mu.Unlock()
		return
	}

	h.stopped = true
	close(h.stop)
	rooms := make([]port.Room[BodyT, ProfileT], 0, len(h.rooms))
	for _, r := range h.rooms {
		rooms = append(rooms, r)
	}

	h.mu.Unlock()
	for _, r := range rooms {
		r.Close(byeRestart)
	}

	time.AfterFunc(time.Second, func() {
		for _, s := range h.allSessions() {
			s.conn.Terminate()
		}
	})
}

// ErrorMessage is {"type":"error","error":...}.
type ErrorMessage struct {
	Type  string `json:"type"`
	Error string `json:"error"`
}

type byeMessage struct {
	Type   string `json:"type"`
	Reason string `json:"reason"`
}

type pingMessage struct {
	Type string `json:"type"`
}
