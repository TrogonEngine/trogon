package studio_test

import (
	"image"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/style"
	"github.com/trogonengine/trogon/presentation/ui/style/studio"
)

func TestButtons(t *testing.T) {
	theme := studio.Default()
	for _, primary := range []bool{true, false} {
		normal := theme.Button(primary, 0)
		hover := theme.Button(primary, style.Hovered)
		down := theme.Button(primary, style.Pressed|style.Hovered|style.Focused)
		if normal.Fill == hover.Fill || down.Fill == hover.Fill || down.Shadow.Color.A != 0 || down.Border != theme.Ring {
			t.Fatal("missing interaction feedback")
		}
		for state := range style.State(8) {
			if theme.Button(primary, state|style.Disabled) != theme.Button(primary, style.Disabled) {
				t.Fatal("disabled state not exclusive")
			}
		}
		if normal.Scale(2).Text.Size != 26 || normal.Scale(2).Padding != image.Pt(20, 12) {
			t.Fatal("scale")
		}
	}
	theme.Label.Text.Size = 99
	if studio.Default().Caption().Text.Size == 99 {
		t.Fatal("global theme mutation")
	}
}

func TestNarrowButtonShadow(t *testing.T) {
	s := studio.Default().Button(true, 0)
	for _, width := range []int{11, 12, 13} {
		dst := image.NewRGBA(image.Rect(0, 0, width, 30))
		if err := style.Draw(dst, dst.Bounds(), dst.Bounds(), s, nil); err != nil {
			t.Fatal(err)
		}
		if dst.RGBAAt(width/2, 15).A == 0 {
			t.Errorf("empty button at width %d", width)
		}
	}
}

func BenchmarkButton(b *testing.B) {
	dst := image.NewRGBA(image.Rect(0, 0, 160, 48))
	theme := studio.Default()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		s := theme.Button(true, style.Focused)
		if err := style.Draw(dst, dst.Bounds().Inset(4), dst.Bounds(), s, nil); err != nil {
			b.Fatal(err)
		}
	}
}
