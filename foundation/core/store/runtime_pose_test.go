package store

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

// The scalar hot path must round in exactly the same order as the world
// contract, including for negative scale, underflow, and signed zero.
func TestComposeMatchesContract(t *testing.T) {
	r := rand.New(rand.NewPCG(11, 92))
	value := func() float32 {
		switch r.IntN(10) {
		case 0:
			return 0
		case 1:
			return math.Float32frombits(1 << 31)
		case 2:
			return math.SmallestNonzeroFloat32
		default:
			return (r.Float32() - .5) * 32
		}
	}
	pose := func() world.Transform {
		var x world.Transform
		for i := range 3 {
			x.Position[i], x.Scale[i], x.Rotation.V[i] = value(), value(), value()
		}
		x.Rotation.W = value()
		return x
	}
	for i := range 8192 {
		p, l := world.GlobalTransform(pose()), pose()
		var got world.GlobalTransform
		var offset mgl32.Vec3
		compose(&p, &l, &offset, &got)
		want := world.Compose(p, l)
		if !sameBits(&got, &want) {
			t.Fatalf("pose %d: compose(%v, %v) = %v, want %v", i, p, l, got, want)
		}
	}
}

// Without a GlobalTransform the last computed pose is still observable
// through Previous, including after a rebuild and through parent changes.
func TestPreviousWithoutGlobal(t *testing.T) {
	s := NewStore(worldtest.NewTypes())
	spawn := func(i int, x float32) world.Entity {
		t.Helper()
		e, err := s.Spawn(worldtest.ID(i))
		if err != nil {
			t.Fatal(err)
		}
		v, err := s.Add(e, world.TransformComponentID)
		if err != nil {
			t.Fatal(err)
		}
		v.(*world.Transform).Position[0] = x
		return e
	}
	child, parent := spawn(1, 2), spawn(2, 10)
	check := func(want float32) {
		t.Helper()
		s.Propagate()
		if got, ok := s.Previous(child); !ok || got.Position[0] != want {
			t.Fatalf("previous pose %v (%v), want x=%v", got, ok, want)
		}
	}
	check(2)
	if err := s.Remove(child, world.GlobalTransformComponentID); err != nil {
		t.Fatal(err)
	}
	move := func(x float32) { s.Get(child, world.TransformComponentID).(*world.Transform).Position[0] = x }
	move(3)
	check(2)
	move(4)
	s.hier.dirty = true
	check(3)
	check(4)
	// Add a Parent now and fill it after a propagation. This is the first
	// child in a world that has so far only contained roots.
	if _, err := s.Add(child, world.ParentComponentID); err != nil {
		t.Fatal(err)
	}
	check(4)
	s.Get(child, world.ParentComponentID).(*world.Parent).Entity = s.ID(parent)
	s.HierarchyChanged()
	check(14)
	move(5)
	s.hier.dirty = true
	check(14)
	check(15)
	move(6)
	if err := s.Teleport(child); err != nil {
		t.Fatal(err)
	}
	check(16)
	if err := s.Remove(child, world.ParentComponentID); err != nil {
		t.Fatal(err)
	}
	check(6)
	s.hier.dirty = true
	check(6)
	gp, err := s.Add(child, world.GlobalTransformComponentID)
	if err != nil {
		t.Fatal(err)
	}
	gp.(*world.GlobalTransform).Position[0] = 31
	check(31)
	check(6)
}
