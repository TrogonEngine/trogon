package studio

import (
	"reflect"
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

func storeHash(st world.Store) uint64 {
	h := core.NewStateHasher(1)
	world.HashStore(st, &h)
	return h.Sum64()
}

// A tick that only moves objects takes a shorter way. It must lead to the same
// running copy, nodes and view as the way that looks at everything.
func TestQuietTicksShowTheSame(t *testing.T) {
	s := partStudio(t)
	addObject(t, s, "Floor")
	addObject(t, s, "Player")
	addObject(t, s, "Sphere")
	ball := s.current().id
	s.runByID("object.fall")
	if err := s.scene.Document.Edit("up", moveTo(ball, vec{.3, 4, 1})...); err != nil {
		t.Fatal(err)
	}
	st := s.store()
	lamp, _ := st.Lookup(worldtest.ID(1)) // it hangs from the ball
	up, err := st.Add(lamp, world.ParentComponentID)
	if err != nil {
		t.Fatal(err)
	}
	up.(*world.Parent).Entity = ball
	st.HierarchyChanged()
	s.refresh(ball)
	run := func(short bool) (hashes []uint64) {
		s.execute(keyPlay, false)
		for tick := range 90 {
			switch tick {
			case 5:
				s.walkKey(platform.KeyW, false)
			case 30:
				if err := s.place(ball, vec{-.4, 3, 1}); err != nil {
					t.Fatal(err)
				}
				s.refresh(ball)
			case 40:
				s.walkRelease(platform.KeyW)
			case 50:
				s.togglePlayIcons()
			}
			if s.sim != nil && !short {
				s.sim.seen = playMark{}
			}
			if quiet := s.quiet(s.play.Store()); quiet != (short && tick > 0 && tick != 30) {
				t.Fatal("tick", tick, "quiet", quiet)
			}
			s.advance(1 + tick%2)
			hashes = append(hashes, storeHash(s.play.Store()))
			if !short {
				continue
			}
			nodes, view := slices.Clone(s.nodes), storeHash(s.view.store())
			order, _ := s.sceneOrder()
			s.refresh(s.current().id)
			s.redraw()
			for i := range nodes {
				if !reflect.DeepEqual(nodes[i], s.nodes[i]) {
					t.Fatalf("tick %d: %+v, want %+v", tick, nodes[i], s.nodes[i])
				}
			}
			if view != storeHash(s.view.store()) {
				t.Fatal("tick", tick, "the view is out of date")
			}
			if again, _ := s.sceneOrder(); !slices.Equal(order, again) {
				t.Fatal("tick", tick, "the hierarchy is out of date")
			}
			s.ticked()
		}
		s.togglePlayIcons()
		s.execute(keyPlay, false)
		s.endSim()
		return hashes
	}
	short, long := run(true), run(false)
	for tick := range short {
		if short[tick] != long[tick] {
			t.Fatal("the running copy differs from tick", tick)
		}
	}
}

// An object can keep its place in the scene while its parent moves.
func TestMovedParentOfAStillObject(t *testing.T) {
	s := partStudio(t)
	addObject(t, s, "Cube")
	up := s.current().id
	addObject(t, s, "Cube")
	child := s.current().id
	st := s.store()
	obj, _ := st.Lookup(child)
	c, err := st.Add(obj, world.ParentComponentID)
	if err != nil {
		t.Fatal(err)
	}
	c.(*world.Parent).Entity = up
	st.HierarchyChanged()
	s.refresh(child)
	was := s.current()
	parent := part[*world.Transform](t, s, up)
	by := 2 / parent.Scale[0]
	parent.Position[0] += 2
	part[*world.Transform](t, s, child).Position[0] -= by
	st.Touch()
	if _, ok := s.refreshMoved(nil); !ok {
		t.Fatal("it takes a refresh")
	}
	now := s.current()
	if now.pose != was.pose || now.local[0] != was.local[0]-by {
		t.Fatal(now.pose, now.local, "was", was.pose, was.local)
	}
}

// A joint that broke stays broken.
func TestBrokenJointInPlay(t *testing.T) {
	s := partStudio(t)
	addObject(t, s, "Sphere")
	ball := s.current().id
	s.runByID("object.fall")
	joint := physics.DefaultJoint()
	joint.BreakForce = .01
	st := s.store()
	obj, _ := st.Lookup(ball)
	c, err := st.Add(obj, physics.JointComponentID)
	if err != nil {
		t.Fatal(err)
	}
	*c.(*physics.Joint) = joint
	s.execute(keyPlay, false)
	s.advance(10)
	if !part[*physics.Joint](t, s, ball).Broken {
		t.Fatal("the joint holds", s.status)
	}
}

// With thousands of still objects, a tick must not make something for each.
func TestStillObjectsCostNoWork(t *testing.T) {
	s := fallStudio(t, 1000)
	s.advance(1)
	if n := testing.AllocsPerRun(20, func() { s.advance(1) }); n > 100 {
		t.Fatal(n, "allocations in a tick")
	}
	ball := s.nodes[0].id
	if n, _ := s.find(ball); n.pose.Position[1] >= 1000 {
		t.Fatal("nothing falls")
	}
	if s.play.Tick < 20 || !s.quiet(s.play.Store()) || ball == (uuid.UUID{}) {
		t.Fatal("not quiet", s.status)
	}
}

// The frames of Studio itself leave a tick quiet.
func TestFramesKeepTicksQuiet(t *testing.T) {
	a, s := frameStudio(t)
	addObject(t, s, "Floor")
	addObject(t, s, "Player")
	s.execute(keyPlay, false)
	s.advance(1)
	from := s.play.Tick
	for range 3 {
		s.ticks = 1
		sendFrame(t, a, s)
		if !s.quiet(s.play.Store()) {
			t.Fatal("a frame changes the running copy", s.status)
		}
	}
	if s.play.Tick != from+3 {
		t.Fatal(s.play.Tick, "ticks")
	}
}
