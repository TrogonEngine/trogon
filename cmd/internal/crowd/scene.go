package crowd

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/characters/presence"
	"github.com/trogonengine/trogon/cmd/internal/tour"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/core/exact"
	nav "github.com/trogonengine/trogon/navigation"
	"github.com/trogonengine/trogon/render/testscene"
	"github.com/trogonengine/trogon/worlds/terrain"
)

const speaker = 0 // the index of the one who speaks

// Act is how far the scene got.
type Act uint8

// The acts, in order.
const (
	ActWalk  Act = iota // everybody walks
	ActHalt             // the speaker slows down
	ActTurn             // and turns to where the camera will be
	ActSay              // the close-up
	ActLeave            // the speaker walks on
	ActOver             // and so it goes on for ever
)

// Scene is the part of the state that tells the story.
type Scene struct {
	Act   Act
	Since uint64  // ticks in this act
	Bear  float64 // where the camera of the close-up is from the speaker
	Guard bool    // the camera takes up room among the people
	Yaw   float64 // of the camera that follows
	Eye   mgl32.Vec3
	Turn  mgl32.Quat
}

// The close-up, for somebody of size 1, in metres and radians.
const (
	aside    = .26 // the camera is a little to the left of where the speaker faces
	distance = 1.45
	eyeLevel = 1.60
	lookAt   = 1.455
	pivot    = 1.533 // of the head, as it stands

	closeFov = .50
	wideFov  = .95

	// Reserve the whole foreground, even when the lens is off the road.
	// At 16:9 the shot is .66 m either side of the speaker. This disc
	// covers both corners and the lens at its furthest position.
	guardOffset = .57
	guardRadius = .90
)

// listener is where the camera is from the speaker's head, for the script.
func listener() [3]float64 {
	sin, cos := exact.Sincos(aside)
	return [3]float64{distance * sin, eyeLevel - pivot - .085, distance * cos}
}

func (c *Scene) next(a Act) { c.Act, c.Since = a, 0 }

// direct moves the story on by a tick, before anybody moves.
func (p *Plugin) direct(ctx *core.SystemCtx, w *core.World, s world.Store, at *State, ground *terrain.Map, chars world.View[presence.Character, *presence.Character], dt float64) {
	c, a := &at.Scene, &at.Agents[speaker]
	c.Since++
	switch c.Act {
	case ActWalk:
		if at.Tick >= SpeakAt {
			c.next(ActHalt)
		}
	case ActHalt:
		if a.MaxSpeed = max(a.MaxSpeed-float64(1.1*dt), 0); a.MaxSpeed > 0 {
			return
		}
		// Standing, it waits for a moment when nobody is where the camera
		// goes, but not for ever.
		a.State, a.Velocity = nav.AtLink, nav.Point{}
		bear, ok := p.frame(at, ground, c.Since > 600)
		if ok {
			c.Bear, c.Guard = bear, true
			camera := &at.Agents[len(at.Walkers)]
			camera.Position, camera.State = out(a.Position, bear, guardOffset), nav.AtLink
			camera.Route = nav.Trail{Points: []nav.Point{camera.Position}}
			c.next(ActTurn)
		}
	case ActTurn:
		g := &at.Walkers[speaker]
		if c.Since < 30 || math.Abs(turned(c.Bear-aside, g.Yaw)) > .03 || !g.atRest(a.Position, 1) {
			return
		}
		if e, ok := s.Lookup(PersonID(speaker)); ok {
			ch := chars.Get(e)
			ch.Script, ch.Loop, ch.Playing = core.MustText(scriptSay), false, true
		}
		c.next(ActSay)
		world.Commands(ctx, w).Teleport(world.RefID(CameraID()))
	case ActSay:
		cast, ok := presence.Of(w)
		if c.Since < 30 || !ok || !cast.Done(PersonID(speaker)) {
			return
		}
		if e, ok := s.Lookup(PersonID(speaker)); ok {
			ch := chars.Get(e)
			ch.Script, ch.Loop = core.MustText(idle(speaker%idlers)), true
		}
		// The close-up interrupted the walk. Continue the same trip.
		a.State = nav.Moving
		c.Guard = false
		c.Yaw = at.Walkers[speaker].Yaw
		c.next(ActLeave)
		world.Commands(ctx, w).Teleport(world.RefID(CameraID()))
	case ActLeave:
		a.MaxSpeed = min(a.MaxSpeed+float64(1.1*dt), pace(speaker))
		if c.Since >= after {
			c.next(ActOver)
		}
	}
}

// face is where the speaker turns, or NaN for where it goes.
func (c *Scene) face() float64 {
	if c.Act == ActTurn || c.Act == ActSay {
		return c.Bear - aside
	}
	return math.NaN()
}

