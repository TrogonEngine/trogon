package shape

import (
	"bytes"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/go-text/typesetting/font"
)

// isCJK reports whether r is Han, kana, Hangul or CJK punctuation and
// full-width forms, which need the CJK fallback face.
func isCJK(r rune) bool {
	return r >= 0x3000 && r <= 0x303f || r >= 0xff00 && r <= 0xffef ||
		unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

// cjkProbes are the texts the CJK fallbacks must cover: Japanese with
// Chinese, then Korean. One font may cover both.
var cjkProbes = []string{"給水ポンプ水泵", "급수"}

// cjkFonts returns system fonts for CJK text: one covering Han and kana and,
// when that one lacks Hangul, one covering Hangul. TROGON_CJK_FONT names a
// TrueType or OpenType file to use first; otherwise fontconfig lists the
// installed fonts for Japanese, Chinese and Korean. Font collections (.ttc)
// are skipped because the renderer reads single fonts. The fonts are not
// embedded: CJK fonts are large, and an editor uses the ones the system has
// (M4a.16).
var cjkFonts = sync.OnceValue(func() [][]byte {
	return findCJKFonts(os.Getenv("TROGON_CJK_FONT"), fontconfigList)
})

// fontconfigList returns the font files fontconfig knows for a language.
func fontconfigList(lang string) []string {
	out, err := exec.Command("fc-list", ":lang="+lang, "file").Output()
	if err != nil {
		return nil
	}
	var files []string
	for _, line := range strings.Split(string(out), "\n") {
		if f := strings.TrimSuffix(strings.TrimSpace(line), ":"); f != "" {
			files = append(files, f)
		}
	}
	slices.Sort(files)
	return files
}

func findCJKFonts(override string, list func(lang string) []string) [][]byte {
	var candidates []string
	if override != "" {
		candidates = append(candidates, override)
	}
	if list != nil {
		for _, lang := range []string{"ja", "zh-cn", "ko"} {
			candidates = append(candidates, list(lang)...)
		}
	}
	var out [][]byte
	covered := make([]bool, len(cjkProbes))
	for _, path := range candidates {
		ext := strings.ToLower(path[strings.LastIndexByte(path, '.')+1:])
		if ext != "ttf" && ext != "otf" {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		f, err := font.ParseTTF(bytes.NewReader(data))
		if err != nil {
			continue
		}
		useful := false
		for i, probe := range cjkProbes {
			if !covered[i] && covers(f, probe) {
				covered[i], useful = true, true
			}
		}
		if useful {
			out = append(out, data)
		}
		if !slices.Contains(covered, false) {
			break
		}
	}
	return out
}

// covers reports whether f has glyphs for every rune of s.
func covers(f *font.Face, s string) bool {
	for _, r := range s {
		if _, ok := f.NominalGlyph(r); !ok {
			return false
		}
	}
	return true
}
