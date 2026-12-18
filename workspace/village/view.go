//go:build !nullbackend

package main

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/render/scene2d"
	"github.com/trogonengine/render/testscene"
	"github.com/trogonengine/worlds"
	"github.com/trogonengine/worlds/life"
)

type vec = mgl32.Vec3
type mat = mgl32.Mat4

type view struct {
	nearbyItems []life.Item
	cube        gfx.MeshID
	scenery     []gfx.Instance
	hud         *scene2d.Pass
	ui          overlay
}

type model struct {
	cube      gfx.MeshID
	instances []gfx.Instance
	parent    mat
}

func move(x, y, z float32) mat { return mgl32.Translate3D(x, y, z) }
func turn(angle float32) mat   { return mgl32.HomogRotate3DY(angle) }
func (m *model) box(x, y, z, w, h, d float32, color uint32) {
	m.boxAt(move(x, y, z), w, h, d, color)
}
func (m *model) boxAt(local mat, w, h, d float32, c uint32) {
	m.instances = append(m.instances, gfx.Instance{
		Mesh: m.cube, Transform: m.parent.Mul4(local).Mul4(mgl32.Scale3D(w/2, h/2, d/2)),
		Color: mgl32.Vec4{linear[c>>16&255], linear[c>>8&255], linear[c&255], 1},
	})
}

var linear = func() (t [256]float32) {
	for i := range t {
		t[i] = float32(math.Pow(float64(i)/255, 2.2))
	}
	return
}()

func (g *game) position(c cell) vec {
	h, _, _ := g.net.Ground(c)
	return vec{float32(c.X) + .5, float32(h) / 100, float32(c.Z) + .5}
}

func newView(r gfx.Renderer, g *game) (*view, error) {
	cube, err := r.CreateMesh(testscene.CubeMesh())
	if err != nil {
		return nil, err
	}
	hud, err := scene2d.Register(r)
	if err != nil {
		return nil, err
	}
	m := model{cube: cube, parent: mgl32.Ident4()}
	m.terrain(g)
	return &view{cube: cube, scenery: m.instances, hud: hud}, nil
}

func (m *model) terrain(g *game) {
	n := g.net
	region := n.Region
	for z := region.MinZ; z < region.MaxZ; z++ {
		for x := region.MinX; x < region.MaxX; x++ {
			c := cell{X: x, Z: z}
			height, b, _ := n.Ground(c)
			y := float32(height) / 100
			tint := uint32(47*x+23*z+37*x*z) % 5
			shade := [5]uint32{0x348da6, 0x87b65c, 0x528e56, 0x969b8e, 0xd8ad73}[b] + 0x020301*tint
			if b == worlds.Water {
				y = -.06
			}
			if n.Road(c) {
				shade = 0xdfb97c + 0x020201*tint
			} else if n.Reserved(c) && b != worlds.Water {
				shade = 0xb4b960
			}
			cx, cz := float32(x)+.5, float32(z)+.5
			m.box(cx, (y-4)/2, cz, 1, y+4, 1, shade)
			if b == worlds.Grass && !n.Reserved(c) && tint == 1 {
				m.box(cx, y+.09, cz, .05, .2, .05, 0x4b7a40)
				m.box(cx, y+.2, cz, .12, .1, .12, 0xffdd8e)
			}
		}
	}
	for _, tree := range n.Props {
		overlap := false
		for _, house := range g.houses {
			if nearby(house, cell{X: tree.X, Z: tree.Z}) {
				overlap = true
				break
			}
		}
		if overlap {
			continue
		}
		c := cell{X: tree.X, Z: tree.Z}
		at := g.position(c)
		m.parent = move(at[0], at[1], at[2])
		m.box(0, .52, 0, .28, 1.1, .28, 0x70483b)
		for i, col := range []uint32{0x235746, 0x2f7352, 0x50975b, 0x74a359} {
			side := 1.72 - float32(i)*.36
			m.box(0, 1.05+float32(i)*.55, 0, side, .7, side, col)
		}
	}
	for i, c := range g.houses {
		at := g.position(c)
		m.parent = move(at[0], at[1], at[2])
		roof := []uint32{0xb54d39, 0x29586c, 0xb67640, 0x6a4154, 0x466e6a}[i%5]
		m.box(0, -.6, 0, 3.05, 2, 3.05, 0x716760)
		m.box(0, 1.4, 0, 2.88, 2.1, 2.86, 0xf3d49b)
		for _, s := range []float32{-1, 1} {
			m.box(1.36*s, 1.3, 1.43, .15, 2.2, .15, 0x714231)
			m.box(.94*s, 1.55, 1.44, .59, .76, .1, 0x5e382f)
			m.box(.94*s, 1.55, 1.5, .44, .62, .06, 0xffd778)
			m.box(.94*s, 1.55, 1.54, .055, .62, .05, 0x6a4b38)
			m.box(.94*s, 1.12, 1.55, .73, .1, .26, 0x844430)
		}
		m.box(0, 1.14, 1.44, .87, 1.68, .12, 0x623931)
		m.box(0, 1.11, 1.52, .66, 1.5, .09, 0x39817c)
		m.box(.2, 1.05, 1.6, .09, .1, .1, 0xffc95e)
		m.box(0, .18, 1.62, 1.08, .38, .4, 0x988574)
		for k := range 6 {
			m.box(0, 2.47+float32(k)*.23, 0, 3.46, .26, 3.6-float32(k)*.61, roof+uint32(k)*0x050301)
		}
		m.box(-.94, 3.52, -.42, .37, 1.39, .41, 0x805547)
		m.box(-.94, 4.19, -.42, .52, .16, .55, 0x4d3940)
	}
}

