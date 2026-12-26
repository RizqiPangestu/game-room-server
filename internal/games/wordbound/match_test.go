package wordbound

import (
	"encoding/json"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

var dict = newDictionariesByLang()[english]

// Never lucky: no crits, no passive, no random power-up tiles.
func unlucky() float64 {
	return 0.999
}

// Always rolls the lowest number: every charm that is equipped triggers.
func lucky() float64 {
	return 0
}

func tiles(letters string, attrs ...Attribute) []Tile {
	letters += strings.Repeat("e", max(0, 16-len(letters)))
	out := make([]Tile, 0, 16)
	for i, ch := range letters {
		t := Tile{ID: 1000 + i, Letter: string(ch)}
		if i < len(attrs) {
			t.Attr = attrs[i]
		}

		out = append(out, t)
	}

	return out
}

func round(heroes [2]HeroID, attrs ...Attribute) Round {
	r := createRound(heroes, 0, dict, english, rand.Float64, [2]Loadout{noLoadout(), noLoadout()})
	for i := range r.Fighters {
		r.Fighters[i].Board = tiles("castlegarden", attrs...)
	}

	return r
}

var pips = [2]HeroID{"pip", "pip"}
var castle = []int{1000, 1001, 1002, 1003, 1004, 1005}

func wordEvent(t *testing.T, events []Event) WordEvent {
	t.Helper()
	for _, e := range events {
		if w, ok := e.(WordEvent); ok {
			return w
		}
	}

	t.Fatal("no word event")
	return WordEvent{}
}

func patch(r Round, seat Seat, change func(f *Fighter)) Round {
	change(&r.Fighters[seat])
	return r
}

func enchanted(board []Tile) int {
	n := 0
	for _, t := range board {
		if t.Attr != "" {
			n++
		}
	}

	return n
}

func TestSecondPlayerStartsWithOnePowerUpTile(t *testing.T) {
	for _, first := range []Seat{0, 1} {
		r := createRound([2]HeroID{"luma", "orin"}, first, dict, english, rand.Float64, [2]Loadout{noLoadout(), noLoadout()})
		if r.Turn != first {
			t.Fatalf("turn %d, want %d", r.Turn, first)
		}

		if n := enchanted(r.Fighters[first].Board); n != 0 {
			t.Fatalf("first player has %d power-ups", n)
		}

		if n := enchanted(r.Fighters[other(first)].Board); n != 1 {
			t.Fatalf("second player has %d power-ups", n)
		}

		if r.Fighters[0].Dodge+r.Fighters[1].Dodge != 0 {
			t.Fatal("nobody starts with a dodge")
		}
	}
}

func TestWordsAreCheckedAgainstOwnBoardAndDictionary(t *testing.T) {
	r := round(pips)
	cases := []struct {
		ids  []int
		want string
	}{
		{castle, wordOK},
		{[]int{1000, 1001}, wordShort},
		{[]int{1000, 1002, 1003}, wordUnknown},
		{[]int{1000, 1000, 1001}, wordTiles},
		{[]int{1000, 1001, 5}, wordTiles},
		{[]int{}, wordTiles},
	}

	for _, c := range cases {
		if got := checkWord(r, 0, c.ids, dict); got != c.want {
			t.Errorf("CheckWord(%v) = %s, want %s", c.ids, got, c.want)
		}
	}
}

func TestAWordHitsReplacesTilesAndPassesTheTurn(t *testing.T) {
	before := round(pips)
	step := playWord(before, castle, dict, unlucky)
	after := step.Round
	e := wordEvent(t, step.Events)
	if after.Turn != 1 {
		t.Fatal("the turn passes")
	}

	if e.Damage <= 0 {
		t.Fatal("no damage")
	}

	if after.Fighters[1].HP != before.Fighters[1].HP-e.Damage {
		t.Fatal("HP doesn't match the damage")
	}

	if len(after.Fighters[0].Board) != 16 {
		t.Fatal("board isn't full")
	}

	for _, tile := range after.Fighters[0].Board {
		if slices.Contains(castle, tile.ID) {
			t.Fatal("a used tile stayed")
		}
	}

	if e.Word != "castle" || e.HP != [2]int{after.Fighters[0].HP, after.Fighters[1].HP} {
		t.Fatalf("event: %+v", e)
	}
}

func TestTheSameWordCanBeUsedAgain(t *testing.T) {
	r := playWord(round(pips), castle, dict, unlucky).Round
	r = skipTurn(r, dict, unlucky).Round
	r = patch(r, 0, func(f *Fighter) {
		f.Board = tiles("castlegarden")
	})

	if checkWord(r, 0, castle, dict) != wordOK {
		t.Fatal("refused")
	}
}

func TestCharactersArmorBlocksPowerAdds(t *testing.T) {
	hit := func(heroes [2]HeroID) int {
		return wordEvent(t, playWord(round(heroes), castle, dict, unlucky).Events).Damage
	}

	if hit([2]HeroID{"bruna", "pip"}) <= hit(pips) {
		t.Error("Bruna should hit harder")
	}

	if hit([2]HeroID{"pip", "bodo"}) >= hit(pips) {
		t.Error("Bodo should take less")
	}
}

func TestPassiveSkillAddsAnEnchantment(t *testing.T) {
	e := wordEvent(t, playWord(round([2]HeroID{"orin", "pip"}), castle, dict, lucky).Events)
	if e.Passive == "" || e.Attrs.Get(e.Passive) != 1 {
		t.Fatalf("passive %q attrs %v", e.Passive, e.Attrs)
	}

	if p := wordEvent(t, playWord(round(pips), castle, dict, lucky).Events).Passive; p != "" {
		t.Fatalf("Pip has no passive, got %q", p)
	}
}

func TestFreezeSkipsOneTurnAndDoesntStack(t *testing.T) {
	step := playWord(round(pips, freeze, freeze), castle, dict, unlucky)
	if f := wordEvent(t, step.Events).Freeze; f == nil || *f != "frozen" {
		t.Fatalf("freeze = %v", f)
	}

	var skips []SkipEvent
	for _, e := range step.Events {
		if s, ok := e.(SkipEvent); ok {
			skips = append(skips, s)
		}
	}

	if !slices.Equal(skips, []SkipEvent{{Type: "skip", Target: 1, Reason: "frozen"}}) {
		t.Fatalf("skips: %+v", skips)
	}

	if step.Round.Turn != 0 {
		t.Fatal("the frozen player lost one turn")
	}

	again := playWord(patch(step.Round, 0, func(f *Fighter) {
		f.Board = tiles("castlegarden", freeze)
	}), castle, dict, unlucky)

	if f := wordEvent(t, again.Events).Freeze; f == nil || *f != "resisted" {
		t.Fatalf("freeze again = %v", f)
	}

	if again.Round.Turn != 1 {
		t.Fatal("the other player gets their turn")
	}
}

func TestADodgeAvoidsDamageAndEffects(t *testing.T) {
	r := patch(round(pips, poison, freeze, lifesteal), 1, func(f *Fighter) {
		f.Dodge = 1
	})

	r = patch(r, 0, func(f *Fighter) {
		f.HP = 50
	})

	step := playWord(r, castle, dict, unlucky)
	after := step.Round
	if !wordEvent(t, step.Events).Dodged {
		t.Fatal("not dodged")
	}

	if after.Fighters[1].HP != after.Fighters[1].MaxHP || after.Fighters[1].Poison != nil || after.Fighters[1].Dodge != 0 {
		t.Fatalf("defender: %+v", after.Fighters[1])
	}

	if after.Fighters[0].HP != 50 {
		t.Fatal("no lifesteal on a dodge")
	}
}

func TestPoisonTicksAndCanWinTheRound(t *testing.T) {
	step := playWord(round(pips, poison), castle, dict, unlucky)
	ticked := false
	for _, e := range step.Events {
		if p, ok := e.(PoisonEvent); ok && p.Target == 1 {
			ticked = true
		}
	}

	if !ticked || step.Round.Fighters[1].Poison == nil || step.Round.Fighters[1].Poison.Turns != 2 {
		t.Fatalf("poison: %v %+v", ticked, step.Round.Fighters[1].Poison)
	}

	dying := patch(step.Round, 1, func(f *Fighter) {
		f.HP = 1
	})

	back := skipTurn(dying, dict, unlucky).Round
	end := skipTurn(back, dict, unlucky)
	if end.Round.Winner != 0 {
		t.Fatalf("winner %d", end.Round.Winner)
	}
}

func TestSwappingLettersCostsTheTurnAndKeepsPowerUps(t *testing.T) {
	r := swapLetters(round(pips, crit), dict, rand.Float64).Round
	if r.Turn != 1 {
		t.Fatal("the turn passes")
	}

	if r.Fighters[0].Board[0].Attr != crit {
		t.Fatal("power-up lost")
	}

	for _, tile := range r.Fighters[0].Board {
		if tile.ID >= 1000 && tile.ID <= 1015 {
			t.Fatal("old tile kept")
		}
	}
}

func TestARoundAlwaysEnds(t *testing.T) {
	for _, hero := range heroOrder {
		r := createRound([2]HeroID{hero, "pip"}, 0, dict, english, rand.Float64, [2]Loadout{noLoadout(), noLoadout()})
		for i := 0; i < 400 && r.Winner == noWinner; i++ {
			r = patch(r, r.Turn, func(f *Fighter) {
				f.Board = tiles("castlegarden")
			})

			r = playWord(r, castle, dict, rand.Float64).Round
			for _, f := range r.Fighters {
				if f.HP < 0 || f.HP > f.MaxHP {
					t.Fatalf("HP out of range: %d/%d", f.HP, f.MaxHP)
				}
			}
		}

		if r.Winner == noWinner {
			t.Fatalf("%s: no winner", hero)
		}
	}
}

func TestBoardsAlwaysHaveAPlayableWord(t *testing.T) {
	for _, lang := range []Lang{english, indonesian} {
		d := newDictionariesByLang()[lang]
		r := createRound(pips, 0, d, lang, rand.Float64, [2]Loadout{noLoadout(), noLoadout()})
		for i := 0; i < 30 && r.Winner == noWinner; i++ {
			r = swapLetters(r, d, rand.Float64).Round
			if len(r.Fighters[r.Turn].Board) != 16 || !hasPlayableWord(r.Fighters[r.Turn].Board, d) {
				t.Fatalf("%s: board without a word", lang)
			}
		}
	}
}

/* ------------------------------------------------------------------ charms and pets from the adventure */

func TestCharmsBucklerSoftensAndThornReflects(t *testing.T) {
	plain := playWord(round(pips), castle, dict, lucky)
	guarded := playWord(patch(round(pips), 1, func(f *Fighter) {
		f.Charms = []Charm{{"buckler", 3}, {"thorn", 3}}
	}), castle, dict, lucky)

	hit := wordEvent(t, plain.Events)
	blocked := wordEvent(t, guarded.Events)
	if blocked.Damage >= hit.Damage {
		t.Fatal("buckler didn't soften the hit")
	}

	if !slices.Equal(blocked.Guards, []CharmID{"buckler", "thorn"}) {
		t.Fatalf("guards %v", blocked.Guards)
	}

	if want := int(max(1, math.Round(float64(blocked.Damage)*0.5))); blocked.Reflected != want {
		t.Fatalf("reflected %d, want %d", blocked.Reflected, want)
	}

	if guarded.Round.Fighters[0].HP != guarded.Round.Fighters[0].MaxHP-blocked.Reflected {
		t.Fatal("reflected damage not taken")
	}
}

func TestCharmsSwiftFeatherDodges(t *testing.T) {
	step := playWord(patch(round(pips), 1, func(f *Fighter) {
		f.Charms = []Charm{{"feather", 1}}
	}), castle, dict, lucky)

	e := wordEvent(t, step.Events)
	if !e.Dodged || !slices.Equal(e.Guards, []CharmID{"feather"}) {
		t.Fatalf("event %+v", e)
	}

	if step.Round.Fighters[1].HP != step.Round.Fighters[1].MaxHP {
		t.Fatal("took damage")
	}
}

func TestUnequippedCharmsUseNoRandomness(t *testing.T) {
	calls := 0
	counting := func() float64 {
		calls++
		return 0.999
	}

	playWord(round(pips), castle, dict, counting)
	plainCalls := calls
	calls = 0
	playWord(patch(round(pips), 0, func(f *Fighter) {
		f.Charms = []Charm{}
	}), castle, dict, counting)

	if calls != plainCalls {
		t.Fatalf("%d calls, want %d", calls, plainCalls)
	}
}

func TestPetsActAtTheStartOfTheirTurn(t *testing.T) {
	r := patch(round(pips), 0, func(f *Fighter) {
		f.Pet = &Pet{"sparky", 1}
		f.PetCD = 1
	})

	r = skipTurn(r, dict, unlucky).Round // player 2's turn
	step := skipTurn(r, dict, unlucky)   // back to player 1: Sparky is ready
	var pet *PetEvent
	for _, e := range step.Events {
		if p, ok := e.(PetEvent); ok {
			pet = &p
		}
	}

	if pet == nil || pet.Damage != 12 {
		t.Fatalf("pet event %+v", pet)
	}

	if step.Round.Fighters[1].HP != step.Round.Fighters[1].MaxHP-12 || step.Round.Fighters[0].PetCD != 5 {
		t.Fatalf("after: %+v", step.Round.Fighters)
	}
}

func TestBloomShieldSoftensWords(t *testing.T) {
	plain := wordEvent(t, playWord(round(pips), castle, dict, unlucky).Events)
	shielded := wordEvent(t, playWord(patch(round(pips), 1, func(f *Fighter) {
		f.Shield = &Shield{Value: 0.4, Turns: 2}
	}), castle, dict, unlucky).Events)

	if !shielded.Shielded || shielded.Damage >= plain.Damage {
		t.Fatalf("plain %d, shielded %+v", plain.Damage, shielded)
	}
}

func TestSunAmuletHeals(t *testing.T) {
	r := patch(round(pips), 0, func(f *Fighter) {
		f.Charms = []Charm{{"sun", 3}}
		f.HP = 50
	})

	r = skipTurn(r, dict, unlucky).Round
	step := skipTurn(r, dict, lucky)
	var sun *CharmEvent
	for _, e := range step.Events {
		if c, ok := e.(CharmEvent); ok {
			sun = &c
		}
	}

	if sun == nil || sun.Charm != "sun" || step.Round.Fighters[0].HP != 50+sun.Healed {
		t.Fatalf("sun %+v", sun)
	}
}

/* ------------------------------------------------------------------ JSON clients read */

func TestEventJSON(t *testing.T) {
	step := playWord(round(pips, crit, poison, crit), castle, dict, unlucky)
	raw, err := json.Marshal(wordEvent(t, step.Events))
	if err != nil {
		t.Fatal(err)
	}

	want := `{"type":"word","by":0,"word":"castle","damage":`
	if !strings.HasPrefix(string(raw), want) {
		t.Fatalf("got %s", raw)
	}

	for _, part := range []string{`"attrs":{"crit":2,"poison":1}`, `"passive":null`, `"freeze":null`, `"charms":[]`, `"guards":[]`} {
		if !strings.Contains(string(raw), part) {
			t.Errorf("missing %s in %s", part, raw)
		}
	}

	tile, _ := json.Marshal(Tile{ID: 7, Letter: "qu"})
	if string(tile) != `{"id":7,"letter":"qu","attr":null,"frozen":0,"stone":false}` {
		t.Errorf("tile %s", tile)
	}
}

/* ------------------------------------------------------------------ stats from the adventure */

func TestAdventureStatsComeAlong(t *testing.T) {
	strong := Loadout{Charms: []Charm{}, Stats: &Stats{Level: 30, MaxHP: 250, Power: 2, Armor: 0.3, Crit: 0.1, Luck: 0.1}}
	r := createRound(pips, 0, dict, english, rand.Float64, [2]Loadout{strong, noLoadout()})
	for i := range r.Fighters {
		r.Fighters[i].Board = tiles("castlegarden")
	}

	// HP is the adventure's max HP, longer by pvpHP like everyone's; a guest has the hero's own.
	if r.Fighters[0].MaxHP != 288 || r.Fighters[0].HP != 288 || r.Fighters[1].MaxHP != 115 {
		t.Fatalf("HP %d/%d and %d", r.Fighters[0].HP, r.Fighters[0].MaxHP, r.Fighters[1].MaxHP)
	}

	// The hero's stats come on top, as in the adventure.
	s := r.Fighters[0].Stats
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	if !near(s.Power, 2) || !near(s.Armor, 0.3) || !near(s.Crit, 0.24) || !near(s.TileChance, 0.17) {
		t.Fatalf("stats %+v", s)
	}

	guest := round(pips)
	plain := wordEvent(t, playWord(guest, castle, dict, unlucky).Events).Damage
	strongHit := wordEvent(t, playWord(r, castle, dict, unlucky).Events).Damage
	if want := int(math.Round(float64(plain) * 2)); strongHit < want-1 || strongHit > want+1 {
		t.Fatalf("strong word did %d, want about %d (a guest's does %d)", strongHit, want, plain)
	}

	r.Turn = 1
	blocked := wordEvent(t, playWord(r, castle, dict, unlucky).Events).Damage
	if want := int(math.Round(float64(plain) * 0.7)); blocked < want-1 || blocked > want+1 {
		t.Fatalf("armor let %d through, want about %d", blocked, want)
	}
}

func TestStatsAreNotCapped(t *testing.T) {
	huge := Loadout{Charms: []Charm{}, Stats: &Stats{MaxHP: 5000, Power: 40, Armor: 0.95, Crit: 2, Luck: 1}}
	r := createRound(pips, 0, dict, english, rand.Float64, [2]Loadout{huge, noLoadout()})
	if r.Fighters[0].MaxHP != 5750 {
		t.Fatalf("max HP %d", r.Fighters[0].MaxHP)
	}

	r.Fighters[0].Board = tiles("castlegarden")
	// Crit above 1: every word is a critical hit.
	if w := wordEvent(t, playWord(r, castle, dict, unlucky).Events); !w.Crit {
		t.Fatal("no crit")
	}
}
