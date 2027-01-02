package nav

import (
	"math/rand/v2"
	"testing"
)

// An agent left at rest without solving for its velocity has the plan that
// solving gives, whoever stands or walks around it.
func TestCalmPlansUnchanged(t *testing.T) {
	calm, pushed := 0, 0
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 3))
		size := 6 + r.IntN(30)
		var walls []Rect
		for range r.IntN(size * size / 12) {
			c := Cell{r.IntN(size), r.IntN(size)}
			walls = append(walls, Rect{c, c})
		}
		g, err := Bake(size, size, 0, walls)
		if err != nil {
			t.Fatal(err)
		}
		place := func() Point {
			p := Point{r.Float64()*float64(size) - .5, r.Float64()*float64(size) - .5}
			if r.IntN(3) == 0 { // ties, contact and bodies on one spot
				p = p.Cell().Center()
			}
			return p
		}
		goal := place() // shared by some
		agents := make([]Agent, 1+r.IntN(size*size/4))
		for i := range agents {
			a := &agents[i]
			a.ID[0], a.ID[1] = byte(i>>8), byte(i)
			a.Position = place()
			a.Radius, a.MaxSpeed, a.Acceleration = .1+.4*r.Float64(), 2*r.Float64(), 1+9*r.Float64()
			if r.IntN(4) == 0 {
				a.Radius = .5 // so that some touch exactly
			}
			to := goal
			if r.IntN(3) == 0 {
				to = place()
			}
			switch k := r.IntN(20); {
			case k < 8:
			case k < 16:
				a.Follow(Trail{Points: []Point{a.Position, to}})
				a.State, a.Nearest = Arrived, a.Position.sub(to).len()*r.Float64()*2
			case k < 17:
				a.Follow(Trail{Points: []Point{a.Position, to}, Hops: []Hop{{Step: 0}}})
				a.State = AtLink
			default:
				a.Follow(Trail{Points: []Point{a.Position, place(), to}})
			}
			if r.IntN(8) == 0 {
				a.Velocity = Point{r.Float64() - .5, r.Float64() - .5}
			}
		}
		c, err := NewCrowd(CrowdConfig{Neighbors: 1 + r.IntN(16)})
		if err != nil {
			t.Fatal(err)
		}
		before := append([]Agent(nil), agents...)
		const dt = 1. / 60
		if err := c.Step(g, dt, agents); err != nil { // files the bodies
			t.Fatal(err)
		}
		lane := &c.lanes[0]
		for i := range c.bodies {
			b := &c.bodies[i]
			if !b.rests || !b.still {
				continue
			}
			got := lane.plan(&g, dt, int32(i), &before[c.order[i]])
			b.still = false // takes the whole way
			want := lane.plan(&g, dt, int32(i), &before[c.order[i]])
			b.still = true
			if got != want {
				t.Fatalf("seed %d: agent %d plans %+v, want %+v", seed, i, got, want)
			}
			if lane.calm(&g, dt, int32(i)) {
				calm++
			}
			if want.v != (Point{}) {
				pushed++
			}
		}
	}
	if calm < 1000 || pushed < 1000 {
		t.Fatalf("%d calm and %d pushed agents are too few to tell", calm, pushed)
	}
}

// Nobody looks for neighbours or solves for a velocity in a crowd that
// stands still.
func TestStandingCrowdWork(t *testing.T) {
	const side = 20
	g, err := Bake(2*side, 2*side, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	agents := make([]Agent, side*side)
	for i := range agents {
		a := &agents[i]
		a.ID[0], a.ID[1] = byte(i>>8), byte(i)
		a.Position = Point{float64(2 * (i % side)), float64(2 * (i / side))}
		a.Radius, a.MaxSpeed, a.Acceleration = .3, 1.5, 8
	}
	c, err := NewCrowd(CrowdConfig{})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Step(g, 1./60, agents); err != nil {
		t.Fatal(err)
	}
	if lane := &c.lanes[0]; cap(lane.near) != 0 || cap(lane.planes) != 0 {
		t.Fatalf("room for %d neighbours and %d planes in a crowd at rest", cap(lane.near), cap(lane.planes))
	}
}