// out is the point some way out from another in a direction.
func out(from nav.Point, yaw, d float64) nav.Point {
	sin, cos := exact.Sincos(yaw)
	return nav.Point{X: from.X + float64(sin*d), Z: from.Z + float64(cos*d)}
}

// frame finds the direction from the speaker in which the camera has the
// best view of a lit face. Wait for a clear shot unless time is up.
func (p *Plugin) frame(at *State, ground *terrain.Map, must bool) (bear float64, ok bool) {
	from := at.Agents[speaker].Position
	level := func(q nav.Point) float64 {
		x, z := p.places.world(q)
		y, _ := ground.Height(x, z)
		return float64(y)
	}
	feet, best := level(from), math.Inf(-1)
	sun := testscene.Sun().Direction
	toSun := atan2(-float64(sun[0]), -float64(sun[2]))
try:
	for k := range 24 {
		yaw := float64(float64(k) * (2 * math.Pi / 24))
		for _, d := range []float64{.5, 1, distance, distance + .5} {
			if level(out(from, yaw, d)) > feet+eyeLevel-.45 {
				continue try // behind a bank
			}
		}
		for _, tree := range p.places.trees {
			for _, d := range []float64{.4, .9, distance} {
				if away(tree, out(from, yaw, d)) < .8 {
					continue try
				}
			}
			// Nor one that seems to grow out of the head.
			for _, d := range []float64{-1.5, -3} {
				if away(tree, out(from, yaw, d)) < 1.2 {
					continue try
				}
			}
		}
		if !must {
			guard := out(from, yaw, guardOffset)
			for i := 1; i < len(at.Walkers); i++ {
				if away(at.Agents[i].Position, guard) < guardRadius+radius+.1 {
					continue try
				}
			}
		}
		// Light from a side is best, and the less to turn the better.
		light := math.Abs(math.Abs(turned(toSun, yaw)) - .55)
		score := -light - float64(.12*math.Abs(turned(yaw, at.Walkers[speaker].Yaw)))
		if !p.places.grid.Open(out(from, yaw, 1.15).Cell()) && !p.places.grid.Open(out(from, yaw, .7).Cell()) {
			score += .3 // leaves the road free
		}
		if score > best {
			bear, ok, best = yaw, true, score
		}
	}
	return bear, ok
}

// aim puts the camera where the act wants it, dt seconds later.
func (c *Scene) aim(p *Plugin, at *State, ground *terrain.Map, dt float64) {
	from := at.Agents[speaker].Position
	level := func(q nav.Point) float64 {
		x, z := p.places.world(q)
		y, _ := ground.Height(x, z)
		return float64(y)
	}
	feet := level(from)
	set := func(q nav.Point, y, to float64) {
		x, z := p.places.world(q)
		c.Eye = mgl32.Vec3{x, float32(y), z}
		dx, dz := from.X-q.X, from.Z-q.Z
		c.Turn = look(dx, to-y, dz)
	}
	if c.Act == ActSay {
		// It comes closer as the line goes on.
		d := distance - float64(.12*min(float64(c.Since)/420, 1))
		set(out(from, c.Bear, d), feet+eyeLevel, feet+lookAt)
		return
	}
	// Behind the speaker, and over the others.
	if c.Act != ActTurn && c.Act != ActHalt {
		c.Yaw = math.Remainder(c.Yaw+float64(turned(at.Walkers[speaker].Yaw, c.Yaw)*min(float64(1.2*dt), 1)), 2*math.Pi)
	}
	q := out(from, c.Yaw, -5.6)
	y := max(feet+2.9, level(q)+1.2)
	set(q, y, feet+1.0)
}

func (c *Scene) fov() float32 {
	if c.Act == ActSay {
		return closeFov
	}
	return wideFov
}

func (c *Scene) camera() world.Transform {
	return world.Transform{Position: c.Eye, Rotation: c.Turn, Scale: mgl32.Vec3{1, 1, 1}}
}

func (c *Scene) hash(h *core.StateHasher) {
	h.Uint64(uint64(c.Act))
	h.Uint64(c.Since)
	h.Float64(c.Bear)
	h.Bool(c.Guard)
	h.Float64(c.Yaw)
	for _, v := range []float32{c.Eye[0], c.Eye[1], c.Eye[2], c.Turn.W, c.Turn.V[0], c.Turn.V[1], c.Turn.V[2]} {
		h.Float32(v)
	}
}

func atan2(y, x float64) float64 { return exact.Atan2(y, x) }

// look is the rotation of a camera that looks along a direction, upright.
func look(x, y, z float64) mgl32.Quat {
	turn := tour.Heading(atan2(-x, -z))
	sin, cos := exact.Sincos(atan2(y, exact.Hypot(x, z)) / 2)
	up := mgl32.Quat{W: float32(cos), V: mgl32.Vec3{float32(sin), 0, 0}}
	return world.Compose(world.GlobalTransform{Rotation: turn}, world.Transform{Rotation: up}).Rotation
}
