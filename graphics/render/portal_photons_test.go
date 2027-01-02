package render

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// A narrow index-one slab selects a pencil of rays. Turn the beam by
// ninety degrees and measure raw photon landings before any filtering.
func TestPortalPhotons(t *testing.T) {
	s := causticStage(t, 96, 96, Config{})
	dev, ok := s.r.dev.(gfx.BufferReader)
	if !ok {
		t.Skip("storage readback")
	}
	s.r.dev = readableStorage{s.r.dev}
	s.looksDown(8)
	s.put(shapes.CubeMesh(), matte(.6), mgl32.Vec3{0, -.1, 0}, mgl32.Vec3{6, .1, 6})
	s.put(shapes.CubeMesh(), matte(.6), mgl32.Vec3{4.6, 1.2, 0}, mgl32.Vec3{.1, 1, 1})
	glass := gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1, Optics: gfx.MaterialOptics{SolidGlass: true}}
	s.put(shapes.CubeMesh(), glass, mgl32.Vec3{0, 1.6, 0}, mgl32.Vec3{.14, .01, .14})
	p := s.p
	p.Environment.Caustics.Photons = 16384
	p.Sun = gfx.DirectionalLight{}
	p.Lights = []gfx.Light{{Position: mgl32.Vec3{0, 4, 0}, Intensity: 16, Range: 60, Radius: -1, Color: mgl32.Vec3{1, 1, 1}, Shadows: true}}
	portal := gfx.Portal{Transform: mgl32.Translate3D(0, 1.2, 0).Mul4(mgl32.HomogRotate3DX(-math.Pi / 2)), Exit: mgl32.Translate3D(3, 1.2, 0).Mul4(mgl32.HomogRotate3DY(math.Pi / 2)), Size: mgl32.Vec2{1, 1}, Tint: mgl32.Vec3{.25, .5, 1}}
	read := func(doors ...gfx.Portal) (mgl32.Vec3, mgl32.Vec3) {
		t.Helper()
		p.Portals = doors
		s.focused(1)
		g := &s.r.views[0].caustics
		data := make([]byte, g.photons*causticPhotonWords*4)
		if err := dev.ReadBuffer(g.buf, 4*causticPhotonsAt, data); err != nil {
			t.Fatal(err)
		}
		var pos, flux mgl32.Vec3
		count := 0
		for j := uint32(0); j < g.photons; j++ {
			row := data[j*causticPhotonWords*4:]
			if binary.LittleEndian.Uint32(row[28:]) == 0 {
				continue
			}
			pos = pos.Add(readStreamVec(row))
			flux = flux.Add(readStreamVec(row[12:]))
			count++
		}
		pos = pos.Mul(1 / float32(max(1, count)))
		t.Logf("%d apertures, %d arrivals at %v total %v", len(doors), count, pos, flux)
		return pos, flux
	}
	base, white := read()
	at, light := read(portal)
	if base.Len() > .025 || at.Sub(mgl32.Vec3{4.5, 1.2, 0}).Len() > .025 {
		t.Fatal("misplaced beam")
	}
	for k, v := range white {
		if !(v > 0 && math.Abs(float64(light[k]/v-portal.Tint[k])) < .02) {
			t.Fatal("incorrect photon flux", white, light)
		}
	}
	trap := portal
	trap.Transform = mgl32.Translate3D(3.5, 1.2, 0).Mul4(mgl32.HomogRotate3DY(-math.Pi / 2))
	trap.Size = mgl32.Vec2{4, 4}
	if _, leak := read(portal, trap); leak.Len() > 0 {
		t.Fatal("cyclic beam leaked", leak)
	}
}
