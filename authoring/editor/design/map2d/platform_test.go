package map2d

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestOneWayPlatform(t *testing.T) {
	setup := func() world.Store {
		st := build(t, player, floor, piece{at: mgl32.Vec2{0, 1.1}, half: mgl32.Vec2{2, .1}})
		m := mustRead(t, st)
		// Fit the entire character below the platform before jumping.
		e, _ := st.Lookup(m.Player)
		body := st.Get(e, physics.CharacterBodyComponentID).(*physics.CharacterBody)
		body.Radius, body.Height = .2, .3
		for _, b := range m.Solids {
			if b.MinY > 0 {
				tile, _ := st.Lookup(b.ID)
				p, err := st.Add(tile, PlatformComponentID)
				if err != nil {
					t.Fatal(err)
				}
				p.(*Platform).OneWay = true
			}
		}
		return st
	}
	st := setup()
	route := Route{{1, 0}, {1, Jump}, {48, 0}, {1, Drop}, {39, 0}}
	r := NewRun(route)
	for tick := uint64(1); !r.Done(); tick++ {
		if err := r.Step(st, tick); err != nil {
			t.Fatal(err)
		}
		y := r.Result().Y
		switch tick {
		case 25:
			if y < 1.5 {
				t.Fatal("jump blocked from below", y)
			}
		case 50:
			if abs(y-1.205) > 1e-4 || !r.player[0].OnFloor {
				t.Fatal("did not land on platform", y)
			}
		case 51:
			if y >= 1.205 || r.player[0].OnFloor {
				t.Fatal("did not drop", y)
			}
		}
	}
	want := r.Result()
	if abs(want.Y-.005) > 1e-4 || want.Fell {
		t.Fatal("did not land on lower floor", want)
	}
	if got := run(t, setup(), route); got != want {
		t.Fatal("replay diverged", got, want)
	}
	live := NewRun(nil)
	st = setup()
	for tick := uint64(1); tick <= route.Len(); tick++ {
		if err := live.StepInput(st, tick, route.At(tick)); err != nil {
			t.Fatal(err)
		}
	}
	if live.Result().Hash != want.Hash {
		t.Fatal("live input and replay diverged")
	}
}

func TestOneWayGoal(t *testing.T) {
	st := build(t, player, floor, piece{at: mgl32.Vec2{0, 1}, half: mgl32.Vec2{1, 1}, trigger: true})
	goal, _ := st.Lookup(mustRead(t, st).Goals[0].ID)
	p, err := st.Add(goal, PlatformComponentID)
	if err != nil {
		t.Fatal(err)
	}
	p.(*Platform).OneWay = true
	if !run(t, st, Route{{1, Drop}}).Reached {
		t.Fatal("platform flag disabled goal")
	}
}

func TestOneWayDocument(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	a := core.NewApp(store.NewPlugin(), Plugin{})
	check(a.Start())
	defer a.Shutdown()
	root := t.TempDir()
	check(os.WriteFile(filepath.Join(root, "map.scene"), []byte(`{"schema_version":1,"entities":[]}`), 0600))
	d, err := document.Open(a, root, "map.scene", false)
	check(err)
	id, err := d.Spawn("tile", []world.SceneComponent{{Name: "world.transform"}, {Name: "physics.collider"}, {Name: "game.tag", Raw: []byte(`{"tag":"bridge"}`)}})
	check(err)
	assert := func(present, on bool) {
		t.Helper()
		st, _ := world.StoreOf(d.World())
		e, ok := st.Lookup(id)
		if !ok || st.Has(e, PlatformComponentID) != present || OneWay(st, e) != on {
			t.Fatal("wrong platform state", present, on)
		}
		if raw, err := d.Opaque(id, "game.tag"); err != nil || !bytes.Contains(raw, []byte("bridge")) {
			t.Fatal("lost tag", err)
		}
	}
	check(SetOneWay(d, id, false))
	assert(false, false)
	check(SetOneWay(d, id, true))
	assert(true, true)
	check(d.Undo())
	assert(false, false)
	check(d.Redo())
	check(SetOneWay(d, id, false))
	assert(true, false)
	check(d.Undo())
	assert(true, true)
	route := Route{{2, Drop}, {3, Left | Drop}, {4, Right | Drop}}
	check(SetRoute(d, route))
	check(d.Save())
	check(d.Close())
	d, err = document.Open(a, root, "map.scene", false)
	check(err)
	defer d.Close()
	assert(true, true)
	got, err := ReadRoute(d)
	check(err)
	if !slices.Equal(got, route) {
		t.Fatal(got)
	}
	if SetRoute(d, Route{{1, Jump | Drop}}) == nil {
		t.Fatal("saved simultaneous jump and drop")
	}
	st := build(t, player, floor)
	if NewRun(nil).StepInput(st, 1, Jump|Drop) == nil || NewRun(Route{{1, Jump | Drop}}).Step(st, 1) == nil {
		t.Fatal("accepted simultaneous jump and drop")
	}
}
