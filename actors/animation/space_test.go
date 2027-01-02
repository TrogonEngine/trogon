package anim_test

import (
	"math"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/actors/animation"
)

func compass() anim.BlendSpace {
	return anim.BlendSpace{Name: "compass", X: "x", Y: "y", Points: []anim.BlendPoint{
		{Clip: "idle"}, {Clip: "walk", Y: 1}, {Clip: "run", Y: 3}, {Clip: "strafe", X: -1}, {Clip: "wave", X: 1},
	}}
}

func weigh(t testing.TB, s *anim.Space, x, y float32) map[uint16]float64 {
	t.Helper()
	out, total := map[uint16]float64{}, uint64(0)
	for _, w := range s.Weights(x, y) {
		total += uint64(w.Weight)
		if w.Weight > 0 {
			out[w.Clip] += float64(w.Weight) / float64(anim.One)
		}
	}
	if total != anim.One {
		t.Fatalf("weights at %v, %v add up to %d", x, y, total)
	}
	return out
}

func TestBlendSpaceLine(t *testing.T) {
	r := human(t)
	// Points may come in any order.
	s := must(anim.BlendSpace{Name: "line", X: "x", Points: []anim.BlendPoint{{Clip: "run", X: 3}, {Clip: "idle", X: 0}, {Clip: "walk", X: 1}}}.Compile(r))
	for _, c := range []struct{ x, idle, walk, run float64 }{{-5, 1, 0, 0}, {0, 1, 0, 0}, {.25, .75, .25, 0}, {1, 0, 1, 0}, {2.5, 0, .25, .75}, {3, 0, 0, 1}, {99, 0, 0, 1}, {math.NaN(), 1, 0, 0}, {math.Inf(1), 0, 0, 1}} {
		w := weigh(t, s, float32(c.x), 0)
		if w[0] != c.idle || w[1] != c.walk || w[2] != c.run {
			t.Fatalf("%v gives %v", c, w)
		}
	}
}

func TestBlendSpacePlane(t *testing.T) {
	r := human(t)
	r.Clips[4].Loop = true
	space := compass()
	s := must(space.Compile(r))
	at := map[uint16]anim.BlendPoint{}
	for _, p := range space.Points {
		w := weigh(t, s, p.X, p.Y)
		if len(w) != 1 {
			t.Fatalf("%v gives %v", p, w)
		}
		for clip, share := range w {
			if share != 1 || r.Clips[clip].Name != p.Clip {
				t.Fatalf("%v gives %v", p, w)
			}
			at[clip] = p
		}
	}
	// Inside the hull the weights rebuild the position.
	rng := rand.New(rand.NewPCG(7, 8))
	inside := 0
	for range 5000 {
		x, y := rng.Float64()*2-1, rng.Float64()*3
		if y > 3-3*math.Abs(x) {
			continue
		}
		inside++
		var gx, gy float64
		for clip, w := range weigh(t, s, float32(x), float32(y)) {
			gx, gy = gx+w*float64(at[clip].X), gy+w*float64(at[clip].Y)
		}
		if math.Abs(gx-x) > 1e-4 || math.Abs(gy-y) > 1e-4 {
			t.Fatalf("%v, %v rebuilt as %v, %v", x, y, gx, gy)
		}
	}
	if inside < 1000 {
		t.Fatal("hull barely sampled")
	}
	// Outside it the weights slide along the edge without jumps.
	prev := weigh(t, s, 5, 0)
	for i := 1; i <= 4000; i++ {
		a := float64(i) / 4000 * 2 * math.Pi
		w := weigh(t, s, float32(5*math.Cos(a)), float32(5*math.Sin(a)))
		for clip := range uint16(6) {
			if math.Abs(w[clip]-prev[clip]) > .02 {
				t.Fatalf("clip %d jumps from %v to %v at angle %v", clip, prev[clip], w[clip], a)
			}
		}
		prev = w
	}
	if w := weigh(t, s, 0, -9); w[0] != 1 {
		t.Fatal(w)
	}
}

