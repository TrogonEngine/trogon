package act_test

import (
	"reflect"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/simulation/ai/act"
	"github.com/trogonengine/trogon/simulation/ai/behave"
	nav "github.com/trogonengine/trogon/simulation/navigation"
)

func TestRecheckDoorsPassedLeg(t *testing.T) {
	g := room(t)
	before := g.Grid
	var err error
	g.Grid, err = before.WithDoor(1, []nav.Cell{{X: 10, Z: 20}}, false)
	if err != nil {
		t.Fatal(err)
	}
	// The door at x = -5 lies between the last corner and the body's feet.
	b := act.Body{
		At: mgl32.Vec3{-4, 0, 0}, Velocity: mgl32.Vec3{2, 0, 0}, Speed: 2,
		Route: []mgl32.Vec3{{-7, 0, 0}, {-1, 0, 0}}, Next: 1,
	}
	var want act.Body
	want.CopyFrom(&b)
	if got, hit := g.RecheckDoors(before, &b); hit || got != (nav.DoorBlock{}) {
		t.Fatalf("reported a door behind the body: %+v", got)
	}
	if !reflect.DeepEqual(b, want) {
		t.Fatalf("recheck changed the body from %+v to %+v", want, b)
	}
}

// A second row leaves space to walk around the closed door.
func closeDoorAhead(t *testing.T, rows int) *run {
	t.Helper()
	before, err := nav.Bake(7, rows, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	g := &act.Grid{Grid: before, Size: 1}
	r := start(t, g, mgl32.Vec3{}, behave.Do("go_to", behave.With{"to": mgl32.Vec3{6, 0, 0}}))
	if s := r.step(); s != behave.Running || r.a.body.At[0] <= 0 {
		t.Fatalf("initial walk: %v at %v", s, r.a.body.At)
	}
	g.Grid, err = before.WithDoor(r.now, []nav.Cell{{X: 3}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, hit := g.RecheckDoors(before, &r.a.body); !hit {
		t.Fatal("missed the closed door ahead")
	}
	return r
}

func TestRecheckDoorsWaitsForSearch(t *testing.T) {
	r := closeDoorAhead(t, 2)
	b, guide := &r.a.body, r.a.guide
	at := b.At
	guide.Searches = 1
	guide.Begin()
	other := &agent{guide: guide}
	state := r.tree.NewState(1, uuid.UUID{1})
	if s := r.tree.Step(r.now, &state, other); s != behave.Running || len(other.body.Route) == 0 {
		t.Fatalf("first walker failed to take the search: %v", s)
	}
	s := r.tree.Step(r.now, &r.state, r.a)
	b.Advance(1. / rate)
	r.now++
	if s != behave.Running || b.At != at || b.Velocity != (mgl32.Vec3{}) || len(b.Route) != 0 {
		t.Fatalf("while out of searches: %v, %+v", s, b)
	}
	if s := r.step(); s != behave.Running || b.At == at || len(b.Route) == 0 {
		t.Fatalf("with a search available: %v, %+v", s, b)
	}
	r.until(behave.Success)
}

func TestRecheckDoorsNoDetour(t *testing.T) {
	r := closeDoorAhead(t, 1)
	b := &r.a.body
	at := b.At
	if s := r.step(); s != behave.Failure || b.At != at || b.Velocity != (mgl32.Vec3{}) || len(b.Route) != 0 {
		t.Fatalf("with the only way closed: %v, %+v", s, b)
	}
}

func TestDoorAcrossCornerShortcut(t *testing.T) {
	before, err := nav.Bake(5, 4, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	g := &act.Grid{Grid: before, Size: 1}
	goal := mgl32.Vec3{4, 0, 2.05}
	r := start(t, g, mgl32.Vec3{1, 0, .91}, behave.Do("go_to", behave.With{"to": goal}))
	r.step()
	b := &r.a.body
	b.At, b.Route, b.Next = mgl32.Vec3{1, 0, .91}, []mgl32.Vec3{{1, 0, 1}, goal}, 0
	g.Grid, err = before.WithDoor(r.now, []nav.Cell{{X: 3, Z: 1}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, hit := g.RecheckDoors(before, b); hit {
		t.Fatal("both planned legs are still clear")
	}
	if s := r.step(); s != behave.Running || b.At[0] != 1 || b.At[2] <= .91 {
		t.Fatalf("skipped the corner into a closed shortcut: %+v", b)
	}
	r.until(behave.Success)
}

func TestWalkNearLinkEntrance(t *testing.T) {
	g := room(t)
	link := nav.Link{Kind: "door", From: nav.Cell{X: 19, Z: 20}, To: nav.Cell{X: 21, Z: 20}, Cost: 2}
	var err error
	g.Grid, err = g.Grid.WithLinks([]nav.Link{link})
	if err != nil {
		t.Fatal(err)
	}
	// Five centimetres past the entrance, keep crossing the wall on the link.
	at := mgl32.Vec3{-.45, 0, 0}
	r := start(t, g, at, behave.Do("go_to", behave.With{"to": g.World(link.To.Center())}))
	if s := r.step(); s != behave.Running || r.a.body.At[0] <= at[0] {
		t.Fatalf("did not advance across the link: %v at %v", s, r.a.body.At)
	}
	r.until(behave.Success)
}
