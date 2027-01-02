package fonts_test

import (
	"bytes"
	"testing"

	"github.com/go-text/typesetting/font"
	"github.com/trogonengine/trogon/presentation/text/fonts"
)

// Every script used by the default fallback chain must work offline.
func TestEmbeddedCoverage(t *testing.T) {
	for _, tc := range []struct {
		name   string
		data   []byte
		sample string
	}{
		{"Inter Regular", fonts.InterRegular, "SãoPaulo"},
		{"Inter Bold", fonts.InterBold, "SãoPaulo"},
		{"Noto Sans Arabic", fonts.NotoSansArabic, "مَرْحَبًا"},
		{"Noto Sans Devanagari", fonts.NotoSansDevanagari, "नमस्तेक्षत्रियहिन्दी"},
		{"Noto Sans Hebrew", fonts.NotoSansHebrew, "שָׁלוֹם"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			face, err := font.ParseTTF(bytes.NewReader(tc.data))
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range tc.sample {
				if glyph, ok := face.NominalGlyph(r); !ok || glyph == 0 {
					t.Errorf("missing glyph for %U", r)
				}
			}
		})
	}
}
