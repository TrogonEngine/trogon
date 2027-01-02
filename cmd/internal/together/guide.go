package together

import (
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/cmd/internal/tour"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

const (
	near     = 0.5     // m: this close to a waypoint is there
	turnRate = 5. / 60 // radians a tick
)

// Guide walks for a player: over the roads from landmark to landmark, and
// back again, without end. What it does is no part of the simulation, only the
// commands are.
type Guide struct {
	plugin *Plugin
	player int
	route  []tour.Waypoint
	next   int
	yaw    float64
}

// Guide returns one for a player. It starts where the player stands.
func (p *Plugin) Guide(player int) *Guide {
	return &Guide{plugin: p, player: player, route: slices.Clone(p.route), next: -1}
}

// Command returns what the player does now.
func (g *Guide) Command() Command {
	at := g.plugin.Feet(g.player)
	if g.next < 0 {
		g.next = g.find(at)
	}
	for range g.route {
		to := g.route[g.next]
		if math.Hypot(float64(to.X-at[0]), float64(to.Z-at[2])) > near {
			break
		}
		if g.next++; g.next == len(g.route) {
			slices.Reverse(g.route)
			g.next = 1
		}
	}
	to := g.route[g.next]
	want := math.Atan2(float64(to.X-at[0]), float64(to.Z-at[2]))
	g.yaw += max(-turnRate, min(turnRate, math.Remainder(want-g.yaw, 2*math.Pi)))
	// It walks straight to the waypoint, also while it still turns.
	sin, cos := math.Sincos(want - g.yaw)
	return Command{Forward: int8(math.Round(cos * 127)), Side: int8(math.Round(-sin * 127)), Turn: turn(g.yaw)}
}

// find returns the end of the stretch of the route that is nearest, for one who
// comes back somewhere on it.
func (g *Guide) find(at mgl32.Vec3) int {
	best, least := 1, math.Inf(1)
	for i := 1; i < len(g.route); i++ {
		a, b := g.route[i-1], g.route[i]
		dx, dz := float64(b.X-a.X), float64(b.Z-a.Z)
		x, z := float64(at[0]-a.X), float64(at[2]-a.Z)
		t := max(0, min(1, (x*dx+z*dz)/max(dx*dx+dz*dz, 1e-9)))
		if d := math.Hypot(x-t*dx, z-t*dz); d < least {
			best, least = i, d
		}
	}
	return best
}

// Keyboard returns the commands of who sits at the keyboard: W, A, S and D to
// walk, the arrows, Q and E or a dragged mouse to turn.
func (p *Plugin) Keyboard() func() Command {
	yaw := 0.
	return func() Command {
		in, ok := p.app.Resource[*core.InputSnapshot]()
		if !ok {
			return Command{Turn: turn(yaw)}
		}
		key := func(plus, minus platform.Key) int {
			n := 0
			if in.Down(core.DeviceKeyboard, plus) {
				n++
			}
			if in.Down(core.DeviceKeyboard, minus) {
				n--
			}
			return n
		}
		yaw += turnRate / 2 * float64(max(-1, min(1, key(platform.KeyLeft, platform.KeyRight)+key(platform.KeyQ, platform.KeyE))))
		if in.Down(core.DeviceMouse, platform.MouseLeft) || in.Down(core.DeviceMouse, platform.MouseRight) {
			dx, _ := in.Motion()
			yaw -= float64(dx) * 0.005
		}
		return Command{Forward: int8(127 * key(platform.KeyW, platform.KeyS)), Side: int8(127 * key(platform.KeyD, platform.KeyA)), Turn: turn(yaw)}
	}
}
