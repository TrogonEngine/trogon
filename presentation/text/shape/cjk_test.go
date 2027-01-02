package shape

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/go-text/typesetting/font"
	ot "github.com/go-text/typesetting/font/opentype"

	"github.com/trogonengine/trogon/presentation/text/fonts"
)

func TestIsCJK(t *testing.T) {
	for _, r := range "給水ポンプぽ급。Ａ" {
		if !isCJK(r) || !NeedsShaping(string(r)) {
			t.Errorf("%q not CJK", r)
		}
	}
	for _, r := range "aé1Ж" {
		if isCJK(r) {
			t.Errorf("%q is CJK", r)
		}
	}
}

func TestFindCJKFont(t *testing.T) {
	dir := t.TempDir()
	latin := filepath.Join(dir, "inter.ttf")
	if err := os.WriteFile(latin, fonts.InterRegular, 0o600); err != nil {
		t.Fatal(err)
	}
	junk := filepath.Join(dir, "junk.otf")
	if err := os.WriteFile(junk, []byte("not a font"), 0o600); err != nil {
		t.Fatal(err)
	}
	list := func(lang string) []string {
		return []string{filepath.Join(dir, "collection.ttc"), filepath.Join(dir, "missing.ttf"), junk, latin}
	}
	// Missing files, unparsable files and fonts without CJK glyphs are all
	// skipped.
	if findCJKFonts("", list) != nil {
		t.Fatal("a font without CJK glyphs was chosen")
	}
	if findCJKFonts(latin, nil) != nil {
		t.Fatal("override without CJK glyphs was chosen")
	}
	if got := fontconfigList("xx-nonexistent"); len(got) != 0 {
		t.Fatalf("fontconfig listed %q for an unknown language", got)
	}
}

// TestCJKLayout shapes Japanese with the system fallback when one exists.
func TestCJKLayout(t *testing.T) {
	found := cjkFonts()
	if len(found) == 0 {
		t.Skip("no CJK font installed (set TROGON_CJK_FONT)")
	}
	data := found[0]
	l := Layout("給水ポンプ", 20, false)
	if offsets, _ := l.Stops(); len(offsets) != 6 || l.Glyphs() != 5 || !coversData(data, "給水ポンプ") {
		t.Fatalf("stops %v, %d glyphs", offsets, l.Glyphs())
	}
	if w := l.Width(); w < 80 || w > 120 {
		t.Fatalf("width %.1f, want about five 20 px em squares", w)
	}
	img := l.Render(110, 30, 0, 22, color.Black)
	ink := 0
	for i := 3; i < len(img.Pix); i += 4 {
		if img.Pix[i] > 0 {
			ink++
		}
	}
	if ink < 300 {
		t.Fatalf("only %d inked pixels", ink)
	}
}

func coversData(data []byte, s string) bool {
	f, err := font.ParseTTF(bytes.NewReader(data))
	return err == nil && covers(f, s)
}

// cover returns Inter with every rune of s drawn as its a.
func cover(t *testing.T, s string) []byte {
	t.Helper()
	ld, err := ot.NewLoader(bytes.NewReader(fonts.InterRegular))
	if err != nil {
		t.Fatal(err)
	}
	f, err := font.NewFont(ld)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := f.NominalGlyph('a')
	runes := []rune(s)
	slices.Sort(runes)
	runes = slices.Compact(runes)
	// One format 12 subtable with a group a rune.
	be := binary.BigEndian
	cmap := []byte{0, 0, 0, 1, 0, 3, 0, 10, 0, 0, 0, 12, 0, 12, 0, 0}
	cmap = be.AppendUint32(cmap, uint32(16+12*len(runes)))
	cmap = be.AppendUint32(cmap, 0)
	cmap = be.AppendUint32(cmap, uint32(len(runes)))
	for _, r := range runes {
		cmap = be.AppendUint32(cmap, uint32(r))
		cmap = be.AppendUint32(cmap, uint32(r))
		cmap = be.AppendUint32(cmap, uint32(a))
	}
	var tables []ot.Table
	for _, tag := range ld.Tables() {
		content, err := ld.RawTable(tag)
		if err != nil {
			t.Fatal(err)
		}
		if tag == ot.MustNewTag("cmap") {
			content = cmap
		}
		tables = append(tables, ot.Table{Tag: tag, Content: content})
	}
	slices.SortFunc(tables, func(a, b ot.Table) int { return cmp.Compare(a.Tag, b.Tag) })
	return ot.WriteTTF(tables)
}

// collect joins font files into a collection.
func collect(files ...[]byte) []byte {
	be := binary.BigEndian
	out := be.AppendUint32([]byte("ttcf\x00\x01\x00\x00"), uint32(len(files)))
	at := len(out) + 4*len(files)
	for _, f := range files {
		out = be.AppendUint32(out, uint32(at))
		at += len(f)
	}
	for _, f := range files {
		base := len(out)
		out = append(out, f...)
		for i := range int(be.Uint16(f[4:])) {
			e := out[base+12+16*i+8:]
			be.PutUint32(e, be.Uint32(e)+uint32(base))
		}
	}
	return out
}

