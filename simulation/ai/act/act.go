// Package act has the actions that most agents need, for package behave:
//
//	go_to        to (point), speed, reach, closest   walk to a point, which may move
//	chase        target (entity), speed, reach       walk to an entity that Guide.Locate finds
//	patrol       stop (key, int), speed, reach       walk to stop number stop of Body.Patrol, then add 1 to it
//	flee         from (point), distance, speed       walk away until distance metres from a point
//	look_around  ticks, angle                        turn left and right by angle, in radians
//
// They end in success where they say, and in failure when no route leads
// there or the search for one runs into its limit. A closest of true makes
// go_to succeed at the end of a route that gets only near its point. A chase
// goes as near as it can and fails at the end of such a route. Speeds are in
// metres per second and 1.5 by default; reach is how near is there, 0.25 m by
// default.
//
// The actions find routes through a [Ground] and write the velocity and facing
// they want to a [Body]. The game moves the body: by [Body.Advance], by
// physics, or in a crowd ([Grid.Lead]). Call [Grid.RecheckDoors] when a door
// closes. Use a limit node for other obstructions that can stall a walk.
//
//god3:sim
package act

import (
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/exact"
	"github.com/trogonengine/trogon/simulation/ai/behave"
)

const (
	defaultSpeed = 1.5
	defaultReach = .25
	corner       = .1 // a corner this near is passed
	storey       = 1.5
)

// Body is the part of an agent that walks. It is plain data: save it with the
// rest of the agent. The Patrol is shared and never written.
type Body struct {
	At  mgl32.Vec3 // the feet, on the ground; the game moves it
	Yaw float64    // where it faces, in radians: 0 is -Z, and more turns left
	// Turn is how fast it turns, in radians per second. 0 turns at once.
	Turn float64

	Patrol []mgl32.Vec3 `json:"-"`

	// The actions write what follows.
	Velocity mgl32.Vec3   // metres per second
	Speed    float64      // the most it wants to go; 0 stands still
	Route    []mgl32.Vec3 // the way it goes, from Next on
	Next     uint32
	Goal     mgl32.Vec3 // what the route was made for: it leads there, or away from there
	Short    bool       // the route ends out of reach of its goal
	Planned  uint64     // the tick in which it was made
	Round    uint64     // of the last search, as in Guide
}

// Forward returns where the body faces.
func (b *Body) Forward() mgl32.Vec3 {
	sin, cos := exact.Sincos(b.Yaw)
	return mgl32.Vec3{float32(-sin), 0, float32(-cos)}
}

// Advance moves the body by its velocity, for a game without physics.
func (b *Body) Advance(dt float64) {
	for i := range b.At {
		b.At[i] += float32(float64(b.Velocity[i]) * dt)
	}
}

// Halt makes the body stand still and drops its route.
func (b *Body) Halt() {
	b.Velocity, b.Speed, b.Route, b.Next, b.Short = mgl32.Vec3{}, 0, b.Route[:0], 0, false
}

// CopyFrom makes b equal to src, reusing its memory.
func (b *Body) CopyFrom(src *Body) {
	route := append(b.Route[:0], src.Route...)
	*b = *src
	b.Route = route
}

// Hash feeds the body to h, without its Patrol.
func (b *Body) Hash(h *core.StateHasher) {
	h.Value(core.Vec3Value(b.At))
	h.Float64(b.Yaw)
	h.Float64(b.Turn)
	h.Value(core.Vec3Value(b.Velocity))
	h.Float64(b.Speed)
	h.Uint64(uint64(len(b.Route)))
	for _, p := range b.Route {
		h.Value(core.Vec3Value(p))
	}
	h.Uint32(b.Next)
	h.Value(core.Vec3Value(b.Goal))
	h.Bool(b.Short)
	h.Uint64(b.Planned)
	h.Uint64(b.Round)
}

// Guide is what all bodies of a level share.
type Guide struct {
	Ground Ground
	Rate   int // ticks per second
	// Searches is the most routes looked for in one tick, 0 for 16. An agent
	// that gets none goes on as it was, or waits, and asks again.
	Searches int
	// Round numbers the rounds of searches, and Full says that the last tick
	// left someone without: the round then goes on, and those who had a search
	// in it wait for the next. They are the only state: save them with the
	// bodies.
	Round uint64
	Full  bool
	// Locate finds an entity for chase.
	Locate func(uuid.UUID) (mgl32.Vec3, bool)

	left int
	late bool // the round began in an earlier tick
}

// Begin starts a tick. Call it before the first tree steps, also when a tick
// runs again after a rollback.
func (g *Guide) Begin() {
	if g.left = g.Searches; g.left <= 0 {
		g.left = 16
	}
	if g.late = g.Full; !g.late {
		g.Round++
	}
	g.Full = false
}

// search takes one of the tick's searches for b. Agents ask in the order in
// which their trees step, and one whose walk fails asks in every tick. The
// rounds keep such agents from taking all searches.
func (g *Guide) search(b *Body, now uint64) bool {
	if g.late && b.Round == g.Round && b.Planned != now {
		return false
	}
	if g.left <= 0 {
		g.Full = true
		return false
	}
	g.left--
	b.Round = g.Round
	return true
}