func mix(a, b vec, f float32) vec { return a.Add(b.Sub(a).Mul(f)) }
func (m *model) walker(a, b vec, f float32, coat uint32, player, work bool) {
	at := mix(a, b, f)
	stride := float32(0)
	yaw := float32(0)
	if a != b {
		yaw = float32(math.Atan2(float64(b[0]-a[0]), float64(b[2]-a[2])))
		stride = float32(math.Sin(float64(f) * math.Pi * 2))
	}
	m.parent = move(at[0], at[1]+.04*stride*stride, at[2]).Mul4(turn(yaw))
	for _, side := range []float32{-1, 1} {
		phase := side * stride * .15
		m.box(.12*side, .23, phase, .18, .39, .19, 0x32334a)
		m.box(.12*side, .095, phase+.05, .2, .17, .3, 0x502e28)
		if work {
			// Pivot the arm at the shoulder once the resident reaches the workplace.
			angle := float32(.85) + .45*side*float32(math.Sin(2*math.Pi*float64(f)))
			arm := move(.308*side, .92, 0).Mul4(mgl32.HomogRotate3DX(-angle))
			m.boxAt(arm.Mul4(move(0, -.21, 0)), .14, .42, .2, coat)
			m.boxAt(arm.Mul4(move(0, -.45, 0)), .14, .14, .18, 0xe4aa78)
		} else {
			m.box(.308*side, .71, -phase, .14, .42, .2, coat)
			m.box(.308*side, .47, -phase, .14, .14, .18, 0xe4aa78)
		}
	}
	m.box(0, .67, 0, .49, .62, .33, coat)
	m.box(0, .52, 0, .5, .09, .35, 0x653e2b)
	m.box(0, .52, .18, .12, .075, .04, 0xffc65c)
	m.box(0, 1.19, 0, .48, .46, .45, 0xf6bb8b)
	m.box(0, 1.39, -.04, .54, .18, .52, 0x442a25)
	m.box(0, 1.23, -.2, .5, .27, .15, 0x442a25)
	m.box(0, .96, 0, .53, .12, .43, 0xffcb51)
	for _, x := range []float32{-.105, .105} {
		m.box(x, 1.22, .231, .058, .08, .018, 0x2e2024)
	}
	if player {
		m.box(0, 1.47, 0, .72, .08, .68, 0x203047)
		m.box(0, 1.56, 0, .51, .15, .49, coat)
		m.box(0, 1.65, 0, .4, .07, .39, 0xffbe45)
		m.box(0, .7, -.23, .4, .49, .2, 0xa65c32)
	}
}

