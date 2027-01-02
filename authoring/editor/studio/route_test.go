package studio

import (
	"image"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func platformMap(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"platform.scene", "platform.scene.meta"} {
		data, err := os.ReadFile(filepath.Join("../examples/minimal/scenes", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func openPlatform(t *testing.T, root string) author {
	t.Helper()
	a := core.NewApp(store.NewPlugin(), previewTypes{})
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := a.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	s := &studio{root: root, path: "platform.scene"}
	if err := s.Init(a); err != nil {
		t.Fatal(err)
	}
	p := author{t: t, s: s, size: image.Pt(960, 600)}
	p.key(keyFlat, false, 1)
	p.pick(0, .4)
	if s.current().role != map2d.Player {
		t.Fatal("select player", s.current().name)
	}
	return p
}

func TestRouteInspector(t *testing.T) {
	root := platformMap(t)
	var original, edited map2d.Result
	t.Run("author", func(t *testing.T) {
		a := openPlatform(t, root)
		original = a.play()
		a.nudge("route/hold", 1, 1)
		if a.s.scene.Document.Dirty() {
			t.Fatal("selecting hold edited scene")
		}
		for _, want := range []struct {
			input map2d.Input
			label string
		}{
			{map2d.Drop, "Drop"},
			{map2d.Left | map2d.Drop, "Left + drop"},
			{map2d.Right | map2d.Drop, "Right + drop"},
			{0, "Wait"},
		} {
			a.nudge("route/input", 1, 1)
			r, err := map2d.ReadRoute(a.s.scene.Document)
			if err != nil || len(r) != 2 || r[1].Input != want.input {
				t.Fatal("input", want, r, err)
			}
			if !slices.ContainsFunc(a.s.buttons, func(b button) bool { return b.field == "route/input" && b.value == want.label }) {
				t.Fatal("missing inspector label", want.label)
			}
		}
		a.key(platform.KeyZ, true, 3) // Keep Drop on the second hold.
		edited = a.play()
		if !original.Reached || edited.Reached || edited.Ticks != 330 || edited.X != 0 {
			t.Fatal(original, edited)
		}
		a.nudge("route/insert", 1, 1)
		a.nudge("route/ticks", -1, 1)
		r, err := map2d.ReadRoute(a.s.scene.Document)
		if err != nil || len(r) != 3 || r[2].Ticks != 59 {
			t.Fatal(r, err, a.s.status)
		}
		a.nudge("route/remove", -1, 1)
		if got := a.play(); got != edited {
			t.Fatal("remove", got)
		}
		a.key(platform.KeyS, true, 1)
		if a.s.scene.Document.Dirty() {
			t.Fatal(a.s.status)
		}
	})
	t.Run("reopen", func(t *testing.T) {
		b := openPlatform(t, root)
		r, err := map2d.ReadRoute(b.s.scene.Document)
		if err != nil || len(r) != 2 || r[1].Input != map2d.Drop {
			t.Fatal("saved drop", r, err)
		}
		if got := b.play(); got != edited {
			t.Fatal("saved route", got)
		}
		b.key(platform.KeyZ, true, 4)
		if got := b.play(); got != original {
			t.Fatal("undo across save", got, b.s.status)
		}
		b.key(platform.KeyY, true, 4)
		if got := b.play(); got != edited || b.s.scene.Document.Dirty() {
			t.Fatal("redo across save", got, b.s.status)
		}
		b.key(keyPlay, false, 1)
		b.s.editRoute("input", 1)
		if b.s.scene.Document.Dirty() {
			t.Fatal("edited during Play")
		}
		b.key(keyPlay, false, 1)
		d := b.s.scene.Document
		id := d.OpaqueEntities(map2d.RouteComponent)[0]
		if err := d.SetOpaque("bad input", id, map2d.RouteComponent, []byte(`{"holds":[]}`)); err != nil {
			t.Fatal(err)
		}
		b.key(keyPlay, false, 1)
		if b.s.play != nil || b.s.route != nil || b.s.failed == "" {
			t.Fatal("started invalid route", b.s.status)
		}
	})
}

func TestRecordRoute(t *testing.T) {
	a := openPlatform(t, platformMap(t))
	original := a.play()
	s := a.s
	doc := s.scene.Document
	press := func(code uint16, kind core.InputKind) {
		if !doc.World().App().Input().Push(core.InputEvent{Kind: kind, Device: core.DeviceKeyboard, Code: code}) {
			t.Fatal("input rejected")
		}
	}
	step := func(n int) {
		app := doc.World().App()
		for range n {
			if err := (core.ManualDriver{}).Step(app); err != nil {
				t.Fatal(err)
			}
			s.recording.sample(app.Input().Snapshot())
		}
	}
	a.nudge("route/record", 0, 1)
	if s.recording == nil {
		t.Fatal(s.status)
	}
	step(3)
	press(platform.KeyRight, core.InputPress)
	step(12)
	press(platform.KeySpace, core.InputPress)
	press(platform.KeySpace, core.InputRelease)
	step(5)
	s.advance(20)
	got := s.route.Result()
	if got.X <= 0 || got.Y < 0.1 || got.Ticks != 20 || doc.Dirty() {
		t.Fatal(got, s.status)
	}
	press(platform.KeyDown, core.InputPress)
	step(2)
	press(platform.KeyRight, core.InputRelease)
	press(platform.KeySpace, core.InputPress) // Down overrides Space.
	step(1)
	press(platform.KeySpace, core.InputRelease)
	press(platform.KeyLeft, core.InputPress)
	step(2)
	press(platform.KeyDown, core.InputRelease)
	press(platform.KeyLeft, core.InputRelease)
	s.advance(5)
	got = s.route.Result()
	a.key(keyPlay, false, 1)
	want := map2d.Route{
		{Ticks: 3},
		{Ticks: 12, Input: map2d.Right},
		{Ticks: 1, Input: map2d.Right | map2d.Jump},
		{Ticks: 4, Input: map2d.Right},
		{Ticks: 2, Input: map2d.Right | map2d.Drop},
		{Ticks: 1, Input: map2d.Drop},
		{Ticks: 2, Input: map2d.Left | map2d.Drop},
	}
	r, err := map2d.ReadRoute(doc)
	if err != nil || !slices.Equal(r, want) || got.Ticks != want.Len() {
		t.Fatal(r, got, err)
	}
	got.Done = true
	if replay := a.play(); replay != got {
		t.Fatal("recorded route diverged", got, replay)
	}
	a.key(platform.KeyZ, true, 1)
	if doc.Dirty() || a.play() != original {
		t.Fatal("recording undo", s.status)
	}
	a.nudge("route/record", 0, 1)
	step(5)
	s.advance(5)
	a.key(platform.KeyEscape, false, 1)
	if doc.Dirty() || a.play() != original {
		t.Fatal("discard", s.status)
	}
	// On a one-way floor the recorded drop must actually move the player
	// below the tile, even with Space held at the same time.
	a.pick(1.5, -0.5)
	a.nudge("platform/one_way", 0, 1)
	a.pick(0, 1)
	a.nudge("route/record", 0, 1)
	if s.recording == nil {
		t.Fatal(s.status)
	}
	step(3)
	press(platform.KeyDown, core.InputPress)
	press(platform.KeySpace, core.InputPress)
	step(20)
	s.advance(23)
	got = s.route.Result()
	if got.Y >= -1 {
		t.Fatal("did not drop through the floor", got)
	}
	a.key(keyPlay, false, 1)
	got.Done = true
	if replay := a.play(); replay != got {
		t.Fatal("drop replay diverged", got, replay)
	}
	a.key(platform.KeyZ, true, 2)
	if doc.Dirty() || a.play() != original {
		t.Fatal("undo drop and platform", s.status)
	}

	rec := recording{}
	for i := range map2d.MaxHolds {
		if !rec.capture(map2d.Input(i % 2)) {
			t.Fatal("early cutoff")
		}
	}
	if rec.capture(0) || rec.capture(map2d.Left) || !rec.full || len(rec.holds) != map2d.MaxHolds {
		t.Fatal("recording must stay stopped at limit")
	}
}

func TestRouteInspectorPages(t *testing.T) {
	a := openPlatform(t, platformMap(t))
	seen := map[string]bool{}
	for range len(a.s.rows()) {
		for _, b := range a.s.buttons {
			seen[b.field] = true
		}
		top := a.s.fieldTop
		a.key(platform.KeyPageDown, false, 1)
		if top == a.s.fieldTop {
			break
		}
	}
	for _, r := range a.s.rows() {
		if r.heading == "" && !seen[r.component+"/"+r.name()] && !seen[r.component+"/"+r.name()+"/value"] {
			t.Errorf("skipped %s on smallest window", r.name())
		}
	}
}
