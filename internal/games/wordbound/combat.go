package wordbound

import (
	"bytes"
	"encoding/json"
	"math"
	"strconv"
)

// AttrCounts is how many tiles of each enchantment a word used (at most maxStack each), in the order they
// were first seen. It is written as a JSON object in that order.
type AttrCounts struct {
	order []Attribute
	n     map[Attribute]int
}

// Get is the count of one enchantment, 0 if none.
func (a AttrCounts) Get(attr Attribute) int {
	return a.n[attr]
}

// Set changes the count of one enchantment.
func (a *AttrCounts) Set(attr Attribute, count int) {
	if a.n == nil {
		a.n = map[Attribute]int{}
	}

	if _, ok := a.n[attr]; !ok {
		a.order = append(a.order, attr)
	}

	a.n[attr] = count
}

// MarshalJSON writes the counts as an object, in order.
func (a AttrCounts) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, attr := range a.order {
		if i > 0 {
			b.WriteByte(',')
		}

		b.WriteString(strconv.Quote(string(attr)))
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(a.n[attr]))
	}

	b.WriteByte('}')
	return b.Bytes(), nil
}

// UnmarshalJSON reads counts, for tests.
func (a *AttrCounts) UnmarshalJSON(data []byte) error {
	var m map[Attribute]int
	if err := json.Unmarshal(data, &m); err != nil {
		return err
	}

	for k, v := range m {
		a.Set(k, v)
	}

	return nil
}

func countAttrs(tiles []Tile) AttrCounts {
	var counts AttrCounts
	for _, t := range tiles {
		if t.Attr != "" {
			counts.Set(t.Attr, min(maxStack, counts.Get(t.Attr)+1))
		}
	}

	return counts
}

func baseDamage(tiles []Tile, power float64, lang Lang) float64 {
	word := wordOf(tiles)
	letters := 0
	for _, t := range tiles {
		letters += letterValue(t.Letter, lang)
	}

	return float64(letters) * lengthMultiplier(len(word)) * power
}

// passiveAttr is a hero's passive skill: sometimes a word triggers an enchantment none of its tiles have.
func passiveAttr(hero Hero, n AttrCounts, rng Rng) Attribute {
	if hero.PassiveChance == 0 || rng() >= hero.PassiveChance {
		return ""
	}

	var options []weighted[Attribute]
	for _, w := range passiveAttrWeights {
		if n.Get(w.value) == 0 {
			options = append(options, w)
		}
	}

	if len(options) == 0 {
		return ""
	}

	return pickWeighted(options, rng)
}

// poisonPerTurn is the damage per turn of a poison put on by a word.
func poisonPerTurn(wordLength int, power float64) int {
	return int(math.Max(2, math.Round(2+float64(float64(wordLength)*0.6*power))))
}

// refillBoard replaces used tiles in place and hands out enchanted tiles.
func refillBoard(board []Tile, used map[int]bool, wordLength int, hero Hero, rng Rng, lang Lang) []Tile {
	next := make([]Tile, len(board))
	present := make([]bool, len(board))
	for i, t := range board {
		if !used[t.ID] {
			next[i], present[i] = t, true
		}
	}

	var fresh []int // indexes of new tiles
	for i := range next {
		if present[i] {
			continue
		}

		existing := make([]Tile, 0, len(next))
		for j, t := range next {
			if present[j] {
				existing = append(existing, t)
			}
		}

		next[i], present[i] = Tile{ID: int(lastTileID.Add(1)), Letter: pickLetter(existing, rng, lang)}, true
		fresh = append(fresh, i)
	}

	specials := 0
	for _, t := range next {
		if t.Attr != "" {
			specials++
		}
	}

	for _, i := range fresh {
		if specials >= hero.MaxTiles {
			break
		}

		if rng() < hero.TileChance {
			next[i].Attr = pickWeighted(randomAttrWeights, rng)
			specials++
		}
	}

	var rewards []Attribute
	if wordLength >= 5 {
		if rng() < 0.5 {
			rewards = append(rewards, dodge)
		} else {
			rewards = append(rewards, crit)
		}
	}

	if wordLength >= 6 {
		rewards = append(rewards, double)
	}

	if wordLength >= 8 {
		rewards = append(rewards, pickWeighted(randomAttrWeights, rng))
	}

	var plain []int
	for _, i := range fresh {
		if next[i].Attr == "" {
			plain = append(plain, i)
		}
	}

	plain = shuffle(plain, rng)
	for k, attr := range rewards {
		if k < len(plain) {
			next[plain[k]].Attr = attr
		}
	}

	return next
}
