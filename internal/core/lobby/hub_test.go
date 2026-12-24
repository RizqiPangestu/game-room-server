package lobby

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/RizqiPangestu/game-room-server/internal/core/port"
)

/* ---------------------------------------------------------------- a tiny game, to test the core without Wordbound */

// echoGame: up to two players per room; "say" is sent to everyone in the room. A logged-in player's profile is
// their username.
type echoGame struct {
	id      string
	loginOK bool
}

type sayBody struct {
	Text string
}

type welcomeMessage struct {
	Type    string `json:"type"`
	Code    string `json:"code"`
	Profile string `json:"profile"`
}

type saidMessage struct {
	Type string `json:"type"`
	By   int    `json:"by"`
	Text string `json:"text"`
}

func (g *echoGame) ID() string {
	return g.id
}

func (g *echoGame) Title() string {
	return "Echo " + g.id
}

func (g *echoGame) Protocol() int {
	return 1
}

func (g *echoGame) Parse(raw []byte) (port.Message[sayBody], bool) {
	var m struct {
		Type, Code, Token, Text string
		V                       int
		Auth                    *struct {
			Username, Token string
		}
	}

	if json.Unmarshal(raw, &m) != nil {
		return port.Message[sayBody]{}, false
	}

	var auth *port.Auth
	if m.Auth != nil {
		auth = &port.Auth{Username: m.Auth.Username, Token: m.Auth.Token}
	}

	switch m.Type {
	case "create":
		return port.Message[sayBody]{Entry: &port.Entry{Kind: port.Create, Version: m.V, Auth: auth}}, true
	case "join":
		return port.Message[sayBody]{Entry: &port.Entry{Kind: port.Join, Version: m.V, Code: m.Code, Auth: auth}}, true
	case "rejoin":
		return port.Message[sayBody]{Entry: &port.Entry{Kind: port.Rejoin, Version: m.V, Code: m.Code, Token: m.Token}}, true
	case "say":
		return port.Message[sayBody]{Body: sayBody{m.Text}}, true
	}

	return port.Message[sayBody]{}, false
}

func (g *echoGame) LoadPlayer(_ context.Context, auth port.Auth) (string, bool) {
	if !g.loginOK {
		return "", false
	}

	return auth.Username, true
}

func (g *echoGame) NewRoom(code string, _ port.Message[sayBody], closed func()) port.Room[sayBody, string] {
	return &echoRoom{code: code, closed: closed}
}

type echoRoom struct {
	mu      sync.Mutex
	code    string
	clients []port.Client
	closed  func()
	done    bool
}

func (r *echoRoom) Join(c port.Client, _ port.Message[sayBody], profile string) (port.Seat, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.clients) == 2 || r.done {
		return 0, false
	}

	r.clients = append(r.clients, c)
	c.Send(welcomeMessage{Type: "welcome", Code: r.code, Profile: profile})
	return len(r.clients) - 1, true
}

func (r *echoRoom) Rejoin(c port.Client, token string) (port.Seat, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if token != "seat0" || len(r.clients) == 0 {
		return 0, false
	}

	r.clients[0] = c
	return 0, true
}

func (r *echoRoom) Disconnect(port.Seat, port.Client) {
}

func (r *echoRoom) Handle(seat port.Seat, m port.Message[sayBody]) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.clients {
		c.Send(saidMessage{Type: "said", By: seat, Text: m.Body.Text})
	}
}

func (r *echoRoom) Close(reason string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.done {
		return
	}

	r.done = true
	for _, c := range r.clients {
		c.Bye(reason)
	}

	r.closed()
}

/* ---------------------------------------------------------------- a fake connection */

type fakeConn struct {
	mu         sync.Mutex
	sent       []string
	closeCode  int
	terminated bool
	pings      int
}

func (c *fakeConn) Send(data []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closeCode == 0 && !c.terminated {
		c.sent = append(c.sent, string(data))
	}
}

func (c *fakeConn) Close(code int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closeCode == 0 {
		c.closeCode = code
	}
}

func (c *fakeConn) Terminate() {
	c.mu.Lock()
	c.terminated = true
	c.mu.Unlock()
}

