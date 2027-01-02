// Package search finds short labels by what a user types.
package search

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
)

// Entry is something to find: its label, and more words that lead to it.
type Entry struct {
	Label string
	Words []string
}

// Find returns the positions of the entries that have every word of a query,
// the best first: those where a word starts with it before those that have it
// in the middle, and the label before the other words. Case and accents do not
// matter. An empty query finds all, in their order.
func Find(query string, entries []Entry) []int {
	q, _ := fold(query)
	words := strings.Fields(q)
	found, ranks := make([]int, 0, len(entries)), make([]int, len(entries))
	for i, e := range entries {
		if ranks[i] = rank(words, e); ranks[i] >= 0 {
			found = append(found, i)
		}
	}
	slices.SortStableFunc(found, func(a, b int) int { return cmp.Compare(ranks[a], ranks[b]) })
	return found
}

// rank returns how far an entry is from the best one, or -1 if it lacks a
// word.
func rank(words []string, e Entry) int {
	sum := 0
	for _, w := range words {
		best := place(w, e.Label)
		for _, x := range e.Words {
			if p := place(w, x); p >= 0 {
				// After the same place in the label.
				best = better(best, 2*max(p, 1))
			}
		}
		if best < 0 {
			return -1
		}
		sum += best
	}
	return sum
}

func better(a, b int) int {
	if a < 0 {
		return b
	}
	return min(a, b)
}

// place returns 0 if a text starts with a word, 1 if a word in it does, 3 if it
// is in the middle of one, and -1 if it is not there.
func place(word, text string) int {
	s, starts := fold(text)
	best := -1
	for from := 0; from < len(s); {
		i := strings.Index(s[from:], word)
		if i < 0 {
			break
		}
		i += from
		switch {
		case i == 0:
			return 0
		case starts[i]:
			best = 1
		case best < 0:
			best = 3
		}
		from = i + 1
	}
	return best
}

// fold returns a text in small letters without accents, and for each byte
// whether a word starts there. One also starts at a capital letter after a
// small one, as in ProgressBar.
func fold(s string) (string, []bool) {
	var b strings.Builder
	var starts []bool
	inside, small := false, false
	for _, r := range s {
		if unicode.Is(unicode.Mn, r) { // an accent on its own
			continue
		}
		letter := unicode.IsLetter(r) || unicode.IsDigit(r)
		start := letter && (!inside || small && unicode.IsUpper(r))
		inside, small = letter, unicode.IsLower(r)
		n := b.Len()
		r = unicode.ToLower(r)
		if plain, ok := plain[r]; ok {
			b.WriteString(plain)
		} else {
			b.WriteRune(r)
		}
		for i := n; i < b.Len(); i++ {
			starts = append(starts, start && i == n)
		}
	}
	return b.String(), starts
}

// plain has the Latin letters with accents.
var plain = func() map[rune]string {
	m := map[rune]string{}
	for _, s := range []string{
		"a àáâãäåāăąǎạảấầẩẫậắằẳẵặ", "ae æǽ", "c çćĉċč", "d ďđð", "e èéêëēĕėęěẹẻẽếềểễệ", "g ĝğġģ", "h ĥħ", "i ìíîïĩīĭįıǐỉị",
		"j ĵ", "k ķ", "l ĺļľŀł", "n ñńņňŉ", "o òóôõöøōŏőơǒọỏốồổỗộớờởỡợ", "oe œ", "r ŕŗř", "s śŝşšș", "ss ß", "t ţťŧț", "th þ",
		"u ùúûüũūŭůűųưǔụủứừửữự", "w ŵ", "y ýÿŷỳỵỷỹ", "z źżž",
	} {
		to, from, _ := strings.Cut(s, " ")
		for _, r := range from {
			m[r] = to
		}
	}
	return m
}()
