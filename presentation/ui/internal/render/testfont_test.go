package render

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/internal/fonttest"
)

// FontWith returns a copy of a TrueType font that has glyphs only for the keys
// of chars, each painted as the base font paints its value. It stands in for a
// font that covers another script, without adding one to the repository.
func FontWith(t testing.TB, base []byte, chars map[rune]rune) []byte {
	t.Helper()
	return fonttest.With(t, base, chars)
}

// HebrewChars maps Hebrew, the space, two digits and a comma to the glyphs a
// [FontWith] paints them with.
var HebrewChars = fonttest.Hebrew