// Walker is what the actions need of a game's agent.
type Walker interface {
	Body() *Body
	Guide() *Guide
}

// Register adds the actions to a library.
func Register[G Walker](lib *behave.Library[G]) {
	stop := func(t behave.Tick[G]) { t.Game.Body().Halt() }

	lib.ActionWith("go_to", func(a *behave.Args) behave.Task[G] {
		to, speed, reach, closest := a.Input[mgl32.Vec3]("to"), a.Input("speed", defaultSpeed), a.Input("reach", defaultReach), a.Input("closest", false)
		return behave.Task[G]{Stop: stop, Run: func(t behave.Tick[G]) behave.Status {
			return walk(t, t.Read(to), t.Read(speed), t.Read(reach), t.Read(closest), behave.Success)
		}}
	})
	lib.ActionWith("chase", func(a *behave.Args) behave.Task[G] {
		target, speed, reach := a.Input[uuid.UUID]("target"), a.Input("speed", defaultSpeed), a.Input("reach", defaultReach)
		return behave.Task[G]{Stop: stop, Run: func(t behave.Tick[G]) behave.Status {
			g := t.Game.Guide()
			if g.Locate != nil {
				if to, ok := g.Locate(t.Read(target)); ok {
					return walk(t, to, t.Read(speed), t.Read(reach), true, behave.Failure)
				}
			}
			t.Game.Body().Halt()
			return behave.Failure
		}}
	})
	lib.ActionWith("patrol", func(a *behave.Args) behave.Task[G] {
		stopAt, speed, reach := a.Key[int]("stop"), a.Input("speed", defaultSpeed), a.Input("reach", defaultReach)
		return behave.Task[G]{Stop: stop, Run: func(t behave.Tick[G]) behave.Status {
			stops, at := t.Game.Body().Patrol, t.State.Get(stopAt)
			if len(stops) == 0 {
				return behave.Failure
			}
			if at < 0 || at >= len(stops) {
				at = 0
			}
			s := walk(t, stops[at], t.Read(speed), t.Read(reach), false, behave.Success)
			if s == behave.Success {
				t.State.Set(stopAt, (at+1)%len(stops))
			}
			return s
		}}
	})
	lib.ActionWith("flee", func(a *behave.Args) behave.Task[G] {
		from, distance, speed := a.Input[mgl32.Vec3]("from"), a.Input("distance", 10.), a.Input("speed", defaultSpeed)
		return behave.Task[G]{Stop: stop, Run: func(t behave.Tick[G]) behave.Status {
			return flee(t, t.Read(from), t.Read(distance), t.Read(speed))
		}}
	})
	lib.ActionWith("look_around", func(a *behave.Args) behave.Task[G] {
		ticks, angle := a.Input("ticks", 120), a.Input("angle", math.Pi/3)
		return behave.Task[G]{Run: func(t behave.Tick[G]) behave.Status {
			long, b := uint64(max(1, t.Read(ticks))), t.Game.Body()
			if t.First() {
				b.Halt()
			}
			// One turn to each side and back: each tick adds what the sine
			// wave does, so where it began need not be remembered.
			wave := func(n uint64) float64 { return exact.Sin(2 * math.Pi * float64(n) / float64(long)) }
			b.Yaw = wrap(b.Yaw + float64(t.Read(angle)*(wave(t.Elapsed()+1)-wave(t.Elapsed()))))
			if t.Elapsed()+1 < long {
				return behave.Running
			}
			return behave.Success
		}}
	})
}

// flat returns the way from a to b on the plane, and its length.
func flat(a, b mgl32.Vec3) (x, z, far float64) {
	x, z = float64(b[0])-float64(a[0]), float64(b[2])-float64(a[2])
	return x, z, exact.Hypot(x, z)
}

func near(a, b mgl32.Vec3, reach float64) bool {
	_, _, far := flat(a, b)
	return far <= reach && math.Abs(float64(a[1])-float64(b[1])) <= storey
}

// walk takes the body one tick towards a point. With closest it takes a route
// that ends short of the point too, and returns short at the end of it.
func walk[G Walker](t behave.Tick[G], to mgl32.Vec3, speed, reach float64, closest bool, short behave.Status) behave.Status {
	reach = max(reach, .01)
	b, g := t.Game.Body(), t.Game.Guide()
	if t.First() {
		b.Halt()
	}
	if near(b.At, to, reach) {
		b.Halt()
		return behave.Success
	}
	// A goal that moves needs a new route once it is off by a tenth of the
	// way, so a chase searches more often the closer it gets.
	_, _, far := flat(b.At, to)
	_, _, off := flat(b.Goal, to)
	moved := off > max(reach, far/10) || math.Abs(float64(b.Goal[1])-float64(to[1])) > storey
	if len(b.Route) == 0 || moved && !b.crossing(g) {
		if g.search(b, t.Now) {
			if !b.plan(g, to, reach, closest, t.Now) {
				b.Halt()
				b.Planned = t.Now
				return behave.Failure
			}
		} else if len(b.Route) == 0 {
			return behave.Running
		}
	}
	if b.follow(g, speed, reach) {
		return behave.Running
	}
	// The route ended before the goal was in reach. follow stops a little
	// ahead of the last point, so when that point is in reach, the walk is over:
	// another route would end at the same place.
	ended, there := b.Short, near(b.Route[len(b.Route)-1], to, reach)
	b.Halt()
	if ended {
		return short
	}
	if there {
		return behave.Success
	}
	return behave.Running // the goal moved on: a new route follows
}

