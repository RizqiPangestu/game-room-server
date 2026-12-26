package accountapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/RizqiPangestu/game-room-server/internal/adapter/sheets"
	"github.com/RizqiPangestu/game-room-server/internal/core/account"
)

// fakeWebApp stands in for the Apps Script Web App, with the same requests and answers as the real one.
type fakeWebApp struct {
	mu    sync.Mutex
	token string
	rows  [][]string // rows[0] is the header once someone signed up
}

func (f *fakeWebApp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	send := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	if r.Method == http.MethodGet {
		q := r.URL.Query()
		if q.Get("token") != f.token {
			send(map[string]string{"error": "Unauthorized"})
			return
		}

		if len(f.rows) == 0 {
			send(map[string]any{"columnNames": []string{}, "rows": [][]string{}})
			return
		}

		out := [][]string{}
		for _, row := range f.rows[1:] {
			if row[0] == q.Get("queryValue") {
				out = append(out, row)
			}
		}

		send(map[string]any{"columnNames": f.rows[0], "rows": out})
		return
	}

	var p struct {
		Action, Token, UpdateValue string
		ColumnNames, Rows          []string
	}

	_ = json.NewDecoder(r.Body).Decode(&p)
	if p.Token != f.token {
		send(map[string]string{"error": "Unauthorized"})
		return
	}

	switch p.Action {
	case "create":
		if len(f.rows) == 0 {
			f.rows = append(f.rows, p.ColumnNames)
		}

		f.rows = append(f.rows, p.Rows)
	case "update":
		for _, row := range f.rows[1:] {
			if row[0] == p.UpdateValue {
				row[2] = p.Rows[0]
			}
		}
	}

	send(map[string]bool{"ok": true})
}

type api struct {
	t   *testing.T
	srv *httptest.Server
}

func newAPI(t *testing.T, url string, origins ...string) *api {
	book := sheets.New[struct{}](url, "secret")
	srv := httptest.NewServer(Handler(account.New(book), origins))
	t.Cleanup(srv.Close)
	return &api{t: t, srv: srv}
}

// post sends a body as the website does (text/plain) and returns the status and the answer.
func (a *api) post(body string, headers ...string) (int, map[string]json.RawMessage, http.Header) {
	a.t.Helper()
	req, _ := http.NewRequest(http.MethodPost, a.srv.URL, strings.NewReader(body))
	req.Header.Set("Content-Type", "text/plain;charset=UTF-8")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		a.t.Fatal(err)
	}

	defer res.Body.Close()
	var out map[string]json.RawMessage
	raw, _ := io.ReadAll(res.Body)
	_ = json.Unmarshal(raw, &out)
	return res.StatusCode, out, res.Header
}

