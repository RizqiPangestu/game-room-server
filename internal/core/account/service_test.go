package account

import "testing"

func TestValidPassword(t *testing.T) {
	cases := map[string]bool{
		"abcd": true, "hunter 2": true, "pässwörd": true, "😀😀": true, // two emoji are 4 browser characters
		"abc": false, "": false, "=abcd": false, "+abcd": false, "-abcd": false, "@abcd": false,
		"ab\ncd": false, "ab\u200bcd": false, string(make([]byte, 65)): false,
	}

	for password, want := range cases {
		if got := ValidPassword(password); got != want {
			t.Errorf("%q: %v, want %v", password, got, want)
		}
	}
}

func TestCleanUsername(t *testing.T) {
	cases := map[string]string{" Tari ": "tari", "a_1": "a_1", "ab": "", "1abc": "", "abcdefghijklmnopq": "", "ta-ri": ""}
	for raw, want := range cases {
		got, ok := CleanUsername(raw)
		if ok != (want != "") || (ok && got != want) {
			t.Errorf("%q: %q %v", raw, got, ok)
		}
	}
}

func TestSavedGame(t *testing.T) {
	if out, ok := savedGame([]byte(`{ "version": 7, "b": [1, 2] }`)); !ok || string(out) != `{"version":7,"b":[1,2]}` {
		t.Fatalf("%s %v", out, ok)
	}

	for _, bad := range []string{`[]`, `null`, `{"version":"7"}`, `{}`, `7`} {
		if _, ok := savedGame([]byte(bad)); ok {
			t.Errorf("%s accepted", bad)
		}
	}
}
