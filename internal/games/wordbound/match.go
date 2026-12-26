package wordbound

import (
	"math"
)

// The rules of one PvP round: two equal sides take turns spelling words from their own, secret board.
//
// Plain functions that take a state and return a new one plus what happened, so they can be tested and
// simulated without a network. Nothing here writes text: each client turns events into its own words.
//
// Logged-in players bring the stats, charms and pet of their adventure (Loadout). They work as in the adventure,
// with "an enemy hits you" meaning the other player's word. Pocket has no items to find in PvP, so it
// enchants letters instead.

// Seat is player 1 (0) or player 2 (1).
type Seat = int

func other(seat Seat) Seat {
	return 1 - seat
}

// pvpHP: adventure HP × this. Sets how long a round lasts.
const pvpHP = 1.15

const maxWord = 16

// Charm is an equipped charm with its rank (1–3).
type Charm struct {
	ID   CharmID `json:"id"`
	Rank int     `json:"rank"`
}

// Pet is a pet with its level (1–3).
type Pet struct {
	ID    PetID `json:"id"`
	Level int   `json:"level"`
}

// Stats are a logged-in player's stats as their adventure saved them: what level-ups, upgrades and bosses gave.
// The hero's own stats come on top, as in the adventure. Nothing is capped.
type Stats struct {
	Level int     `json:"level"`
	MaxHP float64 `json:"maxHp"`
	// Word damage multiplier.
	Power float64 `json:"power"`
	// Share of the other player's word damage blocked.
	Armor float64 `json:"armor"`
	// Extra critical-hit chance.
	Crit float64 `json:"crit"`
	// Extra chance for a new letter to arrive enchanted.
	Luck float64 `json:"luck"`
}

// Loadout is what a player brings from their adventure. Guests bring nothing.
type Loadout struct {
	Charms []Charm `json:"charms"`
	Pet    *Pet    `json:"pet"`
	// nil for a guest, who fights with the hero's own stats.
	Stats *Stats `json:"stats"`
}

// fighterStats is a hero's stats with a logged-in player's adventure stats added, as the adventure adds them.
func fighterStats(id HeroID, s *Stats) Hero {
	h := heroes[id]
	if s != nil {
		h.HP = s.MaxHP
		h.Power *= s.Power
		h.Armor += s.Armor
		h.Crit += s.Crit
		h.TileChance += s.Luck
	}

	return h
}

// noLoadout is a guest's loadout.
func noLoadout() Loadout {
	return Loadout{Charms: []Charm{}}
}

// How many letters Pocket enchants in PvP, by level (there are no items to find).
var pocketTiles = [3]int{1, 2, 3}

var sparkyBurn = DotStatus{PerTurn: 4, Turns: 3}

// DotStatus is a poison: damage per turn, for some turns.
type DotStatus struct {
	PerTurn int `json:"perTurn"`
	Turns   int `json:"turns"`
}

// Shield is Bloom's shield: blocks a share of the other player's word damage.
type Shield struct {
	Value float64 `json:"value"`
	Turns int     `json:"turns"`
}

// Fighter is one side of a round. Pointers are never changed in place: a change makes a new value.
type Fighter struct {
	Hero HeroID
	// The hero's stats, with a logged-in player's adventure stats added.
	Stats  Hero
	Charms []Charm
	Pet    *Pet
	// Turns until the pet acts.
	PetCD  int
	Shield *Shield
	HP     int
	MaxHP  int
	Board  []Tile
	Poison *DotStatus
	// Turns this fighter's armor stays shattered, and how many Shatter tiles did it.
	Shatter       int
	ShatterStacks int
	// Loses its next turn. Freeze never stacks in PvP.
	Frozen bool
	// Can't be frozen again until it has had a turn.
	FreezeImmune bool
	Dodge        int
	Words        int
	LongestWord  string
	BiggestHit   int
}

// Round is the state of one round.
type Round struct {
	Lang     Lang
	Fighters [2]Fighter
	Turn     Seat
	// The winner, or -1 while the round goes on.
	Winner Seat
}

// noWinner is Round.Winner while nobody has won yet.
const noWinner = -1

// Step is what one move led to.
type Step struct {
	Round  Round
	Events []Event
}