func (c *fakeConn) Ping() {
	c.mu.Lock()
	c.pings++
	c.mu.Unlock()
}

func (c *fakeConn) Open() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closeCode == 0 && !c.terminated
}

func (c *fakeConn) last() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.sent) == 0 {
		return ""
	}

	return c.sent[len(c.sent)-1]
}

func (c *fakeConn) code() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closeCode
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}

		time.Sleep(5 * time.Millisecond)
	}
}

func testHub(t *testing.T, cfg Config, game *echoGame) *Hub[sayBody, string] {
	if cfg.Hello == 0 {
		cfg.Hello = time.Minute
	}

	if cfg.Ping == 0 {
		cfg.Ping = time.Minute
	}

	if cfg.MaxRooms == 0 {
		cfg.MaxRooms = 10
	}

	if cfg.MaxConnections == 0 {
		cfg.MaxConnections = 10
	}

	if cfg.MaxMessages == 0 {
		cfg.MaxMessages = 1000
	}

	h, err := New(cfg, game)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(h.Stop)
	return h
}

func create(t *testing.T, h *Hub[sayBody, string]) (*Session[sayBody, string], *fakeConn, string) {
	t.Helper()
	c := &fakeConn{}
	s := h.Connect(c)
	s.Receive([]byte(`{"type":"create","v":1}`))
	var welcome struct {
		Code string
	}

	_ = json.Unmarshal([]byte(c.last()), &welcome)
	if welcome.Code == "" {
		t.Fatalf("no room: %v", c.sent)
	}

	return s, c, welcome.Code
}

/* ---------------------------------------------------------------- tests */

func TestNewNeedsAGame(t *testing.T) {
	if _, err := New[sayBody, string](Defaults, nil); err == nil {
		t.Fatal("a nil game was accepted")
	}
}

func TestStatus(t *testing.T) {
	h := testHub(t, Config{}, &echoGame{id: "echo"})
	create(t, h)
	create(t, h)
	if got := h.Status(); got != "Echo echo: 2 room(s)\n" {
		t.Fatalf("status %q", got)
	}
}

func TestMessagesReachTheRoom(t *testing.T) {
	h := testHub(t, Config{}, &echoGame{id: "echo"})
	a, ca, code := create(t, h)
	cb := &fakeConn{}
	b := h.Connect(cb)
	b.Receive([]byte(`{"type":"join","v":1,"code":"` + code + `"}`))
	b.Receive([]byte(`{"type":"say","text":"hi"}`))
	if ca.last() != `{"type":"said","by":1,"text":"hi"}` {
		t.Fatalf("got %s", ca.last())
	}

	_ = a
}

func TestEntryRules(t *testing.T) {
	h := testHub(t, Config{}, &echoGame{id: "echo"})
	s, c, code := create(t, h)
	cases := []struct {
		raw, want string
	}{
		{`{"type":"create","v":1}`, "badRequest"}, // already in a room
		{`nonsense`, "badRequest"},
	}

	for _, tc := range cases {
		s.Receive([]byte(tc.raw))
		if want := `{"type":"error","error":"` + tc.want + `"}`; c.last() != want {
			t.Errorf("%s: got %s", tc.raw, c.last())
		}
	}

	other := &fakeConn{}
	o := h.Connect(other)
	for _, tc := range []struct {
		raw, want string
	}{
		{`{"type":"join","v":2,"code":"` + code + `"}`, "version"},
		{`{"type":"rejoin","v":1,"code":"` + code + `","token":"guess"}`, "noRoom"},
		{`{"type":"join","v":1,"code":"` + code + `","auth":{"Username":"a","Token":"b"}}`, "account"},
	} {
		o.Receive([]byte(tc.raw))
		waitFor(t, tc.want, func() bool {
			return other.last() == `{"type":"error","error":"`+tc.want+`"}`
		})
	}
}

func TestLoggedInPlayersAreLoadedFirst(t *testing.T) {
	h := testHub(t, Config{}, &echoGame{id: "echo", loginOK: true})
	c := &fakeConn{}
	h.Connect(c).Receive([]byte(`{"type":"create","v":1,"auth":{"Username":"tari","Token":"t"}}`))
	waitFor(t, "welcome", func() bool {
		return strings.Contains(c.last(), `"profile":"tari"`)
	})
}

