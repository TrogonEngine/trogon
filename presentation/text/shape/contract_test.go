package shape

import (
	"image/color"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/ui"
	"github.com/trogonengine/trogon/presentation/text/fonts"
)

func TestFontShaperIsTheShaper(t *testing.T) {
	sh := new(Shaper)
	fs := sh.FontShaper()
	for _, s := range []string{"Harbour", "שָׁלוֹם"} {
		if fs.NeedsShaping(s) != sh.NeedsShaping(s) {
			t.Errorf("%q: NeedsShaping differs", s)
		}
		// The same line from the same cache.
		if fs.Layout(s, 18, true) != ui.TextLine(sh.layout(s, 18, true)) {
			t.Errorf("%q: Layout is not the shaper's line", s)
		}
		if fs.LayoutFont(s, 18, ui.TextFont{Weight: 700, Italic: true}) != ui.TextLine(sh.LayoutFont(s, 18, Font{Weight: 700, Italic: true})) {
			t.Errorf("%q: LayoutFont is not the shaper's line", s)
		}
	}
}

// The contract's options reach the paragraph unchanged.
func TestFontShaperParagraph(t *testing.T) {
	sh := new(Shaper)
	fs := sh.FontShaper()
	const text = "The keeper climbs the tower.\nאור במגדל the light"
	aligns := map[ui.TextAlign]Align{
		ui.TextAlignStart: AlignStart, ui.TextAlignCenter: AlignCenter, ui.TextAlignEnd: AlignEnd,
		ui.TextAlignLeft: AlignLeft, ui.TextAlignRight: AlignRight,
	}
	dirs := map[ui.TextDirection]Direction{ui.TextDirAuto: DirAuto, ui.TextDirLTR: DirLTR, ui.TextDirRTL: DirRTL}
	for ca, a := range aligns {
		for cd, d := range dirs {
			co := ui.TextOptions{
				Font: ui.TextFont{Weight: 700}, Size: 16, MaxWidth: 120, MaxLines: 3, Ellipsis: Ellipsis,
				LineHeight: 1.5, Spacing: 2, Align: ca, Direction: cd,
			}
			want := sh.Paragraph(text, Options{
				Font: Font{Weight: 700}, Size: 16, MaxWidth: 120, MaxLines: 3, Ellipsis: Ellipsis,
				LineHeight: 1.5, Spacing: 2, Align: a, Direction: d,
			})
			got := fs.Paragraph(text, co)
			if w, h := got.Size(); w != want.Width || h != want.Height {
				t.Errorf("align %d dir %d: size %g × %g, want %g × %g", ca, cd, w, h, want.Width, want.Height)
			}
			if got.Truncated() != want.Truncated || !got.Truncated() {
				t.Errorf("align %d dir %d: truncated %v, want %v", ca, cd, got.Truncated(), want.Truncated)
			}
			if got.Lines() != len(want.Lines) {
				t.Fatalf("align %d dir %d: %d lines, want %d", ca, cd, got.Lines(), len(want.Lines))
			}
			for i, l := range want.Lines {
				if g := got.Line(i); g != (ui.TextParagraphLine{Line: l.Line, X: l.X, Baseline: l.Baseline, Start: l.Start, End: l.End}) {
					t.Errorf("align %d dir %d line %d: %+v, want %+v", ca, cd, i, g, l)
				}
			}
		}
	}
}

func TestFontShaperParagraphRendersAndAllocatesNothing(t *testing.T) {
	fs := new(Shaper).FontShaper()
	o := ui.TextOptions{Size: 16, MaxWidth: 100}
	p := fs.Paragraph("Ink on the page", o)
	w, h := p.Size()
	img := p.Render(100, int(h)+1, 0, 0, color.Black)
	if img.Bounds().Dx() != 100 || w > 100 {
		t.Fatalf("image %v for a paragraph %g wide", img.Bounds(), w)
	}
	ink := false
	for i := 3; i < len(img.Pix); i += 4 {
		ink = ink || img.Pix[i] != 0
	}
	if !ink {
		t.Error("nothing was drawn")
	}
	if n := testing.AllocsPerRun(100, func() { _ = fs.Paragraph("Ink on the page", o) }); n != 0 {
		t.Errorf("a paragraph laid out before allocates %v times", n)
	}
}

// A game registers its fonts through the contract and switches families.
func TestFontShaperFamilySwitch(t *testing.T) {
	f := new(Fonts)
	var reg ui.TextFonts = f
	if err := reg.Register("Game", fonts.InterBold); err != nil {
		t.Fatal(err)
	}
	fs := (&Shaper{Fonts: f}).FontShaper()
	o := ui.TextOptions{Size: 20}
	plain := fs.Paragraph("Harbour", o)
	o.Font.Family = "Game"
	game := fs.Paragraph("Harbour", o)
	if pw, _ := plain.Size(); pw == 0 {
		t.Fatal("empty paragraph")
	}
	if pw, _ := plain.Size(); func() bool { gw, _ := game.Size(); return gw == pw }() {
		t.Error("the family did not change the paragraph")
	}
	if err := reg.SetDefault("Game"); err != nil {
		t.Fatal(err)
	}
	if !fs.NeedsShaping("Harbour") {
		t.Error("with a default family every text needs shaping")
	}
	o.Font.Family = ""
	if gw, _ := game.Size(); func() bool { dw, _ := fs.Paragraph("Harbour", o).Size(); return dw != gw }() {
		t.Error("the default family was not used")
	}
	if reg.SetDefault("Missing") == nil {
		t.Error("an unknown default family was accepted")
	}
}

// BenchmarkFontShaperParagraphCached is [BenchmarkParagraphCached] through
// the contract.
func BenchmarkFontShaperParagraphCached(b *testing.B) {
	fs := new(Shaper).FontShaper()
	o := ui.TextOptions{Size: 16, MaxWidth: 320, LineHeight: 1.4}
	fs.Paragraph(dialogueText, o)
	b.ReportAllocs()
	for b.Loop() {
		fs.Paragraph(dialogueText, o)
	}
}