func text(raw json.RawMessage) string {
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

const save = `{"version":7,"hero":"pip","gold":30,"z":1,"a":[1,2]}`

func TestAccountsFromSignUpToSave(t *testing.T) {
	web := &fakeWebApp{token: "secret"}
	sheet := httptest.NewServer(web)
	defer sheet.Close()
	a := newAPI(t, sheet.URL)

	if code, out, _ := a.post(`{"action":"status"}`); code != 200 || string(out["ok"]) != "true" {
		t.Fatalf("status: %d %v", code, out)
	}

	code, out, _ := a.post(`{"action":"register","username":"  Tari ","password":"hunter2","data":` + save + `}`)
	if code != 200 || text(out["username"]) != "tari" || text(out["token"]) == "" {
		t.Fatalf("register: %d %v", code, out)
	}

	token := text(out["token"])
	// The same token the website made: HMAC-SHA256 of "username\npassword" with the sheet token.
	if token != "MlnGhsNZinRC7d6M2brBsFrXwXdyWR5-53SuLg4Vnos" {
		t.Fatalf("token %q", token)
	}

	if code, out, _ := a.post(`{"action":"register","username":"tari","password":"other1","data":` + save + `}`); code != 409 || text(out["error"]) != "taken" {
		t.Fatalf("second sign-up: %d %v", code, out)
	}

	if code, out, _ := a.post(`{"action":"login","username":"tari","password":"wrong"}`); code != 401 || text(out["error"]) != "badLogin" {
		t.Fatalf("wrong password: %d %v", code, out)
	}

	code, out, _ = a.post(`{"action":"login","username":"TARI","password":"hunter2"}`)
	// The saved game comes back exactly as it was sent: same keys, same order.
	if code != 200 || text(out["token"]) != token || string(out["data"]) != save {
		t.Fatalf("login: %d %s %s", code, out["token"], out["data"])
	}

	changed := `{"version":7,"hero":"pip","gold":99}`
	if code, out, _ := a.post(`{"action":"save","username":"tari","token":"` + token + `","data":` + changed + `}`); code != 200 || string(out["ok"]) != "true" {
		t.Fatalf("save: %d %v", code, out)
	}

	if code, out, _ := a.post(`{"action":"load","username":"tari","token":"` + token + `"}`); code != 200 || string(out["data"]) != changed || text(out["username"]) != "tari" {
		t.Fatalf("load: %d %v", code, out)
	}

	if code, out, _ := a.post(`{"action":"load","username":"tari","token":"made-up"}`); code != 401 || text(out["error"]) != "badSession" {
		t.Fatalf("made-up token: %d %v", code, out)
	}

	if code, out, _ := a.post(`{"action":"save","username":"tari","token":"made-up","data":` + changed + `}`); code != 401 || text(out["error"]) != "badSession" {
		t.Fatalf("save with a made-up token: %d %v", code, out)
	}
}

func TestAccountsRefuseWhatBreaksTheRules(t *testing.T) {
	sheet := httptest.NewServer(&fakeWebApp{token: "secret"})
	defer sheet.Close()
	a := newAPI(t, sheet.URL)
	big := `{"version":7,"pad":"` + strings.Repeat("x", 40_000) + `"}`
	cases := map[string]struct {
		body, want string
	}{
		"not JSON":              {`hello`, "invalid"},
		"no action":             {`{"username":"tari"}`, "invalid"},
		"unknown action":        {`{"action":"delete"}`, "invalid"},
		"short username":        {`{"action":"register","username":"ab","password":"hunter2","data":` + save + `}`, "invalid"},
		"username with a space": {`{"action":"register","username":"ta ri","password":"hunter2","data":` + save + `}`, "invalid"},
		"short password":        {`{"action":"register","username":"tari","password":"abc","data":` + save + `}`, "invalid"},
		"formula password":      {`{"action":"register","username":"tari","password":"=SUM(A1)","data":` + save + `}`, "invalid"},
		"password not text":     {`{"action":"register","username":"tari","password":1234,"data":` + save + `}`, "invalid"},
		"no version":            {`{"action":"register","username":"tari","password":"hunter2","data":{"hero":"pip"}}`, "invalid"},
		"data is a list":        {`{"action":"register","username":"tari","password":"hunter2","data":[1]}`, "invalid"},
		"too big for a cell":    {`{"action":"register","username":"tari","password":"hunter2","data":` + big + `}`, "invalid"},
		"login, no password":    {`{"action":"login","username":"tari"}`, "badLogin"},
		"login, bad username":   {`{"action":"login","username":"1x","password":"hunter2"}`, "badLogin"},
		"login, no account":     {`{"action":"login","username":"nobody","password":"hunter2"}`, "badLogin"},
		"load, no token":        {`{"action":"load","username":"tari"}`, "badSession"},
	}

	for name, c := range cases {
		if _, out, _ := a.post(c.body); text(out["error"]) != c.want {
			t.Errorf("%s: %v, want %s", name, out, c.want)
		}
	}
}

func TestAccountsUnavailable(t *testing.T) {
	off := newAPI(t, "")
	if code, out, _ := off.post(`{"action":"status"}`); code != 503 || text(out["error"]) != "unavailable" {
		t.Fatalf("no sheet: %d %v", code, out)
	}

	wrongToken := httptest.NewServer(&fakeWebApp{token: "other"})
	defer wrongToken.Close()
	a := newAPI(t, wrongToken.URL)
	if code, out, _ := a.post(`{"action":"login","username":"tari","password":"hunter2"}`); code != 503 || text(out["error"]) != "unavailable" {
		t.Fatalf("sheet refuses: %d %v", code, out)
	}
}

func TestAccountsCORS(t *testing.T) {
	sheet := httptest.NewServer(&fakeWebApp{token: "secret"})
	defer sheet.Close()
	a := newAPI(t, sheet.URL, "https://game.example")

	_, _, h := a.post(`{"action":"status"}`, "Origin", "https://game.example")
	if h.Get("Access-Control-Allow-Origin") != "https://game.example" {
		t.Fatalf("allowed site got %v", h)
	}

	if code, _, _ := a.post(`{"action":"status"}`, "Origin", "https://evil.example"); code != http.StatusForbidden {
		t.Fatalf("other site got %d", code)
	}

	req, _ := http.NewRequest(http.MethodOptions, a.srv.URL, nil)
	req.Header.Set("Origin", "https://game.example")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}

	res.Body.Close()
	if res.StatusCode != http.StatusNoContent || res.Header.Get("Access-Control-Allow-Methods") != "POST" {
		t.Fatalf("preflight: %d %v", res.StatusCode, res.Header)
	}

	get, _ := http.Get(a.srv.URL)
	get.Body.Close()
	if get.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET: %d", get.StatusCode)
	}
}
