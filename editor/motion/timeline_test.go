package motion

import (
	"image/color"
	"testing"
)

func TestKeyTiming(t *testing.T) {
	for ease, want := range map[Ease]float64{Linear: 4, Smooth: 2.5, Hold: 0, EaseIn: 1, EaseOut: 7} {
		l := Layer{Keys: []Key{{Frame: 2, Ease: ease}, {Frame: 10, X: 16}}}
		if k := l.At(4); k.X != want || k.Frame != 4 || k.Ease != ease {
			t.Errorf("%s at 4 = %+v", ease, k)
		}
		if l.At(0).X != 0 || l.At(10).X != 16 || l.At(12).X != 16 {
			t.Fatal("endpoints")
		}
		if l.Adjacent(4, true) != 10 || l.Adjacent(10, true) != 2 || l.Adjacent(2, false) != 10 {
			t.Fatal("key navigation")
		}
		if l.Move(2, 10, 12) == nil || l.Move(2, 12, 12) == nil || l.Move(2, 11, 12) != nil || l.Keys[1].Ease != ease {
			t.Fatal("retime", l)
		}
		if l.Delete(11) != nil || l.Delete(10) == nil {
			t.Fatal("key deletion")
		}
	}
}

func TestPreviewComposition(t *testing.T) {
	l := Layer{Kind: "box", Width: 12, Height: 12, Color: color.NRGBA{G: 255, A: 255}, Keys: []Key{{X: 60, Y: 20, Opacity: 1, Scale: 1}}}
	d := Document{Width: 80, Height: 40, Frames: 3, FPS: 24, Layers: []Layer{l}}
	snapshot := d.Clone()
	d.Layers[0].Keys[0].X = 0
	c, err := snapshot.Compile(nil)
	if err != nil {
		t.Fatal(err)
	}
	im := c.Preview(0, 40, 40)
	if im.Rect.Dx() != 40 || im.Rect.Dy() != 20 || im.RGBAAt(30, 10).G != 255 || im.RGBAAt(20, 10).A != 0 {
		t.Fatal(im.Rect)
	}
	snapshot.Layers[0].Hidden = true
	c, err = snapshot.Compile(nil)
	if err != nil || c.Frame(0).RGBAAt(60, 20).A != 0 {
		t.Fatal("hidden layer", err)
	}
	snapshot.Layers[0].Keys[0].Ease = "unknown"
	if _, err = snapshot.Compile(nil); err == nil {
		t.Fatal("bad curve")
	}
}
