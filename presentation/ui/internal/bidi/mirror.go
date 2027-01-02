package bidi

import xbidi "golang.org/x/text/unicode/bidi"

// closing returns the closing bracket of the opening bracket r. The pairs of
// BidiBrackets.txt are next to each other, or one apart, as [ and ] are.
func closing(r rune) rune {
	if p, _ := xbidi.LookupRune(r + 1); p.IsBracket() && !p.IsOpeningBracket() {
		return r + 1
	}
	return r + 2
}

// opening returns the opening bracket of the closing bracket r.
func opening(r rune) rune {
	for _, o := range [...]rune{r - 1, r - 2} {
		if p, _ := xbidi.LookupRune(o); p.IsOpeningBracket() && closing(o) == r {
			return o
		}
	}
	return r
}

// canonical returns the bracket that r is canonically equivalent to, for the
// two pairs of angle brackets that have one (BD16).
func canonical(r rune) rune {
	switch r {
	case 0x2329:
		return 0x3008
	case 0x232A:
		return 0x3009
	}
	return r
}

// mirrors are the mirrored characters other than brackets that text in a
// user interface has.
var mirrors = map[rune]rune{
	'<': '>', '>': '<', '«': '»', '»': '«', '‹': '›', '›': '‹',
	'≤': '≥', '≥': '≤', '≪': '≫', '≫': '≪', '∕': '⧵', '⧵': '∕',
}

// Mirror returns the character that r is shown as on a right-to-left level:
// the other one of a pair of brackets, or of a few other mirrored
// characters, and else r itself (UAX #9 L4).
func Mirror(r rune) rune {
	if r < 0x80 && r != '(' && r != ')' && r != '[' && r != ']' && r != '{' && r != '}' && r != '<' && r != '>' {
		return r
	}
	if p, _ := xbidi.LookupRune(r); p.IsBracket() {
		if p.IsOpeningBracket() {
			return closing(r)
		}
		return opening(r)
	}
	if m, ok := mirrors[r]; ok {
		return m
	}
	return r
}
