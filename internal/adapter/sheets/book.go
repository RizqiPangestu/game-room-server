package sheets

import (
	"context"
	"crypto/hmac"
	"encoding/base64"
	"encoding/json"

	"github.com/RizqiPangestu/game-room-server/internal/core/port"
)

// The account API's side of the adapter: Accounts is also a port.AccountBook. The saved game goes in and out as
// the raw JSON the browser sent, so nothing in it is lost or reordered.
var _ port.AccountBook = (*Accounts[struct{}])(nil)

// columns are the sheet's columns, in the order a new row is written.
var columns = []string{"Username", "Password", "Data"}

// Register implements port.AccountBook.
func (a *Accounts[DataT]) Register(ctx context.Context, username, password string, data []byte) (string, error) {
	encoded := base64.StdEncoding.EncodeToString(data)
	if len(encoded) > maxData {
		return "", port.ErrInvalid
	}

	r, err := a.find(ctx, username)
	if err != nil {
		return "", err
	}

	if r != nil {
		return "", port.ErrTaken
	}

	// On an empty tab, the Web App writes the header row first.
	err = a.write(ctx, updateRequest{
		SheetName:   sheet,
		Action:      "create",
		ColumnNames: columns,
		Rows:        []string{username, password, encoded},
		Token:       a.Token,
	})
	if err != nil {
		return "", err
	}

	return a.sessionToken(username, password), nil
}

// Login implements port.AccountBook.
func (a *Accounts[DataT]) Login(ctx context.Context, username, password string) (string, []byte, error) {
	r, err := a.find(ctx, username)
	if err != nil {
		return "", nil, err
	}

	// Compared in constant time, so the time taken gives nothing away about the password.
	if r == nil || !hmac.Equal([]byte(r.password), []byte(password)) {
		return "", nil, port.ErrBadLogin
	}

	data, ok := rawData(r.data)
	if !ok {
		return "", nil, port.ErrUnavailable
	}

	return a.sessionToken(username, r.password), data, nil
}

// Open implements port.AccountBook.
func (a *Accounts[DataT]) Open(ctx context.Context, username, token string) ([]byte, error) {
	r, err := a.find(ctx, username)
	if err != nil {
		return nil, err
	}

	if r == nil || !hmac.Equal([]byte(a.sessionToken(username, r.password)), []byte(token)) {
		return nil, port.ErrBadSession
	}

	data, ok := rawData(r.data)
	if !ok {
		return nil, port.ErrUnavailable
	}

	return data, nil
}

// Save implements port.AccountBook.
func (a *Accounts[DataT]) Save(ctx context.Context, username, token string, data []byte) error {
	if _, err := a.Open(ctx, username, token); err != nil {
		return err
	}

	encoded := base64.StdEncoding.EncodeToString(data)
	if len(encoded) > maxData {
		return port.ErrInvalid
	}

	return a.write(ctx, updateRequest{
		SheetName:    sheet,
		Action:       "update",
		ColumnNames:  []string{"Data"},
		Rows:         []string{encoded},
		Token:        a.Token,
		UpdateColumn: "Username",
		UpdateValue:  username,
	})
}

// rawData reads a Data cell as the JSON object it holds. ok is false if it isn't one.
func rawData(text string) ([]byte, bool) {
	raw, ok := decodeData[json.RawMessage](text)
	if !ok {
		return nil, false
	}

	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return nil, false
	}

	return raw, true
}
