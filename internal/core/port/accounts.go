package port

import (
	"context"
	"errors"
)

// Errors from an AccountBook. The account API turns each into an answer the browser understands.
var (
	// ErrInvalid: the username, password or saved game breaks the rules (or the save is too big to keep).
	ErrInvalid = errors.New("accounts: invalid")
	// ErrTaken: someone already has this username.
	ErrTaken = errors.New("accounts: username taken")
	// ErrBadLogin: wrong username or password.
	ErrBadLogin = errors.New("accounts: wrong username or password")
	// ErrBadSession: the saved login isn't valid (any more), e.g. the password was changed in the sheet.
	ErrBadSession = errors.New("accounts: login not valid")
	// ErrUnavailable: the accounts can't be reached or aren't set up.
	ErrUnavailable = errors.New("accounts: unavailable")
)

// AccountBook keeps players' accounts for the account API: signing up, logging in, and the saved game. The
// saved game is a JSON object that the book stores as it is, without reading it. Usernames reach the book
// already checked and lowercase.
type AccountBook interface {
	// Enabled is false when this server has no accounts.
	Enabled() bool
	// Register makes an account and returns the login token the browser keeps instead of the password.
	Register(ctx context.Context, username, password string, data []byte) (token string, err error)
	// Login checks the password and returns a login token and the saved game.
	Login(ctx context.Context, username, password string) (token string, data []byte, err error)
	// Open returns the saved game behind a login token.
	Open(ctx context.Context, username, token string) (data []byte, err error)
	// Save replaces the saved game behind a login token.
	Save(ctx context.Context, username, token string, data []byte) error
}
