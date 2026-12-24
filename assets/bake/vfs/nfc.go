package vfs

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// nfcUnsafeRanges holds, sorted, the runes that are not combining marks
// but can still make a name non-NFC: the runes NFC replaces (NFC_Quick_Check=No:
// singletons such as U+212B ANGSTROM SIGN, composition exclusions such as
// U+0958, the CJK compatibility ideographs), the conjoining Hangul vowels
// and trailing consonants that compose with a preceding syllable, and
// U+16D67..U+16D68, which compose with a preceding Kirat Rai vowel. Taken
// from Unicode 16.0.0 (Python's unicodedata: every rune whose NFC differs
// from itself, plus every second rune of a primary composite that is not
// a mark, plus every rune whose decomposition starts with one). A rune
// with a canonical decomposition added in a later Unicode version is not
// listed.
func nfcUnsafeRanges() [64][2]rune {
	return [...][2]rune{
		{0x0374, 0x0374},
		{0x037E, 0x037E},
		{0x0387, 0x0387},
		{0x0958, 0x095F},
		{0x09DC, 0x09DD},
		{0x09DF, 0x09DF},
		{0x0A33, 0x0A33},
		{0x0A36, 0x0A36},
		{0x0A59, 0x0A5B},
		{0x0A5E, 0x0A5E},
		{0x0B5C, 0x0B5D},
		{0x0F43, 0x0F43},
		{0x0F4D, 0x0F4D},
		{0x0F52, 0x0F52},
		{0x0F57, 0x0F57},
		{0x0F5C, 0x0F5C},
		{0x0F69, 0x0F69},
		{0x1161, 0x1175},
		{0x11A8, 0x11C2},
		{0x1F71, 0x1F71},
		{0x1F73, 0x1F73},
		{0x1F75, 0x1F75},
		{0x1F77, 0x1F77},
		{0x1F79, 0x1F79},
		{0x1F7B, 0x1F7B},
		{0x1F7D, 0x1F7D},
		{0x1FBB, 0x1FBB},
		{0x1FBE, 0x1FBE},
		{0x1FC9, 0x1FC9},
		{0x1FCB, 0x1FCB},
		{0x1FD3, 0x1FD3},
		{0x1FDB, 0x1FDB},
		{0x1FE3, 0x1FE3},
		{0x1FEB, 0x1FEB},
		{0x1FEE, 0x1FEF},
		{0x1FF9, 0x1FF9},
		{0x1FFB, 0x1FFB},
		{0x1FFD, 0x1FFD},
		{0x2000, 0x2001},
		{0x2126, 0x2126},
		{0x212A, 0x212B},
		{0x2329, 0x232A},
		{0x2ADC, 0x2ADC},
		{0xF900, 0xFA0D},
		{0xFA10, 0xFA10},
		{0xFA12, 0xFA12},
		{0xFA15, 0xFA1E},
		{0xFA20, 0xFA20},
		{0xFA22, 0xFA22},
		{0xFA25, 0xFA26},
		{0xFA2A, 0xFA6D},
		{0xFA70, 0xFAD9},
		{0xFB1D, 0xFB1D},
		{0xFB1F, 0xFB1F},
		{0xFB2A, 0xFB36},
		{0xFB38, 0xFB3C},
		{0xFB3E, 0xFB3E},
		{0xFB40, 0xFB41},
		{0xFB43, 0xFB44},
		{0xFB46, 0xFB4E},
		{0x16D67, 0x16D68},
		{0x1D15E, 0x1D164},
		{0x1D1BB, 0x1D1C0},
		{0x2F800, 0x2FA1D},
	}
}

// isNFCUnsafe reports whether r is in nfcUnsafeRanges.
func isNFCUnsafe(r rune) bool {
	rs := nfcUnsafeRanges()
	i, found := slices.BinarySearchFunc(rs[:], r, func(x [2]rune, r rune) int { return cmp.Compare(x[0], r) })
	if found {
		return true
	}
	return i > 0 && r <= rs[i-1][1]
}

// NFCProblem says why the path element name may not be in NFC, or returns
// "" when it is. See the package documentation for how conservative it is.
func NFCProblem(name string) string {
	if !utf8.ValidString(name) {
		return "is not valid UTF-8; paths are UTF-8 in NFC"
	}
	for _, r := range name {
		switch {
		case unicode.Is(unicode.M, r):
			return fmt.Sprintf("holds the combining mark %U; paths are NFC on every OS and in the pak, and the check accepts no combining marks: use the precomposed character", r)
		case isNFCUnsafe(r):
			return fmt.Sprintf("holds %U, which is not NFC or can compose with what precedes it; paths are NFC on every OS and in the pak: rename it to its NFC form", r)
		}
	}
	return ""
}

// FoldKey returns s case-folded: every rune replaced by the smallest rune
// of its simple case-folding orbit, so "K", "k" and U+212A KELVIN SIGN
// fold alike.
func FoldKey(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		m := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			m = min(m, f)
		}
		b.WriteRune(m)
	}
	return b.String()
}
