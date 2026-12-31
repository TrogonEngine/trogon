package entity

import (
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/core/gameplay"
	"github.com/trogonengine/trogon/core/store"
	"testing"
)

func TestNamedTargets(t *testing.T) {
	c := cueClip()
	c.Targets = []Target{{Name: "door", Tracks: []Track{{Component: "worldtest.body", Field: "mass", Keys: []Key{{Value: []byte("6")}}}}, Cues: []Cue{{Frame: 0, Name: "door"}}}}
	clone := c.Clone()
	clone.Targets[0].Tracks[0].Keys[0].Value[0] = '9'
	clone.Targets = append(clone.Targets, clone.Targets[0])
	if clone.Validate() == nil {
		t.Fatal("duplicate name")
	}
	types := worldtest.NewTypes()
	if err := types.Add(world.Define[gameplay.Animation](gameplay.Animation{})); err != nil {
		t.Fatal(err)
	}
	st := store.NewStore(types)
	for i, target := range []string{"", "door"} {
		h, err := st.Spawn(worldtest.ID(i + 1))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.Add(h, worldtest.BodyComponentID); err != nil {
			t.Fatal(err)
		}
		link, err := st.Add(h, gameplay.AnimationComponentID)
		if err != nil {
			t.Fatal(err)
		}
		*link.(*gameplay.Animation) = gameplay.Animation{Clip: core.MustText("gate"), Target: core.MustText(target)}
	}
	reads := 0
	load := func(string) (Clip, error) { reads++; return c, nil }
	lib, err := Prepare(st, load)
	if err != nil || reads != 1 {
		t.Fatal(reads, err)
	}
	p := lib.NewPlayer()
	if err = p.Step(st, 60); err != nil {
		t.Fatal(err)
	}
	if len(p.Events()) != 2 {
		t.Fatal(p.Events())
	}
	for i, want := range []float64{1, 6} {
		id := worldtest.ID(i + 1)
		h, _ := st.Lookup(id)
		got := st.Get(h, worldtest.BodyComponentID).(*worldtest.Body).Mass
		if float64(got) != want {
			t.Fatal(i, got)
		}
		for _, ev := range p.Events() {
			if ev.Entity == id && ev.Name != []string{"open", "door"}[i] {
				t.Fatal(i, ev)
			}
		}
	}
	c.Targets = nil
	if _, err = Prepare(st, load); err == nil {
		t.Fatal("broken binding")
	}
}
