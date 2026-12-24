package wordbound

import (
	"bufio"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
)

// testdata/reference-words.csv was made with the reference implementation of the rules: every pair of
// heroes plays "castle" with five sets of power-ups, once never lucky and once always lucky, against charms
// on both sides. The Go rules must give the same numbers, to the point.
func TestSameResultsAsReference(t *testing.T) {
	f, err := os.Open("testdata/reference-words.csv")
	if err != nil {
		t.Fatal(err)
	}

	defer f.Close()
	attrSets := [][]Attribute{{}, {crit}, {double, shatter}, {poison, lifesteal}, {crit, crit, double}}
	rngs := []Rng{unlucky, lucky}
	sc := bufio.NewScanner(f)
	n := 0
	for sc.Scan() {
		want := sc.Text()
		var a, b string
		var ai, ri int
		parts := strings.Split(want, ",")
		a, b = parts[0], parts[1]
		fmt.Sscan(parts[2], &ai)
		fmt.Sscan(parts[3], &ri)
		r := createRound([2]HeroID{HeroID(a), HeroID(b)}, 0, dict, english, rand.Float64, [2]Loadout{noLoadout(), noLoadout()})
		for i := range r.Fighters {
			r.Fighters[i].Board = tiles("castlegarden", attrSets[ai]...)
		}

		r.Fighters[1].Charms = []Charm{{"buckler", 2}, {"thorn", 1}}
		r.Fighters[0].Charms = []Charm{{"eagle", 3}, {"fang", 2}, {"venom", 1}}
		r.Fighters[0].HP = 40
		step := playWord(r, castle, dict, rngs[ri])
		w := wordEvent(t, step.Events)
		join := func(ids []CharmID) string {
			s := make([]string, len(ids))
			for i, id := range ids {
				s[i] = string(id)
			}

			return strings.Join(s, "+")
		}

		got := fmt.Sprintf("%s,%s,%d,%d,%d,%d,%d,%d,%d,%d,%s,%s", a, b, ai, ri, w.Damage, w.Healed, w.Reflected, w.Poisoned,
			step.Round.Fighters[0].HP, step.Round.Fighters[1].HP, join(w.Charms), join(w.Guards))
		if got != want {
			t.Errorf("got  %s\nwant %s", got, want)
		}

		n++
	}

	if n != 250 {
		t.Fatalf("%d cases, want 250", n)
	}
}
