package studio

import (
	"bytes"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

func TestFixProblems(t *testing.T) {
	s := partStudio(t)
	s.fixObjects("Add body", []uuid.UUID{worldtest.ID(3)}, func(w entityEdit) { w.put(s.newPart("physics.body")) })
	s.fixObjects("Add cameras", []uuid.UUID{worldtest.ID(2), worldtest.ID(3)}, func(w entityEdit) { w.put(s.newPart("gfx.camera")) })
	s.openOutput(problemsTab)
	find := func(text string) *problem {
		list := s.scanProblems()
		i := slices.IndexFunc(list, func(p problem) bool { return strings.Contains(p.text, text) })
		if i < 0 {
			return nil
		}
		return &list[i]
	}
	st := s.store()
	for _, c := range []struct {
		text  string
		fixed func() bool
	}{
		{"no collider", func() bool { o, _ := st.Lookup(worldtest.ID(3)); return st.Has(o, physics.ColliderComponentID) }},
		{"2 cameras", func() bool {
			a, _ := st.Lookup(worldtest.ID(2))
			b, _ := st.Lookup(worldtest.ID(3))
			return st.Has(a, gfx.CameraComponentID) != st.Has(b, gfx.CameraComponentID)
		}},
	} {
		p := find(c.text)
		if p == nil || p.fix == nil || p.how == "" {
			t.Fatal("not found:", c.text)
		}
		before := docBytes(t, s)
		s.out.live = s.scanProblems()
		clickField(t, s, "output/problem/"+p.key+"/fix")
		if !c.fixed() || find(c.text) != nil {
			t.Fatal("not fixed:", c.text, s.status)
		}
		s.execute(platform.KeyZ, true)
		if !bytes.Equal(before, docBytes(t, s)) || find(c.text) == nil {
			t.Fatal("one undo must bring it back:", c.text)
		}
	}
	// Play works on a copy, so nothing can be fixed there.
	before := docBytes(t, s)
	p := find("no collider")
	s.execute(keyPlay, false)
	p.fix()
	if !bytes.Equal(before, docBytes(t, s)) || !strings.Contains(s.status, "stop Play") {
		t.Fatal("fixed during Play", s.status)
	}
}
