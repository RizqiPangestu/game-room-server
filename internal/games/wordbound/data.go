package wordbound

import "encoding/json"

// Game data: the numbers the server decides with. Clients that show them must use the same ones.

// Lang is the language of a room: its words and letters.
type Lang string

const (
	english    Lang = "en"
	indonesian Lang = "id"
)

// Attribute is an enchantment on a letter tile. "" means none (null in JSON).
type Attribute string

const (
	crit      Attribute = "crit"
	double    Attribute = "double"
	freeze    Attribute = "freeze"
	poison    Attribute = "poison"
	lifesteal Attribute = "lifesteal"
	dodge     Attribute = "dodge"
	shatter   Attribute = "shatter"
)

// MarshalJSON writes "" as null.
func (a Attribute) MarshalJSON() ([]byte, error) {
	if a == "" {
		return []byte("null"), nil
	}

	return json.Marshal(string(a))
}

type weighted[T any] struct {
	value  T
	weight float64
}

// Weights for random spawns; double and dodge are mostly earned.
var randomAttrWeights = []weighted[Attribute]{
	{crit, 30}, {poison, 22}, {shatter, 18}, {lifesteal, 16}, {freeze, 12},
}

// Enchantments a hero's passive skill can add.
var passiveAttrWeights = []weighted[Attribute]{
	{crit, 25}, {poison, 22}, {lifesteal, 20}, {shatter, 15}, {dodge, 10}, {freeze, 8},
}

// Combat numbers.
const (
	critMult       = 1.25
	luckyCritMult  = 1.5
	shatterBonus   = 0.25
	shatterTurns   = 3
	poisonTurns    = 3
	lifestealShare = 0.4
	maxDodge       = 2
	maxStack       = 2
)

// HeroID is a playable character.
type HeroID string

// Hero is a character's stats.
type Hero struct {
	HP            float64
	Power         float64
	Armor         float64
	Crit          float64
	TileChance    float64
	MaxTiles      int
	PassiveChance float64
	CharmLuck     float64
}

// luckyCritChance is the chance for any word to be a critical hit, before character bonuses.
const luckyCritChance = 0.08

// heroes are the characters a player can pick.
var heroes = map[HeroID]Hero{
	"pip":   {HP: 100, Power: 1, Armor: 0, Crit: 0.14, TileChance: 0.07, MaxTiles: 3, PassiveChance: 0, CharmLuck: 1},
	"bruna": {HP: 90, Power: 1.2, Armor: 0, Crit: 0, TileChance: 0.05, MaxTiles: 3, PassiveChance: 0, CharmLuck: 1},
	"bodo":  {HP: 106, Power: 0.92, Armor: 0.12, Crit: 0, TileChance: 0.05, MaxTiles: 3, PassiveChance: 0, CharmLuck: 1},
	"luma":  {HP: 95, Power: 0.95, Armor: 0, Crit: 0, TileChance: 0.16, MaxTiles: 5, PassiveChance: 0, CharmLuck: 1},
	"orin":  {HP: 96, Power: 0.95, Armor: 0, Crit: 0, TileChance: 0.05, MaxTiles: 3, PassiveChance: 0.28, CharmLuck: 1.3},
}

// heroOrder lists every hero in a fixed order.
var heroOrder = []HeroID{"pip", "bruna", "bodo", "luma", "orin"}

func isHero(id HeroID) bool {
	_, ok := heroes[id]
	return ok
}

// CharmID is a charm a logged-in player can bring.
type CharmID string

type charmDef struct {
	// Chance to trigger at rank 1, 2 and 3.
	chance [3]float64
	value  float64
}

// Charms.
var charms = map[CharmID]charmDef{
	"eagle":   {[3]float64{0.1, 0.14, 0.18}, 1.5},
	"fang":    {[3]float64{0.2, 0.27, 0.35}, 0.3},
	"venom":   {[3]float64{0.18, 0.24, 0.3}, 3},
	"frost":   {[3]float64{0.08, 0.11, 0.14}, 1},
	"quill":   {[3]float64{0.25, 0.35, 0.45}, 1},
	"buckler": {[3]float64{0.25, 0.32, 0.4}, 0.4},
	"thorn":   {[3]float64{0.25, 0.32, 0.4}, 0.5},
	"feather": {[3]float64{0.08, 0.11, 0.14}, 1},
	"sun":     {[3]float64{0.25, 0.32, 0.4}, 0.06},
	"bell":    {[3]float64{0.25, 0.32, 0.4}, 1},
}