func TestBlendSpaceRejectsLayouts(t *testing.T) {
	r := human(t)
	point := func(clip string, x, y float32) anim.BlendPoint { return anim.BlendPoint{Clip: clip, X: x, Y: y} }
	nan := float32(math.NaN())
	for _, c := range []struct {
		want   string
		y      string
		points []anim.BlendPoint
	}{
		{"has 1 points", "", []anim.BlendPoint{point("walk", 0, 0)}},
		{"has 2 points", "y", []anim.BlendPoint{point("walk", 0, 0), point("run", 1, 1)}},
		{"share position 1", "", []anim.BlendPoint{point("walk", 1, 0), point("run", 1, 0)}},
		{"no Y parameter", "", []anim.BlendPoint{point("walk", 0, 0), point("run", 1, 1)}},
		{`unknown clip "hop"`, "", []anim.BlendPoint{point("walk", 0, 0), point("hop", 1, 0)}},
		{"not finite", "", []anim.BlendPoint{point("walk", 0, 0), point("run", nan, 0)}},
		{"both loop", "", []anim.BlendPoint{point("walk", 0, 0), point("jump", 1, 0)}},
		{"one line", "y", []anim.BlendPoint{point("walk", 0, 0), point("run", 1, 1), point("idle", 2, 2)}},
		{"one line", "y", []anim.BlendPoint{point("walk", 0, 0), point("run", .1, .3), point("idle", .2, .6)}},
		{"one line", "y", []anim.BlendPoint{point("walk", 0, 5), point("run", 1, 5), point("idle", 2, 5)}},
		{`"run" and "idle" are on the same spot`, "y", []anim.BlendPoint{point("walk", 0, 0), point("run", 1, 1), point("idle", 1, 1), point("strafe", 1, 0)}},
	} {
		_, err := anim.BlendSpace{Name: "bad", X: "x", Y: c.y, Points: c.points}.Compile(r)
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), `"bad"`) {
			t.Errorf("%v gives %v, want %s", c.points, err, c.want)
		}
	}
	r.Clips[2].Events[0].ID = 7
	_, err := anim.BlendSpace{Name: "bad", X: "x", Points: []anim.BlendPoint{point("walk", 0, 0), point("run", 1, 0)}}.Compile(r)
	if err == nil || !strings.Contains(err.Error(), "other markers") {
		t.Error(err)
	}
	r.Clips[2].Name = "walk"
	_, err = anim.BlendSpace{Name: "bad", X: "x", Points: []anim.BlendPoint{point("walk", 0, 0), point("idle", 1, 0)}}.Compile(r)
	if err == nil || !strings.Contains(err.Error(), "several clips") {
		t.Error(err)
	}
}

// A grid has four points on every circle and three on every line, and its
// steps of .1 do not divide evenly.
func TestBlendSpaceGrid(t *testing.T) {
	r := human(t)
	space := anim.BlendSpace{Name: "grid", X: "x", Y: "y"}
	for i := range 25 {
		space.Points = append(space.Points, anim.BlendPoint{Clip: []string{"idle", "walk", "run", "strafe", "wave"}[(i+i/5*2)%5], X: float32(i%5) * .1, Y: float32(i/5) * .1})
	}
	s := must(space.Compile(r))
	for _, p := range space.Points {
		w := weigh(t, s, p.X, p.Y)
		for clip := range r.Clips {
			if r.Clips[clip].Name == p.Clip && w[uint16(clip)] < .999 {
				t.Fatalf("%v gives %v", p, w)
			}
		}
	}
}

func FuzzBlendSpace(f *testing.F) {
	f.Add(uint64(1), uint8(5), float32(.3), float32(-.2))
	f.Add(uint64(2), uint8(40), float32(1e30), float32(math.NaN()))
	r := human(f)
	f.Fuzz(func(t *testing.T, seed uint64, n uint8, x, y float32) {
		rng := rand.New(rand.NewPCG(seed, 1))
		space := anim.BlendSpace{Name: "fuzz", X: "x", Y: "y"}
		for range 3 + n%30 {
			space.Points = append(space.Points, anim.BlendPoint{Clip: "idle", X: rng.Float32()*4 - 2, Y: float32(rng.IntN(5))})
		}
		s, err := space.Compile(r)
		if err != nil {
			return
		}
		weigh(t, s, x, y)
		for range 20 {
			weigh(t, s, rng.Float32()*5-2.5, rng.Float32()*6-1)
		}
	})
}