func makeFighter(hero HeroID, loadout Loadout, dict *Dictionary, lang Lang, rng Rng) Fighter {
	stats := fighterStats(hero, loadout.Stats)
	maxHP := int(math.Round(stats.HP * pvpHP))
	// Up to 7 boards are dealt until one has a word on it.
	var board []Tile
	for i := 0; i < 7; i++ {
		board = make([]Tile, 0, boardSize)
		for range boardSize {
			board = append(board, Tile{ID: int(lastTileID.Add(1)), Letter: pickLetter(board, rng, lang)})
		}

		if hasPlayableWord(board, dict) {
			break
		}
	}

	petCD := 0
	if loadout.Pet != nil {
		petCD = initialPetCooldown(loadout.Pet.ID, loadout.Pet.Level)
	}

	charms := loadout.Charms
	if charms == nil {
		charms = []Charm{}
	}

	return Fighter{Hero: hero, Stats: stats, Charms: charms, Pet: loadout.Pet, PetCD: petCD, HP: maxHP, MaxHP: maxHP, Board: board}
}

// createRound deals both boards. Going second is made up for with one enchanted tile.
func createRound(heroes [2]HeroID, first Seat, dict *Dictionary, lang Lang, rng Rng, loadouts [2]Loadout) Round {
	fighters := [2]Fighter{
		makeFighter(heroes[0], loadouts[0], dict, lang, rng),
		makeFighter(heroes[1], loadouts[1], dict, lang, rng),
	}

	second := &fighters[other(first)]
	i := int(math.Floor(rng() * float64(len(second.Board))))
	second.Board[i].Attr = pickWeighted(randomAttrWeights, rng)
	return Round{Lang: lang, Fighters: fighters, Turn: first, Winner: noWinner}
}

func hpOf(f [2]Fighter) [2]int {
	return [2]int{f[0].HP, f[1].HP}
}

// proc rolls one of a fighter's charms: its value if it is equipped and triggered. Unequipped charms use no
// randomness.
func proc(f *Fighter, id CharmID, rng Rng) (float64, bool) {
	for _, c := range f.Charms {
		if c.ID != id {
			continue
		}

		// The chance of an unknown charm or rank is 0. Lucky heroes get more, but never above 1.
		chance := 0.0
		if charm, ok := charms[id]; ok && c.Rank >= 1 && c.Rank <= 3 {
			chance = min(1, charm.chance[c.Rank-1]*f.Stats.CharmLuck)
		}

		if rng() >= chance {
			return 0, false
		}

		return charms[id].value, true
	}

	return 0, false
}

func withFighters(round Round, seat Seat, mine, theirs Fighter) Round {
	if seat == 0 {
		round.Fighters = [2]Fighter{mine, theirs}
	} else {
		round.Fighters = [2]Fighter{theirs, mine}
	}

	return round
}

// pickTiles returns the tiles a player picked, in order, or nil if they aren't all on that player's board.
func pickTiles(board []Tile, ids []int) []Tile {
	if len(ids) == 0 || len(ids) > maxWord {
		return nil
	}

	seen := map[int]bool{}
	tiles := make([]Tile, 0, len(ids))
	for _, id := range ids {
		if seen[id] {
			return nil
		}

		seen[id] = true
		found := false
		for _, t := range board {
			if t.ID == id {
				tiles = append(tiles, t)
				found = true
				break
			}
		}

		if !found {
			return nil
		}
	}

	return tiles
}

// Word checks, as errors sent to the player.
const (
	wordOK      = "ok"
	wordShort   = "short"
	wordUnknown = "unknown"
	wordTiles   = "tiles"
)

// checkWord says whether a player may play these tiles.
func checkWord(round Round, seat Seat, ids []int, dict *Dictionary) string {
	tiles := pickTiles(round.Fighters[seat].Board, ids)
	if tiles == nil {
		return wordTiles
	}

	word := wordOf(tiles)
	if len(word) < 3 {
		return wordShort
	}

	if dict.has(word) {
		return wordOK
	}

	return wordUnknown
}

