package wordbound

import (
	"bufio"
	"bytes"
	"embed"
	"strings"
	"sync"
)

//go:embed words/words.txt words/words-id.txt
var wordFiles embed.FS

// Dictionary is a word list: a set to check words, and the list in file order to search boards.
type Dictionary struct {
	set  map[string]struct{}
	list []string
}

// newDictionary makes a dictionary from words.
func newDictionary(words []string) *Dictionary {
	d := &Dictionary{set: make(map[string]struct{}, len(words))}
	for _, w := range words {
		if w = strings.TrimSpace(w); w == "" {
			continue
		}

		if _, dup := d.set[w]; !dup {
			d.set[w] = struct{}{}
			d.list = append(d.list, w)
		}
	}

	return d
}

// has says whether a word is in the dictionary.
func (d *Dictionary) has(word string) bool {
	_, ok := d.set[word]
	return ok
}

var (
	dictOnce sync.Once
	dicts    map[Lang]*Dictionary
)

// newDictionariesByLang are the built-in word lists, read once.
func newDictionariesByLang() map[Lang]*Dictionary {
	dictOnce.Do(func() {
		dicts = map[Lang]*Dictionary{
			english:    newDictionary(readWords("words/words.txt")),
			indonesian: newDictionary(readWords("words/words-id.txt")),
		}
	})

	return dicts
}

// readWords reads one embedded word list, a word per line.
func readWords(name string) []string {
	data, err := wordFiles.ReadFile(name)
	if err != nil {
		panic(err)
	}

	var words []string
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		words = append(words, sc.Text())
	}

	return words
}
