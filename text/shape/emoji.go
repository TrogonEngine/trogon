package shape

import (
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"
)

// Route supplementary pictographs, flags and skin tones through the shaper
// even for a single rune. A family must reach HarfBuzz as a joined run.
func isEmoji(r rune) bool {
	return r >= 0x1f000 && r <= 0x1faff
}

func systemEmoji() *parsed {
	if f := readEmoji(os.Getenv("TROGON_EMOJI_FONT")); f != nil {
		return f
	}
	_, native := nativeFonts()
	for _, path := range append(fontconfigFiles(":charset=1f468"), native...) {
		if f := readEmoji(path); f != nil {
			return f
		}
	}
	return nil
}

// Bitmap and layered colour fonts can advertise the same characters as an
// outline font. Require a visible joined family glyph in the renderer's
// outline path before selecting the face.
func readEmoji(path string) *parsed {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".otf", ".ttf":
	default:
		return nil
	}
	const limit = 32 << 20
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return nil
	}
	candidate, err := parseFont(data)
	if err != nil {
		return nil
	}
	gt := font.NewFace(candidate.font)
	if !covers(gt, "👨👩👧") {
		return nil
	}
	var hb shaping.HarfbuzzShaper
	chars := []rune("👨‍👩‍👧")
	run := hb.Shape(shaping.Input{Text: chars, RunEnd: len(chars), Face: gt, Size: fixed.I(shapeSize), Direction: di.DirectionLTR})
	if len(run.Glyphs) != 1 || run.Glyphs[0].GlyphID == 0 {
		return nil
	}
	outline, ok := gt.GlyphDataOutline(run.Glyphs[0].GlyphID)
	if !ok || len(outline.Segments) == 0 {
		return nil
	}
	return candidate
}