// playWord plays a checked word for the player whose turn it is, then passes the turn.
func playWord(round Round, ids []int, dict *Dictionary, rng Rng) Step {
	seat := round.Turn
	me := round.Fighters[seat]
	foe := round.Fighters[other(seat)]
	hero := me.Stats
	tiles := pickTiles(me.Board, ids)
	if tiles == nil {
		panic("PlayWord needs a word that passed CheckWord")
	}

	word := wordOf(tiles)

	attrs := countAttrs(tiles)
	passive := passiveAttr(hero, attrs, rng)
	if passive != "" {
		attrs.Set(passive, 1)
	}

	usedCharms := []CharmID{}
	guards := []CharmID{}
	dodged := foe.Dodge > 0
	if dodged {
		foe.Dodge--
	} else if _, ok := proc(&foe, "feather", rng); ok {
		dodged = true
		guards = append(guards, "feather")
	}

	damage := 0
	isCrit := false
	healed := 0
	poisoned := 0
	freezeResult := ""
	reflected := 0
	shielded := false

	if !dodged {
		dmg := baseDamage(tiles, hero.Power, round.Lang) * math.Pow(2, float64(attrs.Get(double)))
		stacks := attrs.Get(shatter)
		if foe.Shatter > 0 {
			stacks = max(stacks, foe.ShatterStacks)
		}

		if stacks > 0 {
			dmg *= 1 + shatterBonus*float64(stacks)
		} else {
			dmg *= 1 - foe.Stats.Armor
		}

		if c := attrs.Get(crit); c > 0 {
			dmg *= math.Pow(critMult, float64(c))
			isCrit = true
		} else if rng() < luckyCritChance+hero.Crit {
			dmg *= luckyCritMult
			isCrit = true
		} else if eagle, ok := proc(&me, "eagle", rng); ok {
			dmg *= eagle
			isCrit = true
			usedCharms = append(usedCharms, "eagle")
		}

		if foe.Shield != nil {
			dmg *= 1 - foe.Shield.Value
			shielded = true
		}

		if buckler, ok := proc(&foe, "buckler", rng); ok {
			dmg *= 1 - buckler
			guards = append(guards, "buckler")
		}

		damage = int(math.Max(1, math.Round(dmg)))
		foe.HP = max(0, foe.HP-damage)
		if foe.HP > 0 {
			if thorn, ok := proc(&foe, "thorn", rng); ok {
				reflected = int(math.Max(1, math.Round(float64(damage)*thorn)))
				me.HP = max(0, me.HP-reflected)
				guards = append(guards, "thorn")
			}
		}

		if attrs.Get(shatter) > 0 {
			foe.ShatterStacks = stacks
			foe.Shatter = shatterTurns
		}

		venom, venomed := 0.0, false
		if foe.HP > 0 && attrs.Get(poison) == 0 {
			venom, venomed = proc(&me, "venom", rng)
		}

		if venomed {
			usedCharms = append(usedCharms, "venom")
		}

		if attrs.Get(poison) > 0 || venomed {
			if p := attrs.Get(poison); p > 0 {
				poisoned = poisonTurns * p
			} else {
				poisoned = int(venom)
			}

			foe.Poison = &DotStatus{PerTurn: poisonPerTurn(len(word), hero.Power), Turns: poisoned}
		}

		frosted := false
		if foe.HP > 0 && attrs.Get(freeze) == 0 && !foe.FreezeImmune && !foe.Frozen {
			_, frosted = proc(&me, "frost", rng)
		}

		if frosted {
			usedCharms = append(usedCharms, "frost")
		}

		if attrs.Get(freeze) > 0 || frosted {
			if foe.FreezeImmune || foe.Frozen {
				freezeResult = "resisted"
			} else {
				foe.Frozen = true
				freezeResult = "frozen"
			}
		}

		fang, fanged := 0.0, false
		if !(attrs.Get(lifesteal) > 0 || me.HP >= me.MaxHP || me.HP <= 0) {
			fang, fanged = proc(&me, "fang", rng)
		}

		if fanged {
			usedCharms = append(usedCharms, "fang")
		}

		if (attrs.Get(lifesteal) > 0 || fanged) && me.HP > 0 {
			share := fang
			if l := attrs.Get(lifesteal); l > 0 {
				share = lifestealShare * float64(l)
			}

			healed = min(me.MaxHP-me.HP, int(math.Max(1, math.Round(float64(damage)*share))))
			me.HP += healed
		}
	}

	dodgeGained := min(attrs.Get(dodge), maxDodge-me.Dodge)
	me.Dodge += dodgeGained
	used := map[int]bool{}
	for _, id := range ids {
		used[id] = true
	}

	oldBoard := round.Fighters[seat].Board
	me.Board = refillBoard(me.Board, used, len(word), hero, rng, round.Lang)
	if _, ok := proc(&me, "quill", rng); ok {
		var plain []int
		for i, t := range me.Board {
			if t.Attr == "" && !hasTile(oldBoard, t.ID) {
				plain = append(plain, i)
			}
		}

		if len(plain) > 0 {
			pick := plain[int(math.Floor(rng()*float64(len(plain))))]
			board := append([]Tile(nil), me.Board...)
			board[pick].Attr = pickWeighted(randomAttrWeights, rng)
			me.Board = board
			usedCharms = append(usedCharms, "quill")
		}
	}

	me.Words++
	if len(word) > len(me.LongestWord) {
		me.LongestWord = word
	}

	me.BiggestHit = max(me.BiggestHit, damage)

	next := withFighters(round, seat, me, foe)
	event := WordEvent{
		Type: "word", By: seat, Word: word, Damage: damage, Crit: isCrit, Attrs: attrs, Passive: passive,
		Dodged: dodged, Healed: healed, Poisoned: poisoned, Freeze: nullString(freezeResult), DodgeGained: dodgeGained,
		Charms: usedCharms, Guards: guards, Reflected: reflected, Shielded: shielded, HP: hpOf(next.Fighters),
	}

	if foe.HP <= 0 {
		next.Winner = seat
		return Step{Round: next, Events: []Event{event}}
	}

	// Thorn Ring can knock out the attacker.
	if me.HP <= 0 {
		next.Winner = other(seat)
		return Step{Round: next, Events: []Event{event}}
	}

	return passTurn(next, []Event{event}, dict, rng)
}

