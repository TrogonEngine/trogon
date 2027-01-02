package studio

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/presentation/motion"
)

func TestMotionDesk(t *testing.T) {
	e, _ := libraryStudio(t, nil)
	e.motionCanvas()
	e.paint(testSize)
	s := e.sheet
	if s == nil || s.scrub.Empty() || s.canvas.Empty() {
		t.Fatal("missing motion controls")
	}
	choose := func(label string) {
		t.Helper()
		for _, r := range s.rows("") {
			if strings.HasPrefix(r.label, label) {
				e.runRow(r)
				return
			}
		}
		t.Fatalf("no command %s", label)
	}
	enter := func(label, v string) {
		t.Helper()
		choose(label)
		if err := e.sheet.enter(v); err != nil || e.sheet != s {
			t.Fatalf("%s: %v", label, err)
		}
	}
	frame := func(n string) {
		t.Helper()
		s.rows("")
		if !strings.Contains(s.title, "   "+n+" / ") {
			t.Fatal(s.title)
		}
	}
	s.stroke(s.scrub.Max.Sub(image.Pt(1, 1)), true)
	frame("59")
	e.sheetKey(platform.KeyRight, false)
	frame("0")
	e.access.shift = true
	e.sheetKey(platform.KeyRight, false)
	e.access.shift = false
	frame("14")
	enter("Layer parameter", "headline")
	enter("Event at this frame", "reveal")
	enter("Publish for game", "intro")
	clip, err := motion.Load(os.DirFS(e.root), "motion/intro.motion")
	if err != nil {
		t.Fatal(err)
	}
	player := clip.Player()
	if err := player.SetText("headline", "New title"); err != nil {
		t.Fatal(err)
	}
	if events, err := player.Advance(time.Second / 2); err != nil || len(events) != 1 || events[0].Name != "reveal" || events[0].Frame != 14 {
		t.Fatal(events, err)
	}
	enter("Open game composition", "intro")
	choose("Next event")
	frame("14")
	e.paint(testSize)
	saveLayer(t, e, "studio-motion.png")
	marker := func(frame int) image.Point {
		return image.Pt(s.scrub.Min.X+frame*(s.scrub.Dx()-1)/59, s.scrub.Min.Y+15)
	}
	s.stroke(marker(14), true)
	s.stroke(marker(59), false)
	if s.problem == "" {
		t.Fatal("drag overwrote an existing key")
	}
	frame("14")
	s.stroke(marker(23), false)
	s.stroke(marker(26), false)
	frame("26")
	e.sheetKey(platform.KeyZ, true)
	frame("14")
	e.sheetKey(platform.KeyY, true)
	frame("26")
	e.sheetKey(platform.KeyZ, true)
	frame("14")
	choose("Move key to frame")
	if err := e.sheet.enter("59"); err == nil {
		t.Fatal("overwrote another key")
	}
	if err := e.sheet.enter("20"); err != nil {
		t.Fatal(err)
	}
	frame("20")
	choose("Change easing")
	enter("Canvas settings", "720 405 24 72")
	enter("Layer colour", "#F09043")
	choose("Duplicate layer")
	choose("Lock layer")
	s.stroke(s.canvas.Min, true)
	if s.problem == "" {
		t.Fatal("moved a locked layer")
	}
	choose("Hide layer")
	s.dismiss()
	if e.sheet.name != "motion-leave" {
		t.Fatal("lost unsaved changes")
	}
	e.sheet.dismiss()
	if e.sheet != s {
		t.Fatal("close on the confirmation discarded edits")
	}
	e.sheetKey(platform.KeyS, true)
	var d motion.Document
	if err := readArt(filepath.Join(e.root, ".author"), "motion.json", &d); err != nil {
		t.Fatal(err)
	}
	if e.sheet != nil || d.Width != 720 || d.Height != 405 || d.FPS != 24 || d.Frames != 72 || len(d.Layers) != 2 || !d.Layers[1].Locked || !d.Layers[1].Hidden || d.Layers[0].Hidden {
		t.Fatalf("save: %+v", d)
	}
	if k := d.Layers[0].Keys[1]; k.Frame != 20 || k.Ease != motion.Smooth || d.Layers[0].Color.R != 240 {
		t.Fatal(k)
	}
	e.motionCanvas()
	e.paint(testSize)
	s = e.sheet
	s.stroke(s.canvas.Min, true)
	s.stroke(s.canvas.Min.Add(image.Pt(10, 10)), false)
	e.sheetKey(platform.KeyZ, true)
	e.sheetKey(platform.KeyY, true)
	s.dismiss()
	if e.sheet.name != "motion-leave" {
		t.Fatal("redo should be dirty")
	}
	e.leaveSheet()
	e.sheetKey(platform.KeyZ, true)
	s.dismiss()
	if e.sheet != nil {
		t.Fatal("a single drag must undo in one step")
	}
}

func TestMotionPlaybackAndHistory(t *testing.T) {
	e, _ := libraryStudio(t, nil)
	m := &motionDesk{e: e, s: &sheet{}, picture: image.Rect(0, 0, 100, 100)}
	m.doc = motion.Document{Width: 100, Height: 100, Frames: 12, FPS: 10, Layers: []motion.Layer{{Kind: "box", Width: 8, Height: 8, Keys: []motion.Key{{Scale: 1, Opacity: 1}}}}}
	start := time.Unix(1, 0)
	m.frame = 10
	m.toggle(start)
	if m.advance(start.Add(90*time.Millisecond)) || !m.advance(start.Add(350*time.Millisecond)) || m.frame != 1 {
		t.Fatal("playback drift", m.frame)
	}
	m.seek(0)
	if m.advance(start.Add(time.Second)) {
		t.Fatal("seek did not pause")
	}
	for i := 1; i <= 42; i++ {
		m.stroke(image.Pt(i, 2), true)
	}
	for range 42 {
		m.restore(false)
	}
	if !m.changed || m.active().At(0).X != 2 {
		t.Fatal("truncating the history lost the dirty flag")
	}
	if err := m.settings("0 10 10 10"); err == nil || m.doc.Width != 100 {
		t.Fatal("failed change left invalid canvas")
	}
	m.restore(true)
	if m.active().At(0).X != 3 {
		t.Fatal("failed change erased redo history")
	}
}
