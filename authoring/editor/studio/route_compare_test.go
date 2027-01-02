package studio

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func TestRouteComparison(t *testing.T) {
	root := t.TempDir()
	for _, ext := range []string{".scene", ".scene.meta"} {
		data, err := os.ReadFile("../examples/minimal/scenes/push-crate" + ext)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "platform"+ext), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	saved := func() []byte {
		b, err := os.ReadFile(filepath.Join(root, "platform.scene"))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	original := saved()
	a := openPlatform(t, root)
	e := a.s
	d := e.scene.Document
	var crate node
	for _, n := range e.nodes {
		if n.name == "Crate" {
			crate = n
		}
	}
	if crate.name == "" {
		t.Fatal("crate missing")
	}
	// Independent complete previews on either side of the edit.
	type frame struct {
		res     map2d.Result
		x, y, v float32
		asleep  bool
	}
	play := func() []frame {
		route, err := map2d.ReadRoute(d)
		if err != nil {
			t.Fatal(err)
		}
		r := map2d.NewRun(route)
		p, err := e.scene.StartPreview(r.Step)
		if err != nil {
			t.Fatal(err)
		}
		var frames []frame
		st := p.Store()
		entity, ok := st.Lookup(crate.id)
		if !ok {
			t.Fatal("crate missing on play copy")
		}
		for !r.Done() {
			if err := p.Step(); err != nil {
				t.Fatal(err)
			}
			tr := st.Get(entity, world.TransformComponentID).(*world.Transform)
			b, ok := r.Body(crate.id)
			if !ok {
				t.Fatal("missing crate state")
			}
			frames = append(frames, frame{r.Result(), tr.Position[0], tr.Position[1], b.Velocity[0], b.Sleeping})
		}
		if err := p.Stop(); err != nil {
			t.Fatal(err)
		}
		return frames
	}
	base := play()
	a.nudge("route/base", 0, 1)
	if d.Dirty() {
		t.Fatal("pin edited document")
	}
	a.nudge("route/ticks", -1, 1)
	edited := play()
	rev := d.Revision()
	a.nudge("route/compare", 0, 1)
	c := &e.compare
	if c.run == nil {
		t.Fatal(e.status)
	}
	for i := 0; i < 200 && c.run != nil && !c.run.Done(); i++ {
		e.pollRouteComparison()
	}
	r := c.run
	if r == nil || !r.Done() || len(r.Frames) != max(len(base), len(edited)) {
		t.Fatal(e.status)
	}
	var first, body, position uint64
	for i, f := range r.Frames {
		if f.Tick != uint64(i+1) || f.Base.Result != base[min(i, len(base)-1)].res || f.Edited.Result != edited[min(i, len(edited)-1)].res {
			t.Fatal("preview mismatch", f.Tick)
		}
		if i >= min(len(base), len(edited)) {
			continue
		}
		if first == 0 && base[i].res != edited[i].res {
			first = f.Tick
		}
		if body == 0 && (base[i].asleep != edited[i].asleep || base[i].y != edited[i].y) {
			body = f.Tick
		}
		if position == 0 && base[i].x != edited[i].x {
			position = f.Tick
		}
	}
	t.Logf("Play first difference %d, first crate state difference %d, first horizontal movement difference %d, base %d ticks, edited %d", first, body, position, len(base), len(edited))
	if first != 60 || r.First != first || r.FirstState != first || body <= first || position <= body || r.FirstBody != body || c.at != 59 {
		t.Fatal(r.First, r.FirstState, r.FirstBody, c.at)
	}
	a.nudge("compare/body", 0, 1)
	f := r.Frames[c.at]
	if f.Tick != body || f.Base.Body.ID != crate.id || f.Edited.Body.ID != crate.id || !f.Base.Body.Sleeping || f.Edited.Body.Sleeping || f.Base.Body.Position[1] != base[c.at].y || f.Edited.Body.Position[1] != edited[c.at].y || f.Edited.Contacts == 0 {
		t.Fatal(f)
	}
	a.nudge("compare/tick", 1, 1)
	f = r.Frames[c.at]
	if f.Base.Body.Velocity[0] != base[c.at].v || f.Edited.Body.Velocity[0] != edited[c.at].v || f.Base.Body.Velocity == f.Edited.Body.Velocity {
		t.Fatal(f)
	}
	a.nudge("compare/tick", -1, 2)
	if r.Frames[c.at].Tick != body-1 {
		t.Fatal(c.at)
	}
	a.key(platform.KeyRight, false, 1)
	if r.Frames[c.at].Tick != body {
		t.Fatal(c.at)
	}
	a.nudge("compare/first", 0, 1)
	f = r.Frames[c.at]
	if f.Tick != first || f.Base.Input != 0 || f.Edited.Input != map2d.Right || f.Base.Player.ID != e.current().id {
		t.Fatal(f)
	}
	a.key(platform.KeyS, true, 1)
	a.key(platform.KeyZ, true, 1)
	a.nudge("compare/back", 0, 1)
	if c.run != nil || d.Revision() != rev || !d.Dirty() || !bytes.Equal(saved(), original) {
		t.Fatal("comparison changed scene or history")
	}
	a.key(platform.KeyZ, true, 1)
	if d.Dirty() || !bytes.Equal(saved(), original) {
		t.Fatal("one undo should restore the original route")
	}
	a.nudge("route/compare", 0, 1)
	a.key(platform.KeyEscape, false, 1)
	if c.run != nil || d.Dirty() {
		t.Fatal("cancel left active comparison")
	}
}
