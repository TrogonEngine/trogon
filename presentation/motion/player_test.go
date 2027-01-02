package motion

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"slices"
	"testing"
	"testing/fstest"
	"time"
)

func clip(t *testing.T) *Canvas {
	t.Helper()
	d := Document{Width: 48, Height: 24, FPS: 10, Frames: 4, Layers: []Layer{
		{Parameter: "badge", Kind: "box", Width: 8, Height: 8, Color: color.NRGBA{R: 255, A: 128}, Keys: []Key{{Frame: 0, X: 10, Y: 10, Scale: 1, Opacity: 1}, {Frame: 3, X: 30, Y: 10, Scale: 1, Opacity: 1}}},
		{Parameter: "score", Kind: "text", Text: "12", Size: 10, Hidden: true, Color: color.NRGBA{A: 255}, Keys: []Key{{Frame: 0, X: 33, Y: 12, Scale: 1, Opacity: 1}}},
	}}
	for i, name := range map[int]string{3: "end", 0: "start", 1: "blink"} {
		if err := d.SetEvent(i, name); err != nil {
			t.Fatal(err)
		}
	}
	c, err := d.Compile(nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestPlayerClock(t *testing.T) {
	p := clip(t).Player()
	advance := func(dt time.Duration, frame int, want ...Event) {
		t.Helper()
		got, err := p.Advance(dt)
		if err != nil || !slices.Equal(got, want) || p.Frame() != frame {
			t.Fatalf("frame %d, events %+v: %v, want %d %+v", p.Frame(), got, err, frame, want)
		}
	}
	start, blink, end := Event{0, "start"}, Event{1, "blink"}, Event{3, "end"}
	p.Paused = true
	advance(time.Second, 0)
	p.Paused = false
	advance(0, 0, start)
	advance(100*time.Millisecond-1, 0)
	advance(1, 1, blink)
	advance(200*time.Millisecond, 3, end)
	if p.Finished() {
		t.Fatal("last frame had no duration")
	}
	advance(time.Second, 3)
	if !p.Finished() {
		t.Fatal("never ended")
	}
	p.Loop = true
	p.Restart()
	advance(900*time.Millisecond, 1, start, blink, end, start, blink, end, start, blink)
	if err := p.Seek(0); err != nil {
		t.Fatal(err)
	}
	advance(100*time.Millisecond, 1, blink)
	for _, dt := range []time.Duration{-1, math.MaxInt64, 24 * time.Hour} {
		if _, err := p.Advance(dt); err == nil || p.Frame() != 1 {
			t.Fatalf("accepted invalid step %v", dt)
		}
	}
	if p.Seek(4) == nil {
		t.Fatal("seek past end")
	}
}

func TestPlayerHUD(t *testing.T) {
	c := clip(t)
	p, q := c.Player(), c.Player()
	first := q.Image()
	if err := p.SetTransform("badge", 8, 0, 0, 1, .5); err != nil {
		t.Fatal(err)
	}
	if err := p.SetTransform("badge", 8, 0, 0, 1, .5); err != nil {
		t.Fatal(err)
	}
	if err := p.SetColor("badge", color.NRGBA{G: 255, A: 255}); err != nil {
		t.Fatal(err)
	}
	dst := image.NewRGBA(image.Rect(0, 0, 100, 100))
	p.Draw(dst, image.Pt(20, 50))
	if got := dst.RGBAAt(38, 60); got.G != 128 || got.A != 128 {
		t.Fatal(got)
	}
	if dst.RGBAAt(30, 60).A != 0 || q.Image() != first || q.Image().RGBAAt(10, 10).R != 128 {
		t.Fatal("instance shared edits")
	}
	if err := p.Reset("badge"); err != nil || !bytes.Equal(p.Image().Pix, first.Pix) {
		t.Fatal("reset failed", err)
	}
	if err := p.SetVisible("score", true); err != nil {
		t.Fatal(err)
	}
	before := p.Image()
	if err := p.SetText("score", "24"); err != nil || bytes.Equal(before.Pix, p.Image().Pix) {
		t.Fatal("text update", err)
	}
	after := p.Image()
	if p.SetText("score", "") == nil || p.SetText("badge", "x") == nil || p.SetVisible("missing", false) == nil || p.SetTransform("badge", 0, 0, 0, math.NaN(), 1) == nil || p.Image() != after {
		t.Fatal("invalid edit changed playback")
	}
}

func TestCompositionChecks(t *testing.T) {
	d := clip(t).doc.Clone()
	if err := d.SetEvent(1, ""); err != nil || d.EventAt(1) != "" || len(d.Events) != 2 {
		t.Fatal("remove cue")
	}
	if d.SetEvent(5, "test") == nil || d.SetEvent(1, "bad name") == nil {
		t.Fatal("invalid event")
	}
	d.Layers[1].Parameter = d.Layers[0].Parameter
	if _, err := d.Compile(nil); err == nil {
		t.Fatal("ambiguous parameter")
	}
	if _, err := Load(fstest.MapFS{"x.motion": {Data: []byte("null")}}, "x.motion"); err == nil {
		t.Fatal("missing document")
	}
}
