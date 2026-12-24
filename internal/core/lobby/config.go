package lobby

import "time"

// Config holds the core's limits. Games have their own settings.
type Config struct {
	// A connection that doesn't create or join a room within this time is dropped.
	Hello time.Duration
	// How often connections are checked; one that didn't answer the last check is dropped.
	Ping time.Duration
	// Most open rooms.
	MaxRooms int
	// Most connections at once.
	MaxConnections int
	// Most messages one connection may send per RateWindow. Anything faster isn't a person.
	MaxMessages int
}

// rateWindow is the period MaxMessages counts over.
const rateWindow = 5 * time.Second

// maxWrongCodes is how many wrong room codes one connection may try, so nobody can guess their way into a room.
const maxWrongCodes = 8

// Defaults are the limits used in production.
var Defaults = Config{
	Hello:          15 * time.Second,
	Ping:           10 * time.Second,
	MaxRooms:       200,
	MaxConnections: 450,
	MaxMessages:    30,
}
