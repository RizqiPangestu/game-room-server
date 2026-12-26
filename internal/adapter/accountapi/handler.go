// Package accountapi is a driving adapter: the account API a game's website calls to sign up, log in, and load
// and save the player's game. One POST endpoint with a JSON body:
//
//	{ action: "register", username, password, data }  → { username, token }
//	{ action: "login",    username, password }        → { username, token, data }
//	{ action: "load",     username, token }           → { username, data }
//	{ action: "save",     username, token, data }     → { ok: true }
//	{ action: "status" }                              → { ok: true } when accounts are set up
//
// data is the saved game as a JSON object. token comes from register or login and stands in for the password
// afterwards. Errors: { error: "invalid" | "taken" | "badLogin" | "badSession" | "unavailable" }.
//
// The website is on another address, so answers carry CORS headers for the allowed origins. Browsers may send
// the body as text/plain: that needs no preflight request, which matters for the save sent as a page closes.
package accountapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/RizqiPangestu/game-room-server/internal/core/account"
	"github.com/RizqiPangestu/game-room-server/internal/core/port"
)

// maxBody is far above the biggest saved game the sheet can hold.
const maxBody = 256 << 10

type request struct {
	Action   any             `json:"action"`
	Username any             `json:"username"`
	Password any             `json:"password"`
	Token    any             `json:"token"`
	Data     json.RawMessage `json:"data"`
}

// The answers, with their fields in the order the website has always had them.
type sessionAnswer struct {
	Username string `json:"username"`
	Token    string `json:"token"`
}

type loginAnswer struct {
	Username string          `json:"username"`
	Token    string          `json:"token"`
	Data     json.RawMessage `json:"data"`
}

type loadAnswer struct {
	Username string          `json:"username"`
	Data     json.RawMessage `json:"data"`
}

type okAnswer struct {
	OK bool `json:"ok"`
}

// errorNames are the answers for the book's errors, and their HTTP status.
var errorNames = []struct {
	err    error
	name   string
	status int
}{
	{port.ErrInvalid, "invalid", http.StatusBadRequest},
	{port.ErrTaken, "taken", http.StatusConflict},
	{port.ErrBadLogin, "badLogin", http.StatusUnauthorized},
	{port.ErrBadSession, "badSession", http.StatusUnauthorized},
	{port.ErrUnavailable, "unavailable", http.StatusServiceUnavailable},
}

// Handler serves the account API. origins are the websites allowed to call it, e.g. "https://example.com";
// empty means any.
func Handler(accounts *account.Service, origins []string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" {
			if len(origins) > 0 && !slices.Contains(origins, origin) {
				http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
				return
			}

			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Add("Vary", "Origin")
		}

		switch r.Method {
		case http.MethodOptions:
			w.Header().Set("Access-Control-Allow-Methods", "POST")
			w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
			w.Header().Set("Access-Control-Max-Age", "86400")
			w.WriteHeader(http.StatusNoContent)
			return
		case http.MethodPost:
		default:
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}

		// Personal data: never cached.
		w.Header().Set("Cache-Control", "no-store")
		var req request
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&req); err != nil {
			fail(w, port.ErrInvalid)
			return
		}

		action, ok := req.Action.(string)
		if !ok {
			fail(w, port.ErrInvalid)
			return
		}

		if !accounts.Enabled() {
			fail(w, port.ErrUnavailable)
			return
		}

		ctx := r.Context()
		username, _ := req.Username.(string)
		switch action {
		case "status":
			answer(w, okAnswer{OK: true})
		case "register":
			password, isText := req.Password.(string)
			if !isText {
				fail(w, port.ErrInvalid)
				return
			}

			session, err := accounts.Register(ctx, username, password, req.Data)
			if err != nil {
				fail(w, err)
				return
			}

			answer(w, sessionAnswer{Username: session.Username, Token: session.Token})
		case "login":
			password, isText := req.Password.(string)
			if !isText {
				fail(w, port.ErrBadLogin)
				return
			}

			session, data, err := accounts.Login(ctx, username, password)
			if err != nil {
				fail(w, err)
				return
			}

			answer(w, loginAnswer{Username: session.Username, Token: session.Token, Data: data})
		case "load":
			token, isText := req.Token.(string)
			if !isText {
				fail(w, port.ErrBadSession)
				return
			}

			name, data, err := accounts.Load(ctx, username, token)
			if err != nil {
				fail(w, err)
				return
			}

			answer(w, loadAnswer{Username: name, Data: data})
		case "save":
			token, _ := req.Token.(string)
			if err := accounts.Save(ctx, username, token, req.Data); err != nil {
				fail(w, err)
				return
			}

			answer(w, okAnswer{OK: true})
		default:
			fail(w, port.ErrInvalid)
		}
	})
}

func answer(w http.ResponseWriter, body any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(body)
}

// fail answers with an error. Anything that isn't one of the book's errors counts as unavailable.
func fail(w http.ResponseWriter, err error) {
	name, status := "unavailable", http.StatusServiceUnavailable
	for _, e := range errorNames {
		if errors.Is(err, e.err) {
			name, status = e.name, e.status
			break
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": name})
}
