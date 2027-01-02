package entity_test

import (
	"slices"
	"testing"

	"github.com/trogonengine/trogon/actors/animation/entity"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func cueClip() entity.Clip {
	return entity.Clip{FPS: 4, Frames: 3, Tracks: []entity.Track{{Component: "worldtest.body", Field: "mass", Keys: []entity.Key{{Value: []byte("1")}}}}, Cues: []entity.Cue{
		{Frame: 1, Name: "bell", OnReturn: true, Args: []byte(`{"gain":2}`)},
		{Frame: 0, Name: "open", OnReturn: true},
		{Frame: 1, Name: "flash"},
		{Frame: 2, Name: "turn", OnReturn: true},
	}}
}

func namesOf(events []entity.Event) []string {
	var names []string
	for _, e := range events {
		name := e.Name
		if e.Reverse {
			name = "-" + name
		}
		names = append(names, name)
	}
	return names
}

func TestTraceCues(t *testing.T) {
	c := cueClip()
	a, err := c.Bind(worldtest.NewTypes())
	if err != nil {
		t.Fatal(err)
	}
	for mode, want := range map[entity.Playback][]string{
		{}:                           {"open", "bell", "flash", "turn"},
		{PingPong: true}:             {"open", "bell", "flash", "turn", "-bell", "-open"},
		{PingPong: true, Loop: true}: {"open", "bell", "flash", "turn", "-bell"},
	} {
		if got := namesOf(a.Trace(mode)); !slices.Equal(got, want) {
			t.Fatal(mode, got)
		}
	}
	d := c.Clone()
	d.Cues[0].Args[0] = 'X'
	if d.Validate() == nil || c.Validate() != nil {
		t.Fatal("invalid or shared arguments")
	}
	d = c.Clone()
	d.Cues[0].Frame = 3
	if d.Validate() == nil {
		t.Fatal("cue past end")
	}
}

func TestGameplayCues(t *testing.T) {
	types := worldtest.NewTypes()
	if err := types.Add(world.Define[gameplay.Animation](gameplay.Animation{})); err != nil {
		t.Fatal(err)
	}
	st := store.NewStore(types)
	id := worldtest.ID(8)
	h, err := st.Spawn(id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.Add(h, worldtest.BodyComponentID); err != nil {
		t.Fatal(err)
	}
	value, err := st.Add(h, gameplay.AnimationComponentID)
	if err != nil {
		t.Fatal(err)
	}
	link := value.(*gameplay.Animation)
	*link = gameplay.Animation{Clip: core.MustText("cue"), Loop: true, PingPong: true}
	lib, err := entity.Prepare(st, func(string) (entity.Clip, error) { return cueClip(), nil })
	if err != nil {
		t.Fatal(err)
	}
	p := lib.NewPlayer()
	step := func(rate int, want ...string) {
		t.Helper()
		if err := p.Step(st, rate); err != nil {
			t.Fatal(err)
		}
		if got := namesOf(p.Events()); !slices.Equal(got, want) {
			t.Fatal(got, want)
		}
		for _, e := range p.Events() {
			if e.Entity != id || (e.Name == "bell" && e.Args != `{"gain":2}`) {
				t.Fatal(e)
			}
		}
	}
	step(1, "open")
	step(1, "bell", "flash", "turn", "-bell", "open")
	p = p.Fork()
	if len(p.Events()) != 0 {
		t.Fatal("copied transient events")
	}
	step(1, "bell", "flash", "turn", "-bell", "open")
	link.Elapsed = 1
	step(8)
	step(8, "bell", "flash")
	link.Elapsed = 0
	link.Loop = false
	step(1, "open")
	step(1, "bell", "flash", "turn", "-bell", "-open")
	step(1)
}
