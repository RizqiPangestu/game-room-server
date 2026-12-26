// Package wordbound is the Wordbound PvP game plugin: two players spell words from their own secret boards to
// knock each other out.
package wordbound

import (
	"context"
	"errors"
	"math/rand/v2"

	"github.com/RizqiPangestu/game-room-server/internal/core/port"
)

// ID is the game's address on the server: /wordbound.
const ID = "wordbound"

// Game implements port.Game for Wordbound.
type Game struct {
	cfg      Config
	accounts port.Accounts[Save]
	dicts    map[Lang]*Dictionary
	rng      Rng
}

var _ port.Game[clientMessage, *Profile] = (*Game)(nil)

// New makes the game. When accounts is not Enabled, everyone plays as a guest and there are no gold matches.
func New(cfg Config, accounts port.Accounts[Save]) (*Game, error) {
	if accounts == nil {
		return nil, errors.New("wordbound: accounts is nil")
	}

	return &Game{
		cfg:      cfg,
		accounts: accounts,
		dicts:    newDictionariesByLang(),
		rng:      rand.Float64,
	}, nil
}

// ID implements port.Game.
func (g *Game) ID() string {
	return ID
}

// Title implements port.Game.
func (g *Game) Title() string {
	return "Wordbound PvP"
}

// Protocol implements port.Game.
func (g *Game) Protocol() int {
	return protocol
}

// Parse implements port.Game.
func (g *Game) Parse(raw []byte) (port.Message[clientMessage], bool) {
	return parseMessage(raw)
}

// LoadPlayer implements port.Game. It reads what a player brings to PvP from their saved adventure: their hero,
// stats, equipped charms, the active pet, and their gold. ok is false if the login fails, or the save isn't at
// saveVersion with a known hero and some HP.
func (g *Game) LoadPlayer(ctx context.Context, auth port.Auth) (*Profile, bool) {
	if !g.accounts.Enabled() {
		return nil, false
	}

	acc, err := g.accounts.Load(ctx, auth.Username, auth.Token)
	if err != nil || acc == nil {
		return nil, false
	}

	save := acc.Data
	if save.Version != saveVersion || !isHero(save.Hero) || save.MaxHP < 1 {
		return nil, false
	}

	loadout := Loadout{Charms: equippedCharms(save), Pet: activePet(save), Stats: stats(save)}
	return &Profile{
		Username: acc.Username,
		Gold:     save.Gold,
		Hero:     save.Hero,
		Loadout:  loadout,
		Auth:     auth,
	}, true
}

// NewRoom implements port.Game.
func (g *Game) NewRoom(code string, create port.Message[clientMessage], closed func()) port.Room[clientMessage, *Profile] {
	body := create.Body.(createMessage)
	return newRoom(g, code, body.Lang, body.BestOf, closed)
}
