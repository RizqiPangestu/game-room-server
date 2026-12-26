// Package account is the core of the account API: the rules for usernames, passwords and saved games. Where the
// accounts are kept is a port (port.AccountBook); how the browser asks is a driving adapter (accountapi).
package account

import (
	"bytes"
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/RizqiPangestu/game-room-server/internal/core/port"
)

// Service checks what a player sends, then asks the book.
type Service struct {
	book port.AccountBook
}

// New makes the service on a book.
func New(book port.AccountBook) *Service {
	return &Service{book: book}
}

// Session is a logged-in player: the username, and the token the browser keeps instead of the password.
type Session struct {
	Username string
	Token    string
}

// Enabled is false when the server has no accounts.
func (s *Service) Enabled() bool {
	return s.book.Enabled()
}

// Register makes an account with a first saved game.
func (s *Service) Register(ctx context.Context, rawName, password string, data []byte) (Session, error) {
	username, ok := CleanUsername(rawName)
	if !ok || !ValidPassword(password) {
		return Session{}, port.ErrInvalid
	}

	save, ok := savedGame(data)
	if !ok {
		return Session{}, port.ErrInvalid
	}

	token, err := s.book.Register(ctx, username, password, save)
	if err != nil {
		return Session{}, err
	}

	return Session{Username: username, Token: token}, nil
}

// Login checks a username and password, and returns the session and the saved game.
func (s *Service) Login(ctx context.Context, rawName, password string) (Session, []byte, error) {
	username, ok := CleanUsername(rawName)
	if !ok {
		return Session{}, nil, port.ErrBadLogin
	}

	token, data, err := s.book.Login(ctx, username, password)
	if err != nil {
		return Session{}, nil, err
	}

	return Session{Username: username, Token: token}, data, nil
}

// Load returns the username and saved game behind a saved login.
func (s *Service) Load(ctx context.Context, rawName, token string) (string, []byte, error) {
	username, ok := CleanUsername(rawName)
	if !ok {
		return "", nil, port.ErrBadSession
	}

	data, err := s.book.Open(ctx, username, token)
	if err != nil {
		return "", nil, err
	}

	return username, data, nil
}

// Save replaces the saved game behind a saved login.
func (s *Service) Save(ctx context.Context, rawName, token string, data []byte) error {
	save, ok := savedGame(data)
	if !ok {
		return port.ErrInvalid
	}

	username, ok := CleanUsername(rawName)
	if !ok {
		return port.ErrBadSession
	}

	return s.book.Save(ctx, username, token, save)
}

var usernamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{2,15}$`)

// CleanUsername accepts 3–16 characters: lowercase letters, digits and _, starting with a letter. Usernames are
// case-insensitive and spaces around them are ignored, so the result is trimmed and lowercase.
func CleanUsername(raw string) (string, bool) {
	name := strings.ToLower(strings.TrimSpace(raw))
	return name, usernamePattern.MatchString(name)
}

// ValidPassword accepts 4–64 visible characters (counted as a browser counts them). A password may not start with
// = + - or @, because the sheet would read it as a formula instead of keeping it as text.
func ValidPassword(password string) bool {
	if n := len(utf16.Encode([]rune(password))); n < 4 || n > 64 {
		return false
	}

	if strings.ContainsAny(password[:1], "=+-@") {
		return false
	}

	for _, r := range password {
		if unicode.In(r, unicode.Cc, unicode.Cf, unicode.Co, unicode.Cs) || !unicode.In(r, unicode.L, unicode.M, unicode.N, unicode.P, unicode.S, unicode.Z) {
			return false
		}
	}

	return true
}

// savedGame checks that data is a JSON object with a numeric "version", and returns it without spaces.
func savedGame(data []byte) ([]byte, bool) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil || fields == nil {
		return nil, false
	}

	var version float64
	if err := json.Unmarshal(fields["version"], &version); err != nil {
		return nil, false
	}

	var out bytes.Buffer
	if err := json.Compact(&out, data); err != nil {
		return nil, false
	}

	return out.Bytes(), true
}
