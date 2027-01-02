// Package fonttest makes fonts for tests: copies of a font that cover the
// letters of another script, drawn as letters the font has.
package fonttest

import (
	"encoding/binary"
	"maps"
	"math"
	"slices"
	"testing"
	"unicode"

	"github.com/trogonengine/canvas/text"
)

// tableSize checks the 32-bit offsets and lengths in the TrueType directory.
func tableSize(t testing.TB, n int) uint32 {
	t.Helper()
	if size := int64(n); size >= 0 && size <= math.MaxUint32 {
		return uint32(size)
	}
	t.Fatalf("invalid TrueType size %d", n)
	return 0
}

// With returns a copy of a TrueType font that has glyphs only for the keys
// of chars, each painted as the base font paints its value. It stands in for a
// font that covers another script, without adding one to the repository.
func With(t testing.TB, base []byte, chars map[rune]rune) []byte {
	t.Helper()
	source, err := text.NewFontSource(base)
	if err != nil {
		t.Fatal(err)
	}

	// A cmap with one format 12 subtable: one group for each character.
	be := binary.BigEndian
	cmap := be.AppendUint16(nil, 0)
	cmap = be.AppendUint16(cmap, 1)  // subtables
	cmap = be.AppendUint16(cmap, 3)  // Windows
	cmap = be.AppendUint16(cmap, 10) // full Unicode
	cmap = be.AppendUint32(cmap, 12) // offset
	cmap = be.AppendUint32(cmap, 12<<16)
	cmap = be.AppendUint32(cmap, tableSize(t, 16+12*len(chars)))
	cmap = be.AppendUint32(cmap, 0) // language
	cmap = be.AppendUint32(cmap, tableSize(t, len(chars)))
	for _, r := range slices.Sorted(maps.Keys(chars)) {
		gid := source.Parsed().GlyphIndex(chars[r])
		if gid == 0 {
			t.Fatalf("base font has no %q", chars[r])
		}
		if r >= 0 && r <= unicode.MaxRune {
			cmap = be.AppendUint32(cmap, uint32(r))
			cmap = be.AppendUint32(cmap, uint32(r))
			cmap = be.AppendUint32(cmap, uint32(gid))
		} else {
			t.Fatalf("invalid character %U", r)
		}
	}

	// Append it and point the table directory there.
	out := slices.Clone(base)
	for len(out)%4 != 0 {
		out = append(out, 0)
	}
	for i := range int(be.Uint16(out[4:])) {
		if entry := out[12+16*i:]; string(entry[:4]) == "cmap" {
			be.PutUint32(entry[8:], tableSize(t, len(out)))
			be.PutUint32(entry[12:], tableSize(t, len(cmap)))
			return append(out, cmap...)
		}
	}
	t.Fatal("base font has no cmap table")
	return nil
}

// Hebrew maps Hebrew, the space, two digits and a comma to the glyphs a
// [With] paints them with.
var Hebrew = map[rune]rune{
	'ש': 'W', 'ל': 'H', 'ו': 'i', 'ם': 'O', 'ע': 'Y', 'ָ': '.',
	' ': ' ', '1': '1', '2': '2', ',': ',',
}

// Arabic maps the letters of سلام and عليكم, the space and two Arabic-Indic
// digits to the glyphs a [With] paints them with. Each letter has one form:
// these fonts do not join Arabic letters.
var Arabic = map[rune]rune{
	'س': 'S', 'ل': 'L', 'ا': 'A', 'م': 'M', 'ع': 'E', 'ي': 'Y', 'ك': 'K',
	' ': ' ', '١': '1', '٢': '2',
}
