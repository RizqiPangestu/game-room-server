// Package snackrumble is the Snack Rumble plugin: up to six players race through the same short three-button
// minigames, and earn points for their place in each one.
//
// The room picks the minigames and seeds, keeps the clock and works out the points. The minigames themselves run
// on the players' devices, which report their own scores; the room only limits what a score can be.
package snackrumble

import (
	"context"

	"github.com/RizqiPangestu/game-room-server/internal/core/port"
)

// ID is the game's address on the server: /snackrumble.
const ID = "snackrumble"

// protocol is the message format version.
const protocol = 1

// Profile is what a logged-in player brings. There are no accounts, so it's always empty.
type Profile struct{}

// Game implements port.Game.
type Game struct {
	cfg Config
}

var _ port.Game[clientMessage, Profile] = (*Game)(nil)

// New makes the game.
func New(cfg Config) *Game {
	return &Game{cfg: cfg}
}

// ID implements port.Game.
func (g *Game) ID() string {
	return ID
}

// Title implements port.Game.
func (g *Game) Title() string {
	return "Snack Rumble"
}

// Protocol implements port.Game.
func (g *Game) Protocol() int {
	return protocol
}

// Parse implements port.Game.
func (g *Game) Parse(raw []byte) (port.Message[clientMessage], bool) {
	return parseMessage(raw)
}

// LoadPlayer implements port.Game. Everyone plays as a guest.
func (g *Game) LoadPlayer(context.Context, port.Auth) (Profile, bool) {
	return Profile{}, false
}

// NewRoom implements port.Game.
func (g *Game) NewRoom(code string, _ port.Message[clientMessage], closed func()) port.Room[clientMessage, Profile] {
	return newRoom(g.cfg, code, closed)
}
