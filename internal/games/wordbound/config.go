package wordbound

import "time"

// Config is the game's timing.
type Config struct {
	Turn time.Duration
	// Added to every turn so the other player's attack can finish playing before the clock bites.
	Animation time.Duration
	// How long a player who lost connection may take to come back.
	Reconnect time.Duration
	// Pause between two rounds.
	Break          time.Duration
	MaxMissedTurns int
	// A room where nobody does anything is closed, so an abandoned room doesn't keep the server busy.
	Idle time.Duration
}

// Defaults are the timings used in production.
var Defaults = Config{
	Turn:           turnMS * time.Millisecond,
	Animation:      2 * time.Second,
	Reconnect:      reconnectMS * time.Millisecond,
	Break:          7 * time.Second,
	MaxMissedTurns: maxMissedTurns,
	Idle:           10 * time.Minute,
}
