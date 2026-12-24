// Package sheets is a driven adapter: player accounts kept in a Google Sheet, read and written through an
// Apps Script Web App. It talks to the same sheet, in the same way, as the website does.
//
// The sheet has one row per player with Username, Password and Data (the saved game, as base64 JSON).
package sheets

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/RizqiPangestu/game-room-server/internal/core/port"
)

// sheet is the tab that holds the accounts.
const sheet = "Accounts"

// A Google Sheets cell holds at most 50,000 characters.
const maxData = 45_000

var (
	// errBadSession means the saved login isn't valid (any more).
	errBadSession = errors.New("sheets: login not valid")
	// errUnavailable means the sheet can't be reached or isn't set up.
	errUnavailable = errors.New("sheets: accounts unavailable")
	// errTooBig means the saved game wouldn't fit in a cell.
	errTooBig = errors.New("sheets: saved game too big")
)

// Accounts implements port.Accounts on a Google Sheet. DataT is the game's form of the saved game; the Data
// cell is decoded into it.
type Accounts[DataT any] struct {
	// URL of the Apps Script Web App. Empty: accounts are off.
	URL string
	// Token the Web App expects. It is also the secret behind session tokens, as on the website.
	Token  string
	Client *http.Client
}

// New makes the adapter. url and token are WORDBOUND_SHEET_WEBAPP_URL and WORDBOUND_SHEET_TOKEN for Wordbound.
func New[DataT any](url, token string) *Accounts[DataT] {
	return &Accounts[DataT]{
		URL:    strings.TrimSpace(url),
		Token:  strings.TrimSpace(token),
		Client: &http.Client{Timeout: 30 * time.Second},
	}
}

var _ port.Accounts[struct{}] = (*Accounts[struct{}])(nil)

// Enabled implements port.Accounts.
func (a *Accounts[DataT]) Enabled() bool {
	return a.URL != ""
}

// sessionToken is what the browser keeps instead of the password. It is derived from the password, so it stops
// working when the password changes, and it can't be turned back into the password.
func (a *Accounts[DataT]) sessionToken(username, password string) string {
	secret := a.Token
	if secret == "" {
		secret = "wordbound"
	}

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(username + "\n" + password))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

var usernamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{2,15}$`)

// cleanUsername accepts 3–16 characters: lowercase letters, digits and _, starting with a letter. Usernames
// are case-insensitive, and spaces around them are ignored, as on the website. Returns an error if it isn't a
// valid username.
func cleanUsername(raw string) (string, error) {
	name := strings.ToLower(strings.TrimSpace(raw))
	if usernamePattern.MatchString(name) {
		return name, nil
	}

	return "", errors.New("invalid username")
}

// Load implements port.Accounts: the account behind a saved login.
func (a *Accounts[DataT]) Load(ctx context.Context, rawName, token string) (*port.Account[DataT], error) {
	username, err := cleanUsername(rawName)
	if err != nil {
		return nil, errBadSession
	}

	r, err := a.find(ctx, username)
	if err != nil {
		return nil, err
	}

	// Compared in constant time, so the time taken gives nothing away about the right token.
	if r == nil || !hmac.Equal([]byte(a.sessionToken(username, r.password)), []byte(token)) {
		return nil, errBadSession
	}

	data, ok := decodeData[DataT](r.data)
	if !ok {
		return nil, errUnavailable
	}

	return &port.Account[DataT]{Username: username, Data: data}, nil
}

// AddGold implements port.Accounts. Used to settle a bet.
func (a *Accounts[DataT]) AddGold(ctx context.Context, username string, delta float64) (float64, error) {
	r, err := a.find(ctx, username)
	if err != nil {
		return 0, err
	}

	if r == nil {
		return 0, errBadSession
	}

	// Read as raw fields, so everything else in the save is written back as it was.
	data, ok := decodeData[map[string]json.RawMessage](r.data)
	if !ok || data == nil {
		return 0, errBadSession
	}

	// No gold, or gold that isn't a number, counts as 0.
	var current float64
	_ = json.Unmarshal(data["gold"], &current)
	gold := math.Max(0, math.Round(current+delta))
	data["gold"], _ = json.Marshal(gold)

	raw, err := json.Marshal(data)
	if err != nil {
		return 0, errUnavailable
	}

	encoded := base64.StdEncoding.EncodeToString(raw)
	if len(encoded) > maxData {
		return 0, errTooBig
	}

	err = a.write(ctx, updateRequest{
		SheetName:    sheet,
		Action:       "update",
		ColumnNames:  []string{"Data"},
		Rows:         []string{encoded},
		Token:        a.Token,
		UpdateColumn: "Username",
		UpdateValue:  username,
	})

	if err != nil {
		return 0, err
	}

	return gold, nil
}

// updateRequest asks the Web App to change one row.
type updateRequest struct {
	SheetName    string   `json:"sheetName"`
	Action       string   `json:"action"`
	ColumnNames  []string `json:"columnNames"`
	Rows         []string `json:"rows"`
	Token        string   `json:"token"`
	UpdateColumn string   `json:"updateColumn"`
	UpdateValue  string   `json:"updateValue"`
}

// response is what the Web App answers. Cells are raw JSON: the sheet may hold text or numbers.
type response struct {
	Error       json.RawMessage     `json:"error"`
	ColumnNames []json.RawMessage   `json:"columnNames"`
	Rows        [][]json.RawMessage `json:"rows"`
}

type row struct {
	password string
	// Base64 JSON, or "" if the cell is empty or not text.
	data string
}

// find reads the row of one username; nil if there is none.
func (a *Accounts[DataT]) find(ctx context.Context, username string) (*row, error) {
	if a.URL == "" {
		return nil, errUnavailable
	}

	u, err := url.Parse(a.URL)
	if err != nil {
		return nil, errUnavailable
	}

	q := u.Query()
	q.Set("sheetName", sheet)
	q.Set("queryColumn", "Username")
	q.Set("queryValue", username)
	if a.Token != "" {
		q.Set("token", a.Token)
	}

	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errUnavailable
	}

	body, ok := a.call(req)
	if !ok {
		return nil, errUnavailable
	}

	// A brand-new, empty tab: nobody has signed up yet.
	if len(body.ColumnNames) == 0 || len(body.Rows) == 0 {
		return nil, nil
	}

	rowVal := body.Rows[0]
	colToVal := map[string]string{}
	for i, c := range body.ColumnNames {
		// The row can be shorter than the header: a missing cell is left out.
		if i < len(rowVal) {
			colToVal[cellText(c)] = cellText(rowVal[i])
		}
	}

	usernameVal, passwordVal, dataVal := colToVal["Username"], colToVal["Password"], colToVal["Data"]
	if usernameVal == "" || passwordVal == "" || dataVal == "" {
		return nil, errUnavailable
	}

	return &row{password: passwordVal, data: dataVal}, nil
}

func (a *Accounts[DataT]) write(ctx context.Context, payload updateRequest) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return errUnavailable
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.URL, bytes.NewReader(body))
	if err != nil {
		return errUnavailable
	}

	req.Header.Set("Content-Type", "application/json")
	if _, ok := a.call(req); !ok {
		return errUnavailable
	}

	return nil
}

// call sends a request and reads the JSON answer. ok is false if the sheet couldn't be reached, didn't answer
// with JSON, or answered with an error.
func (a *Accounts[DataT]) call(req *http.Request) (*response, bool) {
	res, err := a.Client.Do(req)
	if err != nil {
		return nil, false
	}

	defer res.Body.Close()
	var body *response
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil || body == nil {
		return nil, false
	}

	// As on the website, only a truthy "error" is an error: {"error":null} or {"error":""} is not.
	switch string(body.Error) {
	case "", "null", "false", `""`, "0":
	default:
		return nil, false
	}

	return body, true
}

// cellText turns a cell into text. A password the sheet keeps as a number (e.g. 1234567) reads as "1234567".
func cellText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}

	var number float64
	if json.Unmarshal(raw, &number) == nil {
		return strconv.FormatFloat(number, 'f', -1, 64)
	}

	return string(raw)
}

// decodeData reads a Data cell: base64 of JSON. ok is false if it isn't. Like Node, it accepts base64 with or
// without padding, and URL-safe letters.
func decodeData[T any](text string) (T, bool) {
	var data T
	text = strings.NewReplacer("-", "+", "_", "/").Replace(strings.TrimRight(text, "="))
	out, err := base64.RawStdEncoding.DecodeString(text)
	if err != nil {
		return data, false
	}

	if err := json.Unmarshal(out, &data); err != nil {
		return data, false
	}

	return data, true
}
