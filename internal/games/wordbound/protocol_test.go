package wordbound

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/RizqiPangestu/game-room-server/internal/core/port"
)

func TestCleanNickname(t *testing.T) {
	cases := map[string]string{
		"  Ana\u200b ":      "Ana",
		"A\tB\n\nC":         "A B C",
		"Ééééééééééééééééé": "Éééééééééééééé",
		"e\u0301x":          "e\u0301x",
		"😀😀😀😀😀😀😀😀😀😀😀😀😀😀😀": "😀😀😀😀😀😀😀😀😀😀😀😀😀😀",
		"a  \u00a0 b": "a b",
		"\u200b ":     "",
	}

	for in, want := range cases {
		if got := cleanNickname(in); got != want {
			t.Errorf("CleanNickname(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCleanCode(t *testing.T) {
	cases := map[string]string{"ab-c d": "ABCD", "straße": "STRAE", "bcdfghj": "BCDFG"}
	for in, want := range cases {
		if got := cleanCode(in); got != want {
			t.Errorf("CleanCode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseMessage(t *testing.T) {
	good := map[string]clientMessage{
		`{"type":"create","v":2,"nickname":" Ana ","hero":"bruna","lang":"en","bestOf":3,"auth":null}`: createMessage{"Ana", "bruna", english, 3},
		`{"type":"join","v":2,"nickname":"Budi","hero":"luma","code":"bcdfg"}`:                         joinMessage{"Budi", "luma"},
		`{"type":"rejoin","v":2,"code":"BCDFG","token":"abc"}`:                                         rejoinMessage{},
		`{"type":"bestOf","bestOf":1}`:                                                                 bestOfMessage{1},
		`{"type":"bet","bet":250}`:                                                                     betMessage{250},
		`{"type":"hero","hero":"orin"}`:                                                                heroMessage{"orin"},
		`{"type":"ready","ready":false}`:                                                               readyMessage{false},
		`{"type":"word","tiles":[1,2,3]}`:                                                              wordMessage{[]int{1, 2, 3}},
		`{"type":"swap"}`:                                                                              swapMessage{},
		`{"type":"leave"}`:                                                                             leaveMessage{},
	}

	for raw, want := range good {
		m, ok := parseMessage([]byte(raw))
		if !ok || !reflect.DeepEqual(m.Body, want) {
			t.Errorf("ParseMessage(%s) = %+v, %v", raw, m.Body, ok)
		}
	}

	bad := []string{
		`not json`, `[]`, `null`, `{}`, `{"type":"nope"}`,
		`{"type":"create","v":2,"nickname":"A","hero":"bruna","lang":"fr","bestOf":3}`,
		`{"type":"create","v":2,"nickname":"A","hero":"bruna","lang":"en","bestOf":2}`,
		`{"type":"join","v":2,"nickname":"\u200b ","hero":"pip","code":"BCDFG"}`,
		`{"type":"join","v":2,"nickname":"C","hero":"constructor","code":"BCDFG"}`,
		`{"type":"rejoin","v":2,"code":"BCDFG"}`,
		`{"type":"bet","bet":30}`,
		`{"type":"ready","ready":"yes"}`,
		`{"type":"word","tiles":["1"]}`,
		`{"type":"word","tiles":[1.5]}`,
		`{"type":"word","tiles":[1,2,3,4,5,6,7,8,9,10,11,12,13,14,15,16,17]}`,
		`{"type":"word"}`,
		`{"type":"bet"}`,
		`{"type":"join","v":2,"nickname":"A","hero":"pip","code":5}`,
		`{"type":"create","v":2,"nickname":"A","hero":"pip","lang":"id","bestOf":1,"auth":{"username":1}}`,
		`{"type":"create","v":2.5,"nickname":"A","hero":"pip","lang":"id","bestOf":1}`,
	}

	for _, raw := range bad {
		if m, ok := parseMessage([]byte(raw)); ok {
			t.Errorf("ParseMessage(%s) accepted: %+v", raw, m)
		}
	}
}

func TestParseMessageEntries(t *testing.T) {
	m, _ := parseMessage([]byte(`{"type":"join","v":2,"nickname":"Tari","hero":"pip","code":"x-bcd","auth":{"username":"tari","token":"t"}}`))
	want := &port.Entry{Kind: port.Join, Version: 2, Code: "XBCD", Auth: &port.Auth{Username: "tari", Token: "t"}}
	if !reflect.DeepEqual(m.Entry, want) {
		t.Fatalf("entry %+v", m.Entry)
	}

	m, _ = parseMessage([]byte(`{"type":"create","nickname":"A","hero":"pip","lang":"id","bestOf":1,"auth":null}`))
	if m.Entry.Version != 0 || m.Entry.Auth != nil {
		t.Fatalf("no version means 0, a null login means none: %+v", m.Entry)
	}

	if m, _ := parseMessage([]byte(`{"type":"ready","ready":true}`)); m.Entry != nil {
		t.Fatal("ready isn't an entry")
	}
}

// fakeAccounts hands out one save, whatever the login.
type fakeAccounts struct {
	save Save
}

func (f fakeAccounts) Enabled() bool {
	return true
}

func (f fakeAccounts) Load(context.Context, string, string) (*port.Account[Save], error) {
	return &port.Account[Save]{Username: "tari", Data: f.save}, nil
}

func (f fakeAccounts) AddGold(context.Context, string, float64) (float64, error) {
	return 0, nil
}

// profileFromSave is what LoadPlayer makes of a save.
func profileFromSave(t *testing.T, save Save) (*Profile, bool) {
	t.Helper()
	g, err := New(Defaults, fakeAccounts{save: save})
	if err != nil {
		t.Fatal(err)
	}

	return g.LoadPlayer(context.Background(), port.Auth{Username: "tari", Token: "t"})
}

func TestNewNeedsAccounts(t *testing.T) {
	if _, err := New(Defaults, nil); err == nil {
		t.Fatal("nil accounts were accepted")
	}
}

func TestProfileFromSave(t *testing.T) {
	save := Save{
		Version: saveVersion, Hero: "bodo", Gold: 120,
		Charms:   map[CharmID]int{"eagle": 2, "fang": 1, "sun": 3, "bell": 1, "quill": 4},
		Equipped: []CharmID{"eagle", "venom", "quill", "fang", "sun", "bell"},
		Pets:     map[PetID]int{"bloom": 2}, Pet: "bloom",
		Level: 23, MaxHP: 250, Power: 2.4, Armor: 0.3, Crit: 0.21, Luck: 0.1,
	}

	p, ok := profileFromSave(t, save)
	if !ok {
		t.Fatal("refused")
	}

	// venom isn't owned and quill's rank isn't one, so they are skipped; only three are taken.
	want := Loadout{
		Charms: []Charm{{"eagle", 2}, {"fang", 1}, {"sun", 3}}, Pet: &Pet{"bloom", 2},
		Stats: &Stats{Level: 23, MaxHP: 250, Power: 2.4, Armor: 0.3, Crit: 0.21, Luck: 0.1},
	}
	if p.Gold != 120 || p.Hero != "bodo" || !reflect.DeepEqual(p.Loadout, want) || p.Username != "tari" {
		t.Fatalf("profile %+v", p)
	}
}

func TestProfileSkipsPetsItCantUse(t *testing.T) {
	cases := map[string]Save{
		"no pet":      {Version: saveVersion, Hero: "pip", MaxHP: 100, Pets: map[PetID]int{"bloom": 2}},
		"unknown pet": {Version: saveVersion, Hero: "pip", MaxHP: 100, Pets: map[PetID]int{"dragon": 2}, Pet: "dragon"},
		"not owned":   {Version: saveVersion, Hero: "pip", MaxHP: 100, Pet: "bloom"},
		"bad level":   {Version: saveVersion, Hero: "pip", MaxHP: 100, Pets: map[PetID]int{"bloom": 4}, Pet: "bloom"},
	}

	for name, save := range cases {
		p, ok := profileFromSave(t, save)
		if !ok || p.Loadout.Pet != nil || p.Loadout.Charms == nil {
			t.Errorf("%s: %+v %v", name, p, ok)
		}
	}
}

func TestProfileRefusesOtherSaves(t *testing.T) {
	cases := map[string]Save{
		"no version":     {Hero: "pip", MaxHP: 100},
		"old version":    {Version: saveVersion - 1, Hero: "pip", MaxHP: 100},
		"future version": {Version: saveVersion + 1, Hero: "pip", MaxHP: 100},
		"no hero":        {Version: saveVersion, MaxHP: 100},
		"unknown hero":   {Version: saveVersion, Hero: "constructor", MaxHP: 100},
		"no HP":          {Version: saveVersion, Hero: "pip"},
	}

	for name, save := range cases {
		if p, ok := profileFromSave(t, save); ok {
			t.Errorf("%s: accepted %+v", name, p)
		}
	}
}

func TestSaveReadsJSON(t *testing.T) {
	raw := `{"version":7,"stage":3,"progress":{"jungle":6},"hero":"luma","gold":40,"charms":{"eagle":2},` +
		`"equipped":["eagle"],"pets":{},"pet":null,"lang":"en"}`

	var save Save
	if err := json.Unmarshal([]byte(raw), &save); err != nil {
		t.Fatal(err)
	}

	want := Save{Version: 7, Hero: "luma", Gold: 40, Charms: map[CharmID]int{"eagle": 2}, Equipped: []CharmID{"eagle"}, Pets: map[PetID]int{}}
	if !reflect.DeepEqual(save, want) {
		t.Fatalf("save %+v", save)
	}
}
