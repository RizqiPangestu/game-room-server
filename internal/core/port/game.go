// Package port holds the interfaces between the server's core and everything around it.
//
// The core (package lobby) knows how to accept players, hand out room codes and pass messages along. It knows
// nothing about any game. A game is a plugin: it implements Game and Room, and the core drives it through them.
// Players reach the core through a driving adapter (the WebSocket server), and games reach outside services
// through driven adapters (such as Accounts).
package port

import "context"

// Seat is a player's place in a room: 0 for the first player, 1 for the second, and so on.
type Seat = int

// Client is one connected player, as a room sees it.
type Client interface {
	// Send delivers a message to the player as JSON. It does nothing if the connection is closing.
	Send(message any)
	// Bye tells the player why they're let go, then ends the connection.
	Bye(reason string)
}

// Auth is a saved login a player sends along: their username and session token.
type Auth struct {
	Username string
	Token    string
}

// EntryKind says how a message asks to get into a room.
type EntryKind int

const (
	// Create asks for a new room.
	Create EntryKind = iota + 1
	// Join asks for a free seat in the room with Entry.Code.
	Join
	// Rejoin gives a returning player their seat back, by Entry.Token.
	Rejoin
)

// Entry is the part of a create, join or rejoin message that the core handles itself.
type Entry struct {
	Kind EntryKind
	// Protocol version of the client that sent it. Must equal Game.Protocol.
	Version int
	// Room code, for Join and Rejoin.
	Code string
	// Seat token, for Rejoin.
	Token string
	// A logged-in player, or nil for a guest.
	Auth *Auth
}

// Message is one checked message from a player. Entry is set for create, join and rejoin; Body is the game's
// own form of the message.
type Message[BodyT any] struct {
	Entry *Entry
	Body  BodyT
}

// Game is a plugin: the rules of one game, and how to make rooms for it. BodyT is the game's form of a
// message, and ProfileT what it knows about a logged-in player.
type Game[BodyT, ProfileT any] interface {
	// ID is the game's address on the server, e.g. "wordbound" for /wordbound.
	ID() string
	// Title is shown on the server's status page.
	Title() string
	// Protocol is the message format version. A client with another version is refused.
	Protocol() int
	// Parse checks every field of a raw message. Anyone can connect, so nothing in it can be trusted.
	Parse(raw []byte) (Message[BodyT], bool)
	// LoadPlayer reads what a logged-in player brings to the game. ok is false if the login is wrong, the
	// account can't be read or this server has no accounts.
	LoadPlayer(ctx context.Context, auth Auth) (profile ProfileT, ok bool)
	// NewRoom opens a room for a create message. The room calls closed once, when it closes for good.
	NewRoom(code string, create Message[BodyT], closed func()) Room[BodyT, ProfileT]
}

// Room is one game room. Every method must be safe to call from any goroutine.
type Room[BodyT, ProfileT any] interface {
	// Join seats a new player. profile is what LoadPlayer gave, or the zero ProfileT for a guest. ok is false
	// if the room is full.
	Join(client Client, message Message[BodyT], profile ProfileT) (seat Seat, ok bool)
	// Rejoin gives a seat back to the player with this token. ok is false if there is no such player.
	Rejoin(client Client, token string) (seat Seat, ok bool)
	// Disconnect says this client's connection was lost.
	Disconnect(seat Seat, client Client)
	// Handle runs a message that isn't an entry message.
	Handle(seat Seat, message Message[BodyT])
	// Close ends the room. With a reason, every player is told why.
	Close(reason string)
}

// Accounts is where logged-in players' saves and gold live. DataT is the game's form of a saved game.
type Accounts[DataT any] interface {
	// Enabled is false when this server has no accounts: everyone plays as a guest.
	Enabled() bool
	// Load returns the account behind a saved login, or an error if the login isn't valid or the account
	// can't be read.
	Load(ctx context.Context, username, token string) (*Account[DataT], error)
	// AddGold pays or takes gold, never going below 0, and returns the gold now on the account.
	AddGold(ctx context.Context, username string, delta float64) (float64, error)
}

// Account is a logged-in player's saved data.
type Account[DataT any] struct {
	// Username, as the account has it (lowercase).
	Username string
	// Data is the saved game.
	Data DataT
}