func hasTile(board []Tile, id int) bool {
	for _, t := range board {
		if t.ID == id {
			return true
		}
	}

	return false
}

// skipTurn runs out of time: nothing happens and the turn passes.
func skipTurn(round Round, dict *Dictionary, rng Rng) Step {
	return passTurn(round, []Event{SkipEvent{Type: "skip", Target: round.Turn, Reason: "timeout"}}, dict, rng)
}

func rerollFighter(f Fighter, lang Lang, rng Rng) Fighter {
	board := make([]Tile, 0, len(f.Board))
	for _, tile := range f.Board {
		board = append(board, Tile{ID: int(lastTileID.Add(1)), Letter: pickLetter(board, rng, lang), Attr: tile.Attr})
	}

	f.Board = board
	return f
}

// swapLetters gives up the turn for 16 new letters. Enchantments stay. There are no items in PvP, so this is
// the way out of a bad board.
func swapLetters(round Round, dict *Dictionary, rng Rng) Step {
	seat := round.Turn
	me := rerollFighter(round.Fighters[seat], round.Lang, rng)
	next := withFighters(round, seat, me, round.Fighters[other(seat)])
	return passTurn(next, []Event{SimpleEvent{Type: "swap", By: seat}}, dict, rng)
}

// passTurn starts the next player's turn: poison ticks, timed effects count down, and frozen players are
// skipped.
func passTurn(round Round, events []Event, dict *Dictionary, rng Rng) Step {
	current := round
	// A player who was just skipped is immune to freeze, so this ends after two passes at most.
	for {
		seat := other(current.Turn)
		me := current.Fighters[seat]
		foe := current.Fighters[current.Turn]
		if me.Poison != nil {
			p := *me.Poison
			me.HP = max(0, me.HP-p.PerTurn)
			if p.Turns > 1 {
				me.Poison = &DotStatus{PerTurn: p.PerTurn, Turns: p.Turns - 1}
			} else {
				me.Poison = nil
			}

			current = withFighters(current, seat, me, foe)
			current.Turn = seat
			events = append(events, PoisonEvent{Type: "poison", Target: seat, Damage: p.PerTurn, HP: hpOf(current.Fighters)})
			if me.HP <= 0 {
				current.Winner = other(seat)
				return Step{Round: current, Events: events}
			}
		}

		if me.Shatter > 0 {
			me.Shatter--
		}

		if me.Shatter == 0 {
			me.ShatterStacks = 0
		}

		if me.Frozen {
			me.Frozen = false
			me.FreezeImmune = true
			events = append(events, SkipEvent{Type: "skip", Target: seat, Reason: "frozen"})
			current = withFighters(current, seat, me, foe)
			current.Turn = seat
			continue
		}

		me.FreezeImmune = false

		// Their own turn starts: the shield wears off, Cleansing Bell and Sun Amulet roll, and the pet may act.
		if me.Shield != nil {
			if me.Shield.Turns > 1 {
				me.Shield = &Shield{Value: me.Shield.Value, Turns: me.Shield.Turns - 1}
			} else {
				me.Shield = nil
			}
		}

		if me.Poison != nil || me.Shatter > 0 {
			if _, ok := proc(&me, "bell", rng); ok {
				me.Poison = nil
				me.Shatter = 0
				me.ShatterStacks = 0
				events = append(events, CharmEvent{Type: "charm", By: seat, Charm: "bell", Healed: 0, HP: hpOf(withFighters(current, seat, me, foe).Fighters)})
			}
		}

		missing := me.MaxHP - me.HP
		if missing > 0 {
			if sun, ok := proc(&me, "sun", rng); ok {
				healed := min(missing, int(math.Max(1, math.Round(float64(me.MaxHP)*sun))))
				me.HP += healed
				events = append(events, CharmEvent{Type: "charm", By: seat, Charm: "sun", Healed: healed, HP: hpOf(withFighters(current, seat, me, foe).Fighters)})
			}
		}

		petActs := false
		if me.Pet != nil {
			me.PetCD = max(0, me.PetCD-1)
			petActs = me.PetCD == 0
		}

		if petActs {
			pet := *me.Pet
			level := pets[pet.ID][pet.Level-1]
			me.PetCD = level.cooldown
			damage, burn, enchanted := 0, false, 0
			shield := 0.0
			switch pet.ID {
			case "sparky":
				damage = int(level.value)
				foe.HP = max(0, foe.HP-damage)
				if pet.Level == 3 && foe.HP > 0 {
					b := sparkyBurn
					foe.Poison = &b
					burn = true
				}

			case "pocket":
				// Enchants a few random plain tiles.
				before := countEnchanted(me.Board)
				var plain []int
				for i, t := range me.Board {
					if t.Attr == "" && t.Frozen == 0 && !t.Stone {
						plain = append(plain, i)
					}
				}

				plain = shuffle(plain, rng)
				if count := pocketTiles[pet.Level-1]; len(plain) > count {
					plain = plain[:count]
				}

				picked := map[int]bool{}
				for _, i := range plain {
					picked[i] = true
				}

				board := make([]Tile, len(me.Board))
				for i, t := range me.Board {
					if picked[i] {
						t.Attr = pickWeighted(randomAttrWeights, rng)
					}

					board[i] = t
				}

				me.Board = board
				enchanted = countEnchanted(me.Board) - before
			default:
				shield = level.value
				turns := level.turns
				if turns == 0 {
					turns = 3
				}

				me.Shield = &Shield{Value: level.value, Turns: turns}
				if pet.Level == 3 {
					me.Poison = nil
				}
			}

			hp := hpOf(withFighters(current, seat, me, foe).Fighters)
			events = append(events, PetEvent{Type: "pet", By: seat, Pet: pet.ID, Damage: damage, Burn: burn, Enchanted: enchanted, Shield: shield, HP: hp})
			if foe.HP <= 0 {
				won := withFighters(current, seat, me, foe)
				won.Winner = seat
				won.Turn = seat
				return Step{Round: won, Events: events}
			}
		}

		// No word on the board: new letters, enchantments kept.
		for i := 0; i < 5 && !hasPlayableWord(me.Board, dict); i++ {
			board := make([]Tile, 0, len(me.Board))
			for _, tile := range me.Board {
				board = append(board, Tile{ID: int(lastTileID.Add(1)), Letter: pickLetter(board, rng, current.Lang), Attr: tile.Attr})
			}

			me.Board = board
			if i == 0 {
				events = append(events, SimpleEvent{Type: "reshuffle", By: seat})
			}
		}

		next := withFighters(current, seat, me, foe)
		next.Winner = noWinner
		next.Turn = seat
		return Step{Round: next, Events: events}
	}
}

func countEnchanted(board []Tile) int {
	n := 0
	for _, t := range board {
		if t.Attr != "" {
			n++
		}
	}

	return n
}