func TestRoomFull(t *testing.T) {
	h := testHub(t, Config{}, &echoGame{id: "echo"})
	_, _, code := create(t, h)
	for i, want := range []string{"", `{"type":"error","error":"roomFull"}`} {
		c := &fakeConn{}
		h.Connect(c).Receive([]byte(`{"type":"join","v":1,"code":"` + code + `"}`))
		if i == 1 && c.last() != want {
			t.Fatalf("got %s", c.last())
		}
	}
}

func TestTooManyWrongCodesCloseTheConnection(t *testing.T) {
	h := testHub(t, Config{}, &echoGame{id: "echo"})
	c := &fakeConn{}
	s := h.Connect(c)
	for i := 0; i < maxWrongCodes; i++ {
		if c.code() != 0 {
			t.Fatalf("closed after %d tries", i)
		}

		s.Receive([]byte(`{"type":"join","v":1,"code":"ZZZZZ"}`))
	}

	if c.code() != port.ClosePolicy {
		t.Fatalf("close code %d", c.code())
	}
}

func TestLimits(t *testing.T) {
	h := testHub(t, Config{MaxConnections: 1, MaxRooms: 1, MaxMessages: 3}, &echoGame{id: "echo"})
	c := &fakeConn{}
	s := h.Connect(c)
	refused := &fakeConn{}
	if h.Connect(refused) != nil || refused.code() != port.CloseTryAgainLater || refused.last() != `{"type":"error","error":"serverFull"}` {
		t.Fatalf("second connection: %d %v", refused.code(), refused.sent)
	}

	s.Receive([]byte(`{"type":"create","v":1}`))
	s.Closed()
	c2 := &fakeConn{}
	h.Connect(c2).Receive([]byte(`{"type":"create","v":1}`))
	if c2.last() != `{"type":"error","error":"serverFull"}` {
		t.Fatalf("too many rooms: %s", c2.last())
	}

	flood := &fakeConn{}
	h.forget(h.allSessions()[0])
	f := h.Connect(flood)
	for i := 0; i < 4; i++ {
		f.Receive([]byte(`{}`))
	}

	if flood.code() != port.ClosePolicy {
		t.Fatalf("flood close code %d", flood.code())
	}
}

func TestSilentConnectionsAreDropped(t *testing.T) {
	h := testHub(t, Config{Hello: 20 * time.Millisecond}, &echoGame{id: "echo"})
	quiet := &fakeConn{}
	h.Connect(quiet)
	_, inRoom, _ := create(t, h)
	waitFor(t, "close", func() bool {
		return quiet.code() == port.CloseNormal
	})

	time.Sleep(40 * time.Millisecond)
	if inRoom.code() != 0 {
		t.Fatal("a player in a room was dropped")
	}
}

func TestDeadConnectionsAreDropped(t *testing.T) {
	h := testHub(t, Config{Ping: 10 * time.Millisecond}, &echoGame{id: "echo"})
	c := &fakeConn{}
	h.Connect(c)
	waitFor(t, "ping", func() bool {
		return c.last() == `{"type":"ping"}`
	})

	// It never answers with a pong: the next check drops it.
	waitFor(t, "terminate", func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.terminated
	})
}

func TestStopClosesEveryRoom(t *testing.T) {
	h := testHub(t, Config{}, &echoGame{id: "echo"})
	_, c, _ := create(t, h)
	h.Stop()
	if c.last() != `{"type":"bye","reason":"restart"}` || h.Status() != "Echo echo: 0 room(s)\n" {
		t.Fatalf("got %s, %s", c.last(), h.Status())
	}

	if h.Connect(&fakeConn{}) != nil {
		t.Fatal("a stopped hub took a connection")
	}
}

func TestSendDoesNotEscapeHTML(t *testing.T) {
	c := &fakeConn{}
	s := newSession[sayBody, string](nil, c)
	s.Send(map[string]string{"nickname": "<b>&"})
	if got := c.last(); got != `{"nickname":"<b>&"}` {
		t.Fatalf("got %s", got)
	}
}
