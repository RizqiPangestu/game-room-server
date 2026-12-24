package wordbound

import (
	"math"
	"strings"
	"sync/atomic"
)

// Rng returns a number in [0, 1), like Math.random.
type Rng func() float64

// Tile is one letter on a board.
type Tile struct {
	ID int `json:"id"`
	// Lowercase letter, or "qu" for the combined Qu tile.
	Letter string    `json:"letter"`
	Attr   Attribute `json:"attr"`
	// Turns this tile stays frozen (adventure only; always 0 in PvP).
	Frozen int `json:"frozen"`
	// Turned to stone (adventure only; always false in PvP).
	Stone bool `json:"stone"`
}

// Tile ids are unique across the server, so one player's ids never say anything about another's board.
var lastTileID atomic.Int64

func letterValue(letter string, lang Lang) int {
	if v, ok := letterSets[lang].value[letter]; ok {
		return v
	}

	return 1
}

// pickLetter picks a letter that keeps the board balanced, given the tiles already on it.
func pickLetter(existing []Tile, rng Rng, lang Lang) string {
	ls := letterSets[lang]
	counts := map[string]int{}
	nVowels := 0
	for _, t := range existing {
		counts[t.Letter]++
		if vowels[t.Letter] {
			nVowels++
		}
	}

	filled := len(existing)
	targetMin := int(math.Round(float64(filled+1) * 0.3))
	targetMax := int(math.Round(float64(filled+1) * 0.45))

	var pool []weighted[string]
	for _, w := range ls.weights {
		isVowel := vowels[w.value]
		count := counts[w.value]
		if nVowels < targetMin && !isVowel {
			continue
		}

		if nVowels >= targetMax && isVowel {
			continue
		}

		if ls.rare[w.value] && count >= 1 {
			continue
		}

		most, ok := ls.maxSame[w.value]
		if !ok {
			most = 2
			if isVowel {
				most = 3
			}
		}

		if count >= most {
			continue
		}

		pool = append(pool, w)
	}

	if len(pool) == 0 {
		pool = ls.weights
	}

	// A weighted pick, as pickWeighted does.
	total := 0.0
	for _, w := range pool {
		total += w.weight
	}

	roll := float64(rng() * total)
	for _, w := range pool {
		roll -= w.weight
		if roll <= 0 {
			return w.value
		}
	}

	return pool[len(pool)-1].value
}

func wordOf(tiles []Tile) string {
	var b strings.Builder
	for _, t := range tiles {
		b.WriteString(t.Letter)
	}

	return b.String()
}

func lengthMultiplier(length int) float64 {
	table := []float64{0, 0, 0, 1, 1.3, 1.6, 2, 2.4, 2.9}
	if length < len(table) {
		return table[length]
	}

	return 2.9 + float64(length-8)*0.5
}

// hasPlayableWord is true if some dictionary word of 3+ letters can be built from the usable tiles.
func hasPlayableWord(board []Tile, dict *Dictionary) bool {
	var pool [27]int // index 26 = "qu"
	for _, t := range board {
		if t.Frozen > 0 || t.Stone {
			continue
		}

		if t.Letter == "qu" {
			pool[26]++
		} else if i := int(t.Letter[0]) - 'a'; i >= 0 && i < 26 {
			pool[i]++
		}
	}

	var need [27]int
	for _, word := range dict.list {
		if len(word) > 12 {
			continue
		}

		need = [27]int{}
		ok := true
		for i := 0; i < len(word); i++ {
			idx := int(word[i]) - 'a'
			if word[i] == 'q' {
				idx = 26
				i++
			}

			if idx < 0 || idx > 26 {
				continue
			}

			need[idx]++
			if need[idx] > pool[idx] {
				ok = false
				break
			}
		}

		if ok {
			return true
		}
	}

	return false
}

func pickWeighted[T any](entries []weighted[T], rng Rng) T {
	total := 0.0
	for _, e := range entries {
		total += e.weight
	}

	roll := float64(rng() * total)
	for _, e := range entries {
		roll -= e.weight
		if roll <= 0 {
			return e.value
		}
	}

	return entries[len(entries)-1].value
}

func shuffle[T any](items []T, rng Rng) []T {
	a := append([]T(nil), items...)
	for i := len(a) - 1; i > 0; i-- {
		j := int(math.Floor(rng() * float64(i+1)))
		a[i], a[j] = a[j], a[i]
	}

	return a
}
