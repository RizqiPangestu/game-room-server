package snackrumble

import "time"

// minigame is what the server knows about a minigame: its name and how long it's played. The rules run on each
// player's device, from the seed the room sends.
type minigame struct {
	id   string
	play time.Duration
}

var minigames = []minigame{
	{"skewer", 14 * time.Second},
	{"cracker", 14 * time.Second},
	{"delivery", 16 * time.Second},
	{"bonk", 15 * time.Second},
	{"pour", 16 * time.Second},
	{"gongs", 18 * time.Second},
	{"chickens", 18 * time.Second},
	{"drums", 16 * time.Second},
	{"odd", 13 * time.Second},
	{"hands", 15 * time.Second},
	{"kite", 15 * time.Second},
	{"pole", 15 * time.Second},
	{"sack", 15 * time.Second},
	{"photo", 15 * time.Second},
	{"tower", 16 * time.Second},
	{"balloon", 15 * time.Second},
	{"itch", 14 * time.Second},
	{"snore", 16 * time.Second},
}

const (
	maxPlayers  = 6
	minPlayers  = 2
	heroCount   = 6
	maxNickname = 14
	// No real player gets near this in any minigame.
	maxScore = 1000
)

// roundOptions is how many rounds the host can pick, and the first is the default. At most one of each minigame.
var roundOptions = []int{5, 7, 10}

// placePoints is what the best scores of a round earn. Everyone after that earns 0.
var placePoints = []int{5, 3, 2, 1}

// award turns round scores into points. Equal scores share a place, and a score of 0 earns nothing.
func award(scores []int) []int {
	points := make([]int, len(scores))
	for i, score := range scores {
		place := 0
		for _, other := range scores {
			if other > score {
				place++
			}
		}

		if score > 0 && place < len(placePoints) {
			points[i] = placePoints[place]
		}
	}

	return points
}