// maxEquipped is how many charms can be taken into one battle.
const maxEquipped = 3

// PetID is a pet a logged-in player can bring.
type PetID string

type petLevel struct {
	cooldown int
	value    float64
	turns    int
}

// Pets, by level.
var pets = map[PetID][3]petLevel{
	"sparky": {{5, 12, 0}, {4, 18, 0}, {4, 26, 0}},
	"pocket": {{7, 0, 0}, {6, 0, 0}, {5, 0, 0}},
	"bloom":  {{5, 0.3, 3}, {5, 0.35, 4}, {5, 0.4, 4}},
}

func isPet(id PetID) bool {
	_, ok := pets[id]
	return ok
}

// Pets start each battle half charged so they cannot open every fight.
func initialPetCooldown(id PetID, level int) int {
	c := pets[id][level-1].cooldown
	return (c + 1) / 2
}

// StageID is a land; a match is fought in front of a random one.
type StageID string

// stages in journey order.
var stages = []StageID{
	"jungle", "graveyard", "pirates", "desert", "greek", "bacteria", "castle", "frost", "candy", "volcano",
	"abyss", "clockwork", "neon", "sky", "gotham",
}

// Letters.

const boardSize = 16

var vowels = map[string]bool{"a": true, "e": true, "i": true, "o": true, "u": true}

type letterSet struct {
	// Relative chance of each letter. The order matters: a random pick walks the list in it.
	weights []weighted[string]
	// Only one of each of these may be on the board at a time.
	rare map[string]bool
	// Most copies of a letter, where it differs from 3 per vowel and 2 per consonant.
	maxSame map[string]int
	// 1 = bronze, 2 = silver, 3 = gold.
	value map[string]int
}

func set(letters ...string) map[string]bool {
	m := map[string]bool{}
	for _, l := range letters {
		m[l] = true
	}

	return m
}

func values(tiers ...[]string) map[string]int {
	m := map[string]int{}
	for i, letters := range tiers {
		for _, l := range letters {
			m[l] = i + 1
		}
	}

	return m
}

var letterSets = map[Lang]letterSet{
	english: {
		weights: []weighted[string]{
			{"e", 12}, {"a", 9}, {"i", 8}, {"o", 8}, {"u", 4},
			{"t", 8}, {"n", 7}, {"s", 7}, {"r", 7}, {"l", 5}, {"d", 4}, {"h", 4}, {"c", 3.5}, {"m", 3}, {"p", 3}, {"g", 3},
			{"b", 2.2}, {"f", 2.2}, {"y", 2}, {"w", 2}, {"k", 1.4}, {"v", 1.2}, {"x", 0.5}, {"j", 0.4}, {"qu", 0.5}, {"z", 0.4},
		},
		rare:    set("qu", "x", "j", "z", "k", "v"),
		maxSame: map[string]int{},
		value: values(
			[]string{"a", "e", "i", "o", "u", "l", "n", "s", "t", "r", "d", "g"},
			[]string{"b", "c", "m", "p", "h", "f", "w", "y", "v", "k"},
			[]string{"j", "x", "qu", "z"},
		),
	},
	indonesian: {
		weights: []weighted[string]{
			{"a", 15}, {"e", 9}, {"i", 8}, {"u", 6.5}, {"o", 4},
			{"n", 8}, {"r", 6}, {"k", 6}, {"t", 5.5}, {"s", 5.5}, {"l", 4.5}, {"m", 4.5}, {"g", 4}, {"p", 3.5}, {"b", 3.2}, {"d", 3},
			{"h", 2.2}, {"c", 1.4}, {"j", 1.3}, {"y", 1}, {"w", 1}, {"f", 0.6}, {"z", 0.3}, {"v", 0.3},
		},
		rare:    set("c", "j", "y", "w", "f", "z", "v"),
		maxSame: map[string]int{"a": 4, "n": 3},
		value: values(
			[]string{"a", "e", "i", "o", "u", "n", "r", "k", "t", "s", "l", "m"},
			[]string{"g", "p", "b", "d", "h", "c", "j", "y", "w"},
			[]string{"f", "z", "v"},
		),
	},
}
