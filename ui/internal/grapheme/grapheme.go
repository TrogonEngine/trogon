// Package grapheme finds the boundaries of user-perceived characters
// (grapheme clusters) in rune slices, for line breaking and text editing.
package grapheme

import "unicode"

const zeroWidthJoiner = '\u200D'

// Boundary reports whether runes may be split before index i
// without separating a user-perceived character. It covers the cluster rules
// of UAX #29 that matter for laid-out text: combining marks, emoji sequences,
// flags, Hangul jamo and Indic conjuncts.
func Boundary(runes []rune, i int) bool {
	if i <= 0 || i >= len(runes) {
		return true
	}
	prev, r := runes[i-1], runes[i]
	switch {
	case extendsCluster(r), prev == zeroWidthJoiner:
		return false
	case isRegionalIndicator(prev) && isRegionalIndicator(r):
		// Flags are pairs: split only after an even number of indicators.
		n := 0
		for j := i - 1; j >= 0 && isRegionalIndicator(runes[j]); j-- {
			n++
		}
		return n%2 == 0
	case prev >= 0x1100 && prev <= 0x115F, prev >= 0xA960 && prev <= 0xA97C: // Hangul lead jamo
		return !unicode.Is(unicode.Hangul, r)
	case isVirama(prev):
		return !unicode.IsLetter(r)
	}
	return true
}

// extendsCluster reports whether r always belongs to the preceding character.
func extendsCluster(r rune) bool {
	switch {
	case unicode.Is(unicode.M, r), // marks, including variation selectors
		r == zeroWidthJoiner, r == '\u200C',
		r >= 0x1F3FB && r <= 0x1F3FF, // emoji skin tones
		r >= 0xE0020 && r <= 0xE007F, // emoji tag sequences
		r == 0xFF9E, r == 0xFF9F,     // halfwidth kana voicing marks
		r >= 0x1160 && r <= 0x11FF, // Hangul vowel and tail jamo
		r >= 0xD7B0 && r <= 0xD7FF:
		return true
	}
	return false
}

func isRegionalIndicator(r rune) bool { return r >= 0x1F1E6 && r <= 0x1F1FF }

// isVirama reports whether r joins the consonants around it into a conjunct,
// in the scripts where UAX #29 keeps those together.
func isVirama(r rune) bool {
	switch r {
	case 0x094D, 0x09CD, 0x0ACD, 0x0B4D, 0x0C4D, 0x0D4D:
		return true
	}
	return false
}

// Prev returns the cluster boundary before i, or 0.
func Prev(runes []rune, i int) int {
	i = min(i, len(runes))
	i--
	for i > 0 && !Boundary(runes, i) {
		i--
	}
	return max(i, 0)
}

// Next returns the cluster boundary after i, or len(runes).
func Next(runes []rune, i int) int {
	i = max(i, 0)
	i++
	for i < len(runes) && !Boundary(runes, i) {
		i++
	}
	return min(i, len(runes))
}
