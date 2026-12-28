package flat

import (
	"fmt"
	"math/rand/v2"
	"testing"
)

// tileMap is 10,000 tiles: a 1,000 m level of hills and ceilings, ten
// tiles deep, with the top row rising and falling by 0.25 m steps.
func tileMap(b *testing.B) *Space {
	s := &Space{}
	n := 0
	for x := range 1000 {
		h := float32([8]int{0, 0, 1, 2, 2, 2, 1, 0}[x%8]) * .25
		for y := range 8 {
			n++
			if err := s.Add(rect(n, float32(x), h-float32(y+1), float32(x+1), h-float32(y))); err != nil {
				b.Fatal(err)
			}
		}
		for y := range 2 {
			n++
			if err := s.Add(rect(n, float32(x), float32(y+6), float32(x+1), float32(y+7))); err != nil {
				b.Fatal(err)
			}
		}
	}
	if s.Len() != 10000 {
		b.Fatalf("%d tiles", s.Len())
	}
	return s
}

// BenchmarkCharacter is one step of a character that runs and jumps over a
// map of 10,000 tiles.
func BenchmarkCharacter(b *testing.B) {
	for name, at := range map[string]func(v2) Character{"box": hero, "capsule": tall} {
		b.Run(name, func(b *testing.B) {
			s := tileMap(b)
			cs := []Character{at(v2{500, .6})}
			c, dir := &cs[0], float32(5)
			b.ReportAllocs()
			for i := 0; b.Loop(); i++ {
				if c.Position[0] < 10 || c.Position[0] > 990 {
					dir = -dir
				}
				c.Velocity[0] = dir
				if c.OnFloor && i%100 == 0 {
					c.Velocity[1] = 7
				}
				fall(c)
				if err := s.Step(dt, cs); err != nil {
					b.Fatal(err)
				}
			}
			if c.Position[1] < -.01 || c.Position[1] > 6 {
				b.Fatalf("left the map: %v", c.Position)
			}
		})
	}
}

func BenchmarkRayCast(b *testing.B) {
	s := tileMap(b)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		s.RayCast(v2{float32(i%900) + 50, 5}, v2{1, -.2}, 50, 1)
	}
}

// BenchmarkMoveTile takes one tile out of the map and puts it back.
func BenchmarkMoveTile(b *testing.B) {
	s := tileMap(b)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		c, _ := s.Collider(id(i%10000 + 1))
		s.Remove(c.ID)
		if err := s.Add(c); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkBodies is one step of 1,000 bodies: 100 stacks of ten crates on
// a floor of tiles, kept awake, and the same asleep.
func BenchmarkBodies(b *testing.B) {
	for _, awake := range []bool{true, false} {
		b.Run(map[bool]string{true: "awake", false: "asleep"}[awake], func(b *testing.B) {
			s := space(b, tiles(1, -10, 0, 220)...)
			if err := s.SetGravity(v2{0, -9.81}); err != nil {
				b.Fatal(err)
			}
			for i := range 1000 {
				if err := s.AddBody(crate(1000+i, v2{float32(i/10) * 2, .5 + float32(i%10)}, func(b *Body) { b.CanSleep = !awake })); err != nil {
					b.Fatal(err)
				}
			}
			for range 120 {
				step(b, s)
			}
			b.ReportAllocs()
			for b.Loop() {
				if err := s.Step(dt, nil); err != nil {
					b.Fatal(err)
				}
			}
			if p := get(b, s, 1999).Position; !nearV(p, v2{198, 9.5}, .2) {
				b.Fatalf("the last stack fell: %v", p)
			}
		})
	}
}

// BenchmarkPile is one step of 1,000 bodies of all shapes that lie in a
// heap between two walls, all awake.
func BenchmarkPile(b *testing.B) {
	r := rand.New(rand.NewPCG(1, 2))
	s := yard(b, append(tiles(1, -16, 0, 32), rect(90, -17, 0, -16, 80), rect(91, 16, 0, 17, 80)))
	for i := range 1000 {
		c := crate(1000+i, v2{float32(i%25)*1.2 - 14.4, 1 + float32(i/25)*1.2}, shaped(randomShape(r, 1)), func(b *Body) { b.CanSleep = false })
		if err := s.AddBody(c); err != nil {
			b.Fatal(err)
		}
	}
	for range 400 {
		step(b, s)
	}
	b.ReportAllocs()
	for b.Loop() {
		if err := s.Step(dt, nil); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(len(s.Contacts())), "contacts")
}

// BenchmarkSetGravity wakes crates that sleep on their own. The time per
// body should not grow with their number.
func BenchmarkSetGravity(b *testing.B) {
	for _, n := range []int{1000, 8000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			var bs []Body
			for i := range n {
				bs = append(bs, crate(i, v2{float32(i%400) * 1.5, .5 + 3*float32(i/400)}))
			}
			var cs []Collider
			for i := range n/400 + 1 {
				cs = append(cs, rect(100000+i, -500, 3*float32(i)-1, 1000, 3*float32(i)))
			}
			s := yard(b, cs, bs...)
			run(b, s, 90)
			if s.dyn.asleep != n {
				b.Fatalf("%d of %d sleep", s.dyn.asleep, n)
			}
			up := s.Gravity().Mul(-1)
			for b.Loop() {
				b.StopTimer()
				awake := s.Clone()
				b.StartTimer()
				if err := awake.SetGravity(up); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*n), "ns/body")
		})
	}
}
