package icon

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func TestMirrored(t *testing.T) {
	m := ArrowBack.Mirrored()
	if m.Ops[0].Params[0] != 4 || m.Ops[1].Params[0] != 20 || m.Ops[3].Params[0] != 14 {
		t.Errorf("mirrored ops %v", m.Ops)
	}
	if ArrowBack.Ops[0].Params[0] != 20 {
		t.Error("mirroring changed the icon itself")
	}
	if m.Mirrored().Ops[3] != ArrowBack.Ops[3] {
		t.Error("mirroring twice is not the icon")
	}
	// Path data goes with the operations.
	path := FromSVG("p", 16, "M2 4L10 8C11 9 12 10 14 12Q15 13 16 14Z").Mirrored()
	if path.SVGData != "M 14 4 L 6 8 C 5 9 4 10 2 12 Q 1 13 0 14 Z" {
		t.Errorf("mirrored path %q", path.SVGData)
	}
	if xml := FromSVGXML("x", []byte("<svg/>")); string(xml.Mirrored().SVGXML) != "<svg/>" {
		t.Error("an SVG document changed")
	}
}

func TestPointsAlongText(t *testing.T) {
	for name, want := range map[string]bool{
		"arrow_back": true, "chevron_right": true, "exp_chevron_right": true, "undo": true,
		"play": false, "check": false, "settings": false, "search": false,
	} {
		if PointsAlongText(name) != want {
			t.Errorf("%s: %v", name, !want)
		}
	}
}

// An icon that mirrors points the other way in a right-to-left layout.
func TestIconMirrorsInRightToLeftLayout(t *testing.T) {
	bounds := geometry.Rect{Max: geometry.Pt(24, 24)}
	firstX := func(ctx widget.Context, mirror bool) float32 {
		w := NewIcon(ArrowBack, MirrorInRTL(mirror))
		w.SetBounds(bounds)
		c := &mockCanvas{}
		w.Draw(ctx, c)
		return c.lines[0].from.X
	}
	rtl := widget.NewContext()
	widget.SetLayoutDirection(rtl, widget.RightToLeft)
	ltr := widget.NewContext()
	if x := firstX(ltr, true); x != 20 {
		t.Errorf("left to right starts at %g", x)
	}
	if x := firstX(rtl, true); x != 4 {
		t.Errorf("right to left starts at %g", x)
	}
	if x := firstX(rtl, false); x != 20 {
		t.Errorf("an icon that keeps its way starts at %g", x)
	}
}
