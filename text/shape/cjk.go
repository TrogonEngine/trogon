package shape

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"unicode"

	"github.com/go-text/typesetting/font"
)

// isCJK reports whether r is Han, kana, Hangul or CJK punctuation and
// full-width forms, which need the CJK fallback face.
func isCJK(r rune) bool {
	return r >= 0x3000 && r <= 0x303f || r >= 0xff00 && r <= 0xffef ||
		unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

// cjkFonts returns system fonts for CJK text: one covering Han and kana and,
// when that one lacks Hangul, one covering Hangul. TROGON_CJK_FONT names a
// TrueType or OpenType file or collection to use first; otherwise fontconfig
// names the installed fonts for Japanese, Chinese and Korean. A collection
// (.ttc, .otc) gives its first font that covers the text. The fonts are not
// embedded: CJK fonts are large, and an editor uses the ones the system has
// (M4a.16).
func cjkFonts() [][]byte {
	native, _ := nativeFonts()
	return findCJKFonts(os.Getenv("TROGON_CJK_FONT"), func(lang string) []string {
		return append(fontconfigBest(lang), fontconfigList(lang)...)
	}, native...)
}

// fontconfigBest returns the file of the upright sans-serif font that the
// system prefers for a language. The list alone is in the order of the file
// names, which puts a Black or Bold file before the Regular one.
func fontconfigBest(lang string) []string {
	out, err := exec.Command("fc-match", "--format", "%{file}", "sans-serif:regular:lang="+lang).Output()
	if err != nil || len(out) == 0 {
		return nil
	}
	return []string{string(out)}
}

// fontconfigList returns the font files fontconfig knows for a language.
func fontconfigList(lang string) []string {
	return fontconfigFiles(":lang=" + lang)
}

func fontconfigFiles(pattern string) []string {
	out, err := exec.Command("fc-list", pattern, "file").Output()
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

func findCJKFonts(override string, list func(lang string) []string, native ...string) [][]byte {
	var candidates []string
	if override != "" {
		candidates = append(candidates, override)
	}
	if list != nil {
		for _, lang := range []string{"ja", "zh-cn", "ko"} {
			candidates = append(candidates, list(lang)...)
		}
	}
	candidates = append(candidates, native...)
	var out [][]byte
	cjkProbes := [...]string{"給水ポンプ水泵", "급수"}
	covered := make([]bool, len(cjkProbes))
	seen := make(map[string]bool)
	for _, path := range candidates {
		if seen[path] {
			continue
		}
		seen[path] = true
		ext := strings.ToLower(path[strings.LastIndexByte(path, '.')+1:])
		if !slices.Contains([]string{"ttf", "otf", "ttc", "otc"}, ext) {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		faces, err := font.ParseTTC(bytes.NewReader(data))
		if err != nil {
			continue
		}
		for n, f := range faces {
			useful := false
			for i, probe := range cjkProbes {
				useful = useful || !covered[i] && covers(f, probe)
			}
			if !useful {
				continue
			}
			single, err := singleFont(data, n)
			if err != nil {
				continue
			}
			for i, probe := range cjkProbes {
				covered[i] = covered[i] || covers(f, probe)
			}
			out = append(out, single)
			if !slices.Contains(covered, false) {
				return out
			}
		}
	}
	return out
}

// singleFont returns font n of the collection data as a font file of its
// own, because the renderer reads single fonts. A file that is not a
// collection is returned as it is.
func singleFont(data []byte, n int) ([]byte, error) {
	if len(data) < 12 || string(data[:4]) != "ttcf" {
		return data, nil
	}
	be := binary.BigEndian
	size := uint64(len(data))
	at := 12 + 4*uint64(n)
	if n < 0 || uint64(n) >= uint64(be.Uint32(data[8:])) || at+4 > size {
		return nil, fmt.Errorf("shape: collection has no font %d", n)
	}
	head := uint64(be.Uint32(data[at:]))
	if head+12 > size {
		return nil, fmt.Errorf("shape: font %d starts outside the collection", n)
	}
	tables := uint64(be.Uint16(data[head+4:]))
	dir := 12 + 16*tables
	if head+dir > size {
		return nil, fmt.Errorf("shape: the table directory of font %d is cut off", n)
	}
	// The tables of one font do not overlap, so together they are no larger
	// than the collection. Offsets count from its start.
	total := dir
	for i := range tables {
		e := data[head+12+16*i:]
		off, length := uint64(be.Uint32(e[8:])), uint64(be.Uint32(e[12:]))
		total += (length + 3) &^ 3
		if off+length > size || total > size+dir+4*tables {
			return nil, fmt.Errorf("shape: table %q of font %d is outside the collection", e[:4], n)
		}
	}
	out := make([]byte, dir, total)
	copy(out, data[head:head+dir])
	for i := range tables {
		e := out[12+16*i : 28+16*i]
		off, length := be.Uint32(e[8:]), be.Uint32(e[12:])
		be.PutUint32(e[8:], uint32(len(out)))
		out = append(out, data[off:uint64(off)+uint64(length)]...)
		out = append(out, make([]byte, -len(out)&3)...)
	}
	return out, nil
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
