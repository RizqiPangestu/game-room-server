package snackrumble

import "time"

// Config is the game's timing.
type Config struct {
	// HowTo is how long the next minigame's explanation waits for everyone to be ready, so one player who isn't
	// there can't hold up the others.
	HowTo time.Duration
	// Intro is the countdown.
	Intro time.Duration
	// Grace is added to every round, so a score sent at the last moment still arrives.
	Grace time.Duration
	// Results is how long the standings show after each round.
	Results time.Duration
	// How long a player who lost connection may take to come back.
	Reconnect time.Duration
	// A room where nobody does anything is closed, so an abandoned room doesn't keep the server busy.
	Idle time.Duration
}

// Defaults are the timings used in production.
var Defaults = Config{
	HowTo:     60 * time.Second,
	Intro:     2500 * time.Millisecond,
	Grace:     2 * time.Second,
	Results:   6 * time.Second,
	Reconnect: 30 * time.Second,
	Idle:      10 * time.Minute,
}