func TestFindCJKFontInCollection(t *testing.T) {
	han, hangul := cover(t, "給水ポンプ水泵"), cover(t, "급수")
	file := filepath.Join(t.TempDir(), "cjk.TTC")
	if err := os.WriteFile(file, collect(fonts.InterBold, han, han, hangul), 0o600); err != nil {
		t.Fatal(err)
	}
	// The Latin font and the second Han one are not needed.
	found := findCJKFonts(file, nil)
	if len(found) != 2 || !coversData(found[0], "給水ポンプ水泵") || !coversData(found[1], "급수") {
		t.Fatalf("%d fonts, want one for Han and kana and one for Hangul", len(found))
	}
	if l := mustParse(found[1]).face(700); l.gt == nil || len(l.vary) != 0 {
		t.Error("a font without a weight axis was varied")
	}
}

func TestSingleFont(t *testing.T) {
	ttc := collect(fonts.InterRegular, fonts.NotoSansHebrew)
	for i, want := range [][]byte{fonts.InterRegular, fonts.NotoSansHebrew} {
		got, err := singleFont(ttc, i)
		if err != nil {
			t.Fatal(err)
		}
		a, err := ot.NewLoader(bytes.NewReader(got))
		if err != nil {
			t.Fatal(err)
		}
		b, err := ot.NewLoader(bytes.NewReader(want))
		if err != nil {
			t.Fatal(err)
		}
		if len(a.Tables()) != len(b.Tables()) {
			t.Fatalf("font %d has %d tables, want %d", i, len(a.Tables()), len(b.Tables()))
		}
		for _, tag := range b.Tables() {
			x, errA := a.RawTable(tag)
			y, errB := b.RawTable(tag)
			if errA != nil || errB != nil || !bytes.Equal(x, y) {
				t.Errorf("font %d: table %s differs (%v, %v)", i, tag, errA, errB)
			}
		}
	}
	if got, err := singleFont(fonts.InterRegular, 3); err != nil || &got[0] != &fonts.InterRegular[0] {
		t.Errorf("a single font was not returned as it is: %v", err)
	}
	be := binary.BigEndian
	edit := func(at int, v uint32) []byte {
		out := bytes.Clone(ttc)
		be.PutUint32(out[at:], v)
		return out
	}
	const first = 12 + 4*2 // the first font
	for name, c := range map[string]struct {
		data []byte
		n    int
	}{
		"a negative number":      {ttc, -1},
		"a font past the last":   {ttc, 2},
		"a far font":             {edit(12, 1<<31), 0},
		"too many fonts":         {edit(8, 1<<31)[:first], 5},
		"a cut directory":        {ttc[:first+40], 0},
		"a far table":            {edit(first+12+8, 1<<31), 0},
		"a huge table":           {edit(first+12+12, 1<<31), 0},
		"tables over each other": {overlap(ttc, first), 0},
	} {
		if _, err := singleFont(c.data, c.n); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// overlap makes every table of the font at the offset span the whole file,
// which would multiply its size.
func overlap(ttc []byte, at int) []byte {
	out := bytes.Clone(ttc)
	be := binary.BigEndian
	for i := range int(be.Uint16(out[at+4:])) {
		be.PutUint32(out[at+12+16*i+8:], 0)
		be.PutUint32(out[at+12+16*i+12:], uint32(len(out)))
	}
	return out
}

// The first paragraph with CJK text looks for the system font. Its earlier
// lines use that font too.
func TestFirstCJKParagraph(t *testing.T) {
	font := mustParse(cover(t, "◎日本"))
	find := systemCJK
	defer func() { systemCJK = find }()
	systemCJK = func() []*parsed { return []*parsed{font} }
	for name, c := range map[string]struct {
		text string
		o    Options
	}{
		"text":     {"◎\n日本", Options{Size: 20}},
		"ellipsis": {"◎\na\nb", Options{Size: 20, MaxLines: 2, Ellipsis: "日"}},
	} {
		sh := new(Shaper)
		p := sh.Paragraph(c.text, c.o)
		if sh.Paragraph(c.text, c.o) != p {
			t.Errorf("%s: the paragraph was not kept", name)
		}
		if p.Lines[0].runs[0].glyphs[0].GID == 0 {
			t.Errorf("%s: the first line has a missing-glyph box", name)
		}
	}
}

func TestDesktopFontsWithoutFontconfig(t *testing.T) {
	dir := t.TempDir()
	files, emoji := desktopFonts("windows", dir, "")
	fontDir := filepath.Join(dir, "Fonts")
	if err := os.Mkdir(fontDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fontDir, "msyh.ttc"), collect(fonts.InterBold, cover(t, "給水ポンプ水泵")), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fontDir, "malgun.ttf"), cover(t, "급수"), 0600); err != nil {
		t.Fatal(err)
	}
	got := findCJKFonts("", nil, files...)
	if len(got) != 2 || !coversData(got[0], "給水ポンプ水泵") || !coversData(got[1], "급수") {
		t.Fatal("native fonts did not cover both scripts")
	}
	if !slices.Contains(emoji, filepath.Join(fontDir, "seguiemj.ttf")) {
		t.Fatal("missing Windows emoji candidate")
	}
	files, emoji = desktopFonts("darwin", "", dir)
	if !slices.Contains(files, filepath.Join("/System/Library/Fonts", "PingFang.ttc")) ||
		!slices.Contains(emoji, filepath.Join(dir, "Library", "Fonts", "NotoEmoji-Regular.ttf")) {
		t.Fatal("missing macOS font candidates")
	}
}
