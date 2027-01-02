package render

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// describeLine names the family and the text of each run a line is shown in,
// from left to right, as describeRuns does.
func describeLine(f textFaces, s string) []string {
	registry := GlobalFontRegistry()
	runs, _ := f.lineRuns(s)
	out := make([]string, 0, len(runs))
	for _, run := range runs {
		name := ""
		for _, family := range f.fallback {
			if registry.HasFamily(family) && run.face.Source() == registry.Resolve(family, f.weight, f.slant) {
				name = strings.TrimPrefix(family, "Test")
				break
			}
		}
		out = append(out, fmt.Sprintf("%s:%s", name, run.text))
	}
	return out
}

// Runs of a direction are shown in the order of UAX #9. Right-to-left ones are
// reversed for the built-in shaper, with their brackets mirrored.
func TestLineRunsVisualOrder(t *testing.T) {
	registerFallbacks(t)
	for _, tt := range []struct {
		name, s string
		dir     widget.ReadingDirection
		want    []string
		rtl     bool
	}{
		{"left to right only", "Save 12", widget.ReadingAuto, []string{":Save 12"}, false},
		{"right to left in left to right", "abc שלום def", widget.ReadingAuto, []string{":abc ", "Hebrew:םולש", ": def"}, false},
		{"left to right in right to left", "שלום abc", widget.ReadingAuto, []string{":abc", ": ", "Hebrew:םולש"}, true},
		{"numbers stay left to right", "שלום 12", widget.ReadingAuto, []string{":12", ": ", "Hebrew:םולש"}, true},
		{"brackets mirror", "(שלום)", widget.RightToLeft, []string{":(", "Hebrew:םולש", ":)"}, true},
		{"paragraph direction set", "abc!", widget.RightToLeft, []string{":!", ":abc"}, true},
		{"mark stays on its base", "לָש", widget.ReadingAuto, []string{"Hebrew:שלָ"}, true},
		{"two words", "שלום עולם", widget.ReadingAuto, []string{"Hebrew:םלוע םולש"}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := resolveTextFaces(widget.TextStyle{FontSize: 14, Direction: tt.dir}, testFonts)
			if got := describeLine(f, tt.s); !slices.Equal(got, tt.want) {
				t.Errorf("lineRuns(%q) = %q, want %q", tt.s, got, tt.want)
			}
			if _, rtl := f.lineRuns(tt.s); rtl != tt.rtl {
				t.Errorf("lineRuns(%q) rtl = %v, want %v", tt.s, rtl, tt.rtl)
			}
		})
	}
}

// The letters of a Hebrew word are painted from right to left: the test font
// paints שלום with Inter Bold's W, H, i and O, so the word looks like OiHW.
func TestRightToLeftWordIsPaintedReversed(t *testing.T) {
	registerFallbacks(t)
	box := geometry.NewRect(10, 10, 280, 40)
	eachCanvas(t, func(t *testing.T, recorded bool) {
		draw := func(s string, bold bool, fonts widget.TextFonts) []uint8 {
			return paint(recorded, func(c textCanvas) {
				c.SetTextFonts(fonts)
				c.DrawText(s, box, 24, widget.ColorBlack, bold, widget.TextAlignLeft)
			}).Pix
		}
		if !slices.Equal(draw("שלום", false, testFonts), draw("OiHW", true, widget.TextFonts{})) {
			t.Error("שלום is not painted as OiHW")
		}
	})
}

// Start and end are the right and the left edge for right-to-left text.
func TestStartAlignmentFollowsDirection(t *testing.T) {
	registerFallbacks(t)
	eachCanvas(t, func(t *testing.T, recorded bool) {
		for _, tt := range []struct {
			s     string
			align widget.TextAlign
			dir   widget.ReadingDirection
			right bool
		}{
			{"Save", widget.TextAlignStart, widget.ReadingAuto, false},
			{"Save", widget.TextAlignEnd, widget.ReadingAuto, true},
			{"שלום", widget.TextAlignStart, widget.ReadingAuto, true},
			{"שלום", widget.TextAlignEnd, widget.ReadingAuto, false},
			{"Save", widget.TextAlignStart, widget.RightToLeft, true},
			{"שלום", widget.TextAlignStart, widget.LeftToRight, false},
		} {
			img := paint(recorded, func(c textCanvas) {
				c.SetTextFonts(testFonts)
				c.DrawStyledText(tt.s, geometry.NewRect(0, 0, 300, 60),
					widget.TextStyle{FontSize: 24, Color: widget.ColorBlack, Align: tt.align, Direction: tt.dir})
			})
			left, right := inkColumns(img)
			if atRight := left > 150; atRight != tt.right || right <= left {
				t.Errorf("%q %v %v: ink from %d to %d", tt.s, tt.align, tt.dir, left, right)
			}
		}
	})
}

// Each rune has a box where it is shown, the boxes tile the line without
// overlapping, and those of right-to-left runes go from right to left.
func TestRuneBoxes(t *testing.T) {
	registerFallbacks(t)
	f := resolveTextFaces(widget.TextStyle{FontSize: 24}, testFonts)
	s := "ab שלום 12 cd"
	boxes, width, rtl := f.runeBoxes(s)
	if rtl {
		t.Error("the paragraph is right to left")
	}
	runes := []rune(s)
	if len(boxes) != len(runes) {
		t.Fatalf("%d boxes for %d runes", len(boxes), len(runes))
	}
	// Shown from left to right: "ab ", "12 " then "םולש" then " cd".
	order := []int{0, 1, 2, 8, 9, 7, 6, 5, 4, 3, 10, 11, 12}
	var x float32
	for _, i := range order {
		b := boxes[i]
		if b.Left < x-0.01 || b.Left > x+0.01 || b.Right < b.Left {
			t.Errorf("rune %d %q: box %v, want it to start at %v", i, runes[i], b, x)
		}
		x = b.Right
	}
	if x < width-0.01 || x > width+0.01 {
		t.Errorf("boxes end at %v, width %v", x, width)
	}
	for i, b := range boxes {
		want := i >= 3 && i <= 6 || i == 7
		if b.RTL != want {
			t.Errorf("rune %d %q: RTL %v", i, runes[i], b.RTL)
		}
	}
	offsets := f.caretOffsets(s)
	if end := offsets[len(offsets)-1]; end < width-0.01 || end > width+0.01 || !slices.IsSorted(offsets) {
		t.Errorf("caret offsets %v, width %v", offsets, width)
	}
}

// Text that needs no reordering is laid out as it was, without allocating
// for the algorithm.
func TestLeftToRightTextSkipsBidi(t *testing.T) {
	f := resolveTextFaces(widget.TextStyle{FontSize: 14}, widget.TextFonts{})
	runs, rtl := f.lineRuns("Hello, world (1 < 2)")
	if rtl || len(runs) != 1 || runs[0].text != "Hello, world (1 < 2)" {
		t.Errorf("lineRuns = %+v, %v", runs, rtl)
	}
}