func (v *view) frame(g *game, p *gfx.FramePacket, w, h uint32, target gfx.ViewTarget, alpha float32) {
	fraction := min(1, (float32(stepTicks-g.walking)+alpha)/stepTicks)
	a, b := g.position(g.previous), g.position(g.player)
	focus := mix(a, b, fraction)
	camera := testscene.View(w, h)
	camera.Target = target
	camera.View = mgl32.LookAtV(focus.Add(vec{0, 12, 9}), focus.Add(vec{0, .65, 0}), vec{0, 1, 0})
	camera.Clear = gfx.Color{R: .34, G: .62, B: .76, A: 1}
	p.Views = append(p.Views, camera)
	p.Sun = testscene.Sun()
	p.Sun.Direction = vec{.5, -1, -.33}
	p.Sun.Color = vec{1, .96, .86}
	p.Sun.Shadows = true
	p.Sun.Ambient = .36
	if hour := (g.town.Time() / 3600) % 24; (g.options.Routines || g.options.Roaming || g.options.Errands) && (hour < 6 || hour >= 19) {
		p.Sun.Color = vec{.27, .39, .68}
		p.Sun.Ambient = .53
	}
	m := model{cube: v.cube, instances: append(p.Instances, v.scenery...)}
	m.walker(a, b, fraction, 0x2053a3, true, false)
	v.ui.begin(w, h)
	for i, r := range cast {
		actor, ok := g.town.Lookup(r.ID)
		if !ok {
			continue
		}
		from, to := g.position(actor.Previous), g.position(actor.Position)
		// Make co-located residents readable at the post and during alarms.
		offset := vec{-.56, 0, -.34}
		if i%2 != 0 {
			offset[0] = .56
		}
		if i >= 2 {
			offset[2] = .34
		}
		from = from.Add(offset)
		to = to.Add(offset)
		f := g.town.Fraction(alpha)
		m.walker(from, to, f, []uint32{0xd54228, 0x177553, 0xac4776, 0x7d51a6}[i], false, working(actor))
		v.ui.label(camera, mix(from, to, f), actor.ID)
	}
	if len(g.residents) > 0 {
		for _, l := range g.net.Landmarks {
			if !g.town.RoadBlocked(l.Cell) {
				continue
			}
			at := g.position(l.Cell)
			m.parent = move(at[0], at[1], at[2])
			m.box(0, .6, 0, .95, .22, .15, 0xeb553e)
			for _, x := range []float32{-.35, .35} {
				m.box(x, .38, 0, .12, .76, .12, 0x513836)
			}
		}
	}
	// Only materialise objects within the visible neighbourhood.
	region := g.visibleRegion()
	v.nearbyItems = g.town.AppendGroundItems(v.nearbyItems[:0], region)
	for _, item := range v.nearbyItems {
		spot := item.Placement
		at := g.position(spot.Cell)
		at[0] += float32(spot.OffsetCM[0])/100 - .5
		at[1] += float32(spot.OffsetCM[1]) / 100
		at[2] += float32(spot.OffsetCM[2])/100 - .5
		m.parent = move(at[0], at[1], at[2]).Mul4(turn(mgl32.DegToRad(float32(spot.Rotation[1]) / 1000)))
		if item.Kind == "HAMMER" {
			m.box(0, .06, 0, .085, .12, .61, 0x91502e)
			m.box(0, .115, .21, .39, .23, .2, 0x52657b)
		} else {
			m.box(0, .25, 0, .28, .41, .28, 0xffb22f)
			for _, y := range []float32{.05, .46} {
				m.box(0, y, 0, .34, .09, .34, 0x2b3852)
			}
			m.box(0, .56, 0, .12, .14, .1, 0x4b3641)
		}
	}
	p.Instances = m.instances
	v.ui.draw(g)
	v.hud.Set(v.ui.quads)
}
