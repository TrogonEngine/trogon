package crowd

import (
	"math"

	"github.com/trogonengine/trogon/cmd/internal/crowd/person"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/exact"
	nav "github.com/trogonengine/trogon/simulation/navigation"
)

// Walker is the body of somebody who walks: what its pose follows from, on
// top of where nav has it. A foot on the ground is at one place in the world
// and stays there until it is lifted, so it cannot slide.
type Walker struct {
	Speed float64 // m/s, smoothed
	Yaw   float64 // which way it faces
	Part  float64 // of the stride; the left foot lands at 0
	Walk  float64 // 0 standing, 1 walking, for the upper body
	Feet  [2]Foot // left and right
}

// Foot is a place of a foot, in cells.
type Foot struct {
	At, From nav.Point // From is where it was lifted
	Yaw, Was float64
}

const (
	turnRate = 3.2 // rad/s
	crawl    = .12 // m/s, under which it is about to stand
	near     = .05 // m, how close to its place a foot may rest
)

// part is how far a foot is in the stride.
func (w *Walker) part(foot int) float64 {
	p := w.Part
	if foot == 1 {
		p += .5
	}
	if p >= 1 {
		p--
	}
	return p
}

// rest is where a foot stands at ease under a body.
func (w *Walker) rest(foot int, at nav.Point, size float64) nav.Point {
	side := person.HipSide * size
	if foot == 1 {
		side = -side
	}
	sin, cos := exact.Sincos(w.Yaw)
	return nav.Point{X: at.X + float64(side*cos), Z: at.Z - float64(side*sin)}
}

// stand puts both feet at rest under a body.
func (w *Walker) stand(at nav.Point, size float64) {
	for i := range w.Feet {
		p := w.rest(i, at, size)
		w.Feet[i] = Foot{At: p, From: p, Yaw: w.Yaw, Was: w.Yaw}
	}
}

// atRest reports whether both feet are on the ground and under the body.
func (w *Walker) atRest(at nav.Point, size float64) bool {
	for i := range w.Feet {
		d := away(w.rest(i, at, size), w.Feet[i].At)
		if w.part(i) >= person.Duty || d > near || math.Abs(turned(w.Yaw, w.Feet[i].Yaw)) > .12 {
			return false
		}
	}
	return true
}

// step moves the walker on by dt seconds, to where its body is now with a
// velocity. Face, if not NaN, is where it turns instead of where it goes.
func (w *Walker) step(dt float64, at, vel nav.Point, face, size float64) {
	speed := exact.Hypot(vel.X, vel.Z)
	w.Speed += min(max(speed-w.Speed, -4*dt), 4*dt)
	if face != face && speed > .25 {
		face = exact.Atan2(vel.X, vel.Z)
	}
	if face == face {
		d := turned(face, w.Yaw)
		w.Yaw = math.Remainder(w.Yaw+float64(min(max(float64(d*7), -turnRate), turnRate)*dt), 2*math.Pi)
	}

	// Strides a second follow from the speed, so the legs go as far as the
	// body. Whoever slows down takes a step or two more, to stand well.
	rate := 0.0
	switch {
	case w.Speed > crawl:
		rate = max(w.Speed/person.Stride(w.Speed), .7)
	case !w.atRest(at, size):
		rate = .9
	}
	want := min(w.Speed/.8, 1)
	if rate > 0 {
		want = max(want, .3)
	}
	w.Walk += min(max(want-w.Walk, -3*dt), 3*dt)
	if rate == 0 {
		return
	}
	w.Part += float64(rate * dt)
	if w.Part >= 1 {
		w.Part--
	}
	for i := range w.Feet {
		f, p := &w.Feet[i], w.part(i)
		before := p - float64(rate*dt)
		if before < 0 { // it landed, on the spot it was going to
			before, f.Was, f.From = 0, f.Yaw, f.At
		}
		if p < person.Duty {
			continue
		}
		if before < person.Duty {
			f.From, f.Was = f.At, f.Yaw
		}
		// Where it will land: where the body is then, and ahead of that.
		left := (1 - p) / rate
		ahead := left + person.Ahead*person.Duty/rate
		to := w.rest(i, at, size)
		to.X += float64(vel.X * ahead)
		to.Z += float64(vel.Z * ahead)
		t := (p - person.Duty) / (1 - person.Duty)
		t = float64(t*t) * (3 - float64(2*t))
		f.At = nav.Point{X: f.From.X + float64((to.X-f.From.X)*t), Z: f.From.Z + float64((to.Z-f.From.Z)*t)}
		out := .09 // toes turn out a little
		if i == 1 {
			out = -out
		}
		f.Yaw = f.Was + float64(turned(w.Yaw+float64(out*min(w.Speed, 1)), f.Was)*t)
	}
}

func (w *Walker) hash(h *core.StateHasher) {
	for _, v := range []float64{w.Speed, w.Yaw, w.Part, w.Walk} {
		h.Float64(v)
	}
	for _, f := range w.Feet {
		for _, v := range []float64{f.At.X, f.At.Z, f.From.X, f.From.Z, f.Yaw, f.Was} {
			h.Float64(v)
		}
	}
}

// turned is the angle from b to a, the short way.
func turned(a, b float64) float64 { return math.Remainder(a-b, 2*math.Pi) }

func away(a, b nav.Point) float64 { return exact.Hypot(a.X-b.X, a.Z-b.Z) }