// crossing reports whether the body is on its way across a link, where it
// keeps its route.
func (b *Body) crossing(g *Guide) bool {
	c, ok := g.Ground.(interface{ crossing(*Body) bool })
	return ok && c.crossing(b)
}

// plan gives the body a new route. Without closest that has to end within
// reach of its goal. If there is none, plan returns false and the body keeps
// the route it had.
func (b *Body) plan(g *Guide, to mgl32.Vec3, reach float64, closest bool, now uint64) bool {
	had := len(b.Route)
	route, whole, ok := g.Ground.Route(b.At, to, b.Route)
	b.Route = route[:had]
	if !ok || len(route) == had {
		return false
	}
	// A mesh ends a route on the ground next to a point that is off it.
	short := !whole || !near(route[len(route)-1], to, reach)
	if short && !closest {
		return false
	}
	b.Route = append(route[:0], route[had:]...)
	b.Next, b.Goal, b.Short, b.Planned = 0, to, short, now
	return true
}

// follow sets the velocity along the route. It reports false at the end.
func (b *Body) follow(g *Guide, speed, reach float64) bool {
	rate := float64(g.Rate)
	for ; int(b.Next) < len(b.Route); b.Next++ {
		p := b.Route[b.Next]
		x, z, far := flat(b.At, p)
		if far <= corner {
			if int(b.Next) < len(b.Route)-1 {
				// A door can spare both legs but close the shortcut.
				// Walk all the way to the corner in that case.
				grid, onGrid := g.Ground.(*Grid)
				if far == 0 || !onGrid {
					continue
				}
				next := grid.Point(b.Route[b.Next+1])
				// A link can intentionally span blocked ground. Keep
				// the usual arrival tolerance at its entrance.
				if grid.Grid.ClearLine(grid.Point(b.At), next) || !grid.Grid.ClearLine(grid.Point(p), next) {
					continue
				}
			} else if far <= reach {
				continue
			}
		}
		b.Speed = speed
		k := min(speed, far*rate) / far // no farther than the corner
		b.Velocity = mgl32.Vec3{float32(x * k), float32((float64(p[1]) - float64(b.At[1])) * k), float32(z * k)}
		b.face(exact.Atan2(-x, -z), rate)
		return true
	}
	return false
}

func (b *Body) face(yaw, rate float64) {
	by := wrap(yaw - b.Yaw)
	if b.Turn > 0 {
		most := b.Turn / rate
		by = min(most, max(-most, by))
	}
	b.Yaw = wrap(b.Yaw + by)
}

func wrap(angle float64) float64 { return math.Remainder(angle, 2*math.Pi) }

func flee[G Walker](t behave.Tick[G], from mgl32.Vec3, distance, speed float64) behave.Status {
	b, g := t.Game.Body(), t.Game.Guide()
	if t.First() {
		b.Halt()
	}
	x, z, far := flat(from, b.At)
	if far >= distance {
		b.Halt()
		return behave.Success
	}
	// Look again once what it flees from has moved by a quarter of its
	// distance: the old way may lead right to it.
	_, _, off := flat(b.Goal, from)
	still := len(b.Route) == 0
	if (still || off > max(defaultReach, far/4) && !b.crossing(g)) && g.search(b, t.Now) {
		if far == 0 {
			f := b.Forward()
			x, z, far = -float64(f[0]), -float64(f[2]), 1
		}
		// Straight away from it, or else ever more to the side.
		found := false
		for i, turn := range [...]float64{0, math.Pi / 4, -math.Pi / 4, math.Pi / 2, -math.Pi / 2} {
			sin, cos := exact.Sincos(turn)
			k := (distance + 1) / far
			to := from
			to[0] += float32((float64(x*cos) - float64(z*sin)) * k)
			to[1] = b.At[1]
			to[2] += float32((float64(x*sin) + float64(z*cos)) * k)
			if i > 0 {
				g.left--
			}
			if found = b.plan(g, to, corner, false, t.Now); found {
				break
			}
		}
		b.Goal = from
		if !found && still {
			b.Planned = t.Now
			return behave.Failure
		}
	}
	if len(b.Route) == 0 {
		return behave.Running // it has to wait for a search
	}
	if !b.follow(g, speed, corner) {
		b.Halt() // what it flees from came after it: look again
	}
	return behave.Running
}
