// Package websocket is the driving adapter: it serves HTTP, turns WebSocket connections into lobby sessions,
// and answers plain HTTP requests with the server's status.
package websocket

import (
	"io"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/RizqiPangestu/game-room-server/internal/core/lobby"
	"github.com/RizqiPangestu/game-room-server/internal/core/port"
)

const (
	// Biggest message a player may send.
	maxPayload = 4 * 1024
	// Messages waiting for a slow connection before it's dropped.
	sendQueue = 256
	// How long a clean close may take before the connection is cut.
	closeTimeout = 5 * time.Second
	writeTimeout = 10 * time.Second
)

var upgrader = websocket.Upgrader{
	// The origin is checked before upgrading, so a refused browser gets a 401.
	CheckOrigin: func(*http.Request) bool {
		return true
	},
}

// Handler serves one game's hub: WebSocket upgrades, and status text for plain HTTP requests. origins are the
// websites whose pages may connect, e.g. "https://example.com"; empty means any.
func Handler[BodyT, ProfileT any](hub *lobby.Hub[BodyT, ProfileT], origins []string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !websocket.IsWebSocketUpgrade(r) {
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, hub.Status())
			return
		}

		if len(origins) > 0 && !slices.Contains(origins, r.Header.Get("Origin")) {
			http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
			return
		}

		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}

		ws.SetReadLimit(maxPayload)
		c := newConn(ws)
		// nil if the server is full: then the connection was told so, and what was queued is sent before it closes.
		session := hub.Connect(c)
		if session != nil {
			ws.SetPongHandler(func(string) error {
				session.Pong()
				return nil
			})
		}

		go c.writeLoop()
		for {
			_, data, err := ws.ReadMessage()
			if err != nil {
				break
			}

			if session != nil {
				session.Receive(data)
			}
		}

		c.Terminate()
		if session != nil {
			session.Closed()
		}
	})
}

type outgoing struct {
	data  []byte
	close int
}

// conn is a port.Conn over one WebSocket. All writes go through one goroutine, in order.
type conn struct {
	ws     *websocket.Conn
	queue  chan outgoing
	mu     sync.Mutex
	open   bool
	done   chan struct{}
	ended  sync.Once
	writer sync.Once
}

func newConn(ws *websocket.Conn) *conn {
	return &conn{ws: ws, queue: make(chan outgoing, sendQueue), open: true, done: make(chan struct{})}
}

func (c *conn) Open() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.open
}

func (c *conn) Send(data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.open {
		return
	}

	select {
	case c.queue <- outgoing{data: data}:
	default:
		// Too slow to keep up: let it go.
		c.open = false
		go c.Terminate()
	}
}

func (c *conn) Close(code int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.open {
		return
	}

	c.open = false
	select {
	case c.queue <- outgoing{close: code}:
	default:
		go c.Terminate()
	}
}

func (c *conn) Terminate() {
	c.mu.Lock()
	c.open = false
	c.mu.Unlock()
	c.ended.Do(func() {
		close(c.done)
		_ = c.ws.Close()
	})
}

func (c *conn) Ping() {
	_ = c.ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeTimeout))
}

func (c *conn) writeLoop() {
	c.writer.Do(func() {
		for {
			select {
			case <-c.done:
				return
			case m := <-c.queue:
				_ = c.ws.SetWriteDeadline(time.Now().Add(writeTimeout))
				if m.close != 0 {
					// Cut the connection if the other side doesn't answer the close in time.
					_ = c.ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(m.close, ""), time.Now().Add(writeTimeout))
					time.AfterFunc(closeTimeout, c.Terminate)
					return
				}

				if err := c.ws.WriteMessage(websocket.TextMessage, m.data); err != nil {
					c.Terminate()
					return
				}
			}
		}
	})
}

var _ port.Conn = (*conn)(nil)
