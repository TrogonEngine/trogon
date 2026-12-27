package render

import (
	"context"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/testscene"
)

func TestReferencePhotonGrid(t *testing.T) {
	for _, bad := range []ReferenceCaustics{{Photons: 1}, {Photons: 257}, {Photons: 1 << 21}, {Radius: -1}, {Radius: float32(math.NaN())}, {Radius: float32(math.Inf(1))}} {
		if bad.validate() == nil {
			t.Fatal("accepted invalid caustics", bad)
		}
	}
	g := causticTargets{photons: 256, pairs: 1, head: make([]byte, causticPhotonsAt*4)}
	putU32(g.head[(causticPairsAt+2)*4:], 7)
	putU32(g.head[(causticPairsAt+3)*4:], 19)
	rec := make([]byte, 256*32)
	keys := map[uint32]bool{}
	for i := range uint32(128) {
		x, y, z := i>>4&1, i>>5&1, i>>6&1
		k := photonBucket(x-1, y-1, z-1, i&15, 16, 255)
		if keys[k] {
			t.Fatal("neighbours or bands alias", k)
		}
		keys[k] = true
		p := rec[32*i:]
		putFloats(p, []float32{float32(x) - .5, float32(y) - .5, float32(z) - .5})
		putU32(p[28:], i+1)
	}
	c := ReferenceSettings{Caustics: ReferenceCaustics{Photons: 256, Radius: .5}, Spectral: true}
	data, err := g.photonGrid(t.Context(), rec, c, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	word := func(i uint32) uint32 { return binary.LittleEndian.Uint32(data[i*4:]) }
	if len(data) != 4*(6+257+128*8) || word(4) != 7 || word(5) != 19 {
		t.Fatal("packing", len(data))
	}
	for i := range uint32(128) {
		k := photonBucket((i>>4&1)-1, (i>>5&1)-1, (i>>6&1)-1, i&15, 16, 255)
		if word(7+k)-word(6+k) != 8 || word(word(6+k)+7) != i+1 {
			t.Fatal("lost photon", i)
		}
	}
	if _, err := g.photonGrid(t.Context(), rec, c, uint64(len(data)-1)); !errors.Is(err, gfx.ErrUnsupported) {
		t.Fatal("size limit", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := g.photonGrid(ctx, rec, c, 1<<20); !errors.Is(err, context.Canceled) {
		t.Fatal("cancel", err)
	}
}

func referenceCausticStage(t *testing.T) *stage {
	t.Helper()
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	s := causticStage(t, 128, 128, Config{HardwareRayQueries: true})
	s.looksDown(6)
	s.put(testscene.CubeMesh(), matte(.8), mgl32.Vec3{0, -.1, 0}, mgl32.Vec3{6, .1, 6})
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{-.8, -.6, 0}, Color: mgl32.Vec3{1, 1, 1}, Shadows: true, Angle: -1}
	return s
}

func captureCaustics(t *testing.T, s *stage, c ReferenceSettings) *ReferenceFrame {
	t.Helper()
	s.p.Frame++
	f, err := s.r.TraceReference(t.Context(), s.p, c)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestReferenceCausticFocus(t *testing.T) {
	s := referenceCausticStage(t)
	glass := gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1.5, Optics: gfx.MaterialOptics{SolidGlass: true, AbbeNumber: 12}}
	s.put(testscene.SphereMesh(48, 96), glass, mgl32.Vec3{1.4, .95, 0}, mgl32.Vec3{.8, .8, .8})
	c := ReferenceSettings{Samples: 1, Bounces: 1, Centred: true, Seed: 37, ResetHistory: true}
	straight := captureCaustics(t, s, c)
	c.Caustics = ReferenceCaustics{Photons: 1 << 17, Radius: .075}
	rgb := captureCaustics(t, s, c)
	c.SeparatePasses = true
	again := captureCaustics(t, s, c)
	c.Spectral = true
	c.Samples = 16
	split := captureCaustics(t, s, c)
	var total, disp mgl32.Vec3
	peak, where, coloured := float32(0), mgl32.Vec3{}, 0
	for i, p := range rgb.Pixels {
		if p.Indirect != again.Passes[i].PhotonGather {
			t.Fatalf("gather %v vs raw %v", again.Passes[i], p.Indirect)
		}
		if p.Indirect != again.Pixels[i].Indirect {
			t.Fatal("photon map changed on repeat", i)
		}
		if p.Depth != straight.Pixels[i].Depth || p.Object != straight.Pixels[i].Object {
			t.Fatal("guide changed", i)
		}
		q := split.Pixels[i]
		if !finite(q.Indirect[:]...) || !finite(p.Indirect[:]...) {
			t.Fatal("non-finite light", i)
		}
		if p.Indirect[1] > peak {
			peak, where = p.Indirect[1], p.Position
		}
		total = total.Add(p.Indirect)
		disp = disp.Add(q.Indirect)
		if q.Indirect[1] > .01 && mgl32.Abs(q.Indirect[0]-q.Indirect[2]) > .2*q.Indirect[1] {
			coloured++
		}
	}
	plain := straight.Pixels[s.floorPixel(-1.5, 0)].Direct[1]
	t.Log("native", s.r.HardwareRayQueriesActive(), "peak", peak, "at", where, "floor", plain, "total", total, "spectral", disp, "coloured", coloured)
	// The beam axis intersects the ground at x = 1.4 - 0.95 * 4/3.
	if plain <= 0 || peak < plain*6 || where.Sub(mgl32.Vec3{.13333, 0, 0}).Len() > .15 || coloured < 5 {
		t.Fatal("missing or displaced spectral focus")
	}
	for k := range 3 {
		if math.Abs(float64(disp[k]/total[k]-1)) > .12 {
			t.Fatal("dispersion changed the energy")
		}
	}
}

func TestReferenceCausticEnergy(t *testing.T) {
	s := referenceCausticStage(t)
	// A plate with n=1 should redirect the straight shadow term into
	// the photon map without altering total flux.
	glass := gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1, Optics: gfx.MaterialOptics{SolidGlass: true}}
	s.put(testscene.CubeMesh(), glass, mgl32.Vec3{1.6, 1.2, 0}, mgl32.Vec3{.5, .06, .6})
	check := func(scene bool) {
		t.Helper()
		c := ReferenceSettings{Samples: 1, Bounces: 1, Centred: true, Seed: 83, Scene: scene}
		off := captureCaustics(t, s, c)
		c.Caustics = ReferenceCaustics{Photons: 1 << 16, Radius: .08}
		on := captureCaustics(t, s, c)
		var shadow, added float64
		for i, p := range on.Pixels {
			shadow += float64(off.Pixels[i].Direct[1] - p.Direct[1])
			added += float64(p.Indirect[1])
		}
		t.Log("scene", scene, "sun", s.p.Sun.Color, "straight removed", shadow, "photons", added, "ratio", added/shadow)
		if !(shadow > 0 && math.Abs(added/shadow-1) < .06) {
			t.Fatal("lost or duplicated light")
		}
	}
	check(false)
	check(true)
	// A second plate farther up the same beam sees the same sunlight.
	// Only the first interaction along a photon path may launch it.
	s.put(testscene.CubeMesh(), glass, mgl32.Vec3{3.2, 2.4, 0}, mgl32.Vec3{.5, .06, .6})
	check(false)
	s.p.Instances = s.p.Instances[:2]
	// The moon shares the same direction but has no photons of its own.
	// Its straight transmission must be left in the direct channel.
	s.p.Moon = s.p.Sun
	check(false)
	s.p.Moon = gfx.DirectionalLight{}
	s.p.Sun = gfx.DirectionalLight{}
	s.p.Lights = []gfx.Light{{Color: mgl32.Vec3{1, 1, 1}, Position: mgl32.Vec3{4, 3, 0}, Range: 40, Intensity: 20, Radius: .001, Shadows: true}}
	check(false)
	check(true)
}

// The window is on the camera path only. Sunlight goes through the
// elevated plate and lands on two adjacent floor tiles, one shaded.
func TestReferenceCausticWindow(t *testing.T) {
	s := referenceCausticStage(t)
	s.p.Instances = nil
	s.put(testscene.QuadMesh(), matte(.8), mgl32.Vec3{0, 0, -3}, mgl32.Vec3{6, 1, 3})
	s.put(testscene.QuadMesh(), matte(.8), mgl32.Vec3{0, 0, 3}, mgl32.Vec3{6, 1, 3})
	plate := gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1, Optics: gfx.MaterialOptics{SolidGlass: true}}
	s.put(testscene.CubeMesh(), plate, mgl32.Vec3{1.6, 1.2, 0}, mgl32.Vec3{.5, .06, .6})
	s.put(testscene.CubeMesh(), matte(.1), mgl32.Vec3{3.2, 2.4, 1}, mgl32.Vec3{1, .03, 1})
	s.put(testscene.QuadMesh(), gfx.MaterialParams{BaseColor: mgl32.Vec4{.5, 1, .25, 1}, GlassIOR: 1}, mgl32.Vec3{0, 2.3, 0}, mgl32.Vec3{.6, 1, .6})
	c := ReferenceSettings{Samples: 16, Bounces: 2, Centred: true, Seed: 101, Caustics: ReferenceCaustics{Photons: 1 << 16, Radius: .15}}
	f := captureCaustics(t, s, c)
	lit := f.Pixels[s.floorPixel(0, -.02)]
	dark := f.Pixels[s.floorPixel(0, .02)]
	t.Log("through window", lit.Indirect, "shaded neighbour", dark.Indirect)
	if lit.Object == dark.Object || dark.Indirect.LenSqr() != 0 || lit.Indirect[1] < .04 || lit.Indirect.Mul(1/lit.Indirect[1]).Sub(mgl32.Vec3{.5, 1, .25}).Len() > .002 {
		t.Fatal("receiver isolation or window tint")
	}
	// No eligible lights should leave exactly the original image.
	s.p.Sun = gfx.DirectionalLight{}
	s.p.Lights = []gfx.Light{{Position: mgl32.Vec3{4, 3, 0}, Color: mgl32.Vec3{1, 1, 1}, Range: 30, Intensity: 4}}
	on := captureCaustics(t, s, c)
	c.Caustics = ReferenceCaustics{}
	off := captureCaustics(t, s, c)
	for i, a := range on.Pixels {
		if a.Beauty() != off.Pixels[i].Beauty() {
			t.Fatal("unshadowed source changed", i)
		}
	}
}

func TestReferenceCausticSecondaryNoise(t *testing.T) {
	s := referenceCausticStage(t)
	white := mgl32.Vec4{1, 1, 1, 1}
	plate := gfx.MaterialParams{BaseColor: white, GlassIOR: 1, Optics: gfx.MaterialOptics{SolidGlass: true}}
	s.put(testscene.CubeMesh(), plate, mgl32.Vec3{1.6, 1.2, 0}, mgl32.Vec3{.55, .06, .65})
	for _, view := range []string{"direct", "window", "mirror"} {
		bounces := 1
		s.p.Instances = s.p.Instances[:2]
		switch view {
		case "window":
			s.put(testscene.QuadMesh(), gfx.MaterialParams{BaseColor: white, GlassIOR: 1}, mgl32.Vec3{0, 2.3, 0}, mgl32.Vec3{.8, 1, .8})
			bounces = 2
		case "mirror":
			s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 1, 0}, mgl32.Vec3{0, 3.5, 0}, mgl32.Vec3{0, 0, -1})
			s.put(testscene.QuadMesh(), gfx.MaterialParams{BaseColor: white, Metallic: 1}, mgl32.Vec3{0, 3.5, 0}, mgl32.Vec3{.65, 1, .65})
			bounces = 2
		}
		c := ReferenceSettings{Samples: 4, Bounces: bounces, Centred: true, Seed: 71, ResetHistory: true, Caustics: ReferenceCaustics{Photons: 1 << 17, Radius: .115}}
		ref := captureCaustics(t, s, c)
		for _, photons := range []uint32{512, 2048, 8192} {
			seeds := []uint32{71}
			if photons == 512 && view == "direct" {
				seeds = append(seeds, 17, 39, 103, 241)
			}
			for _, seed := range seeds {
				c.Seed = seed
				c.Caustics.Photons = photons
				c.DenoisePasses = 1
				test := captureCaustics(t, s, c)
				c.DenoisePasses = 0
				raw := captureCaustics(t, s, c)
				var before, after, energy, filtered float64
				for i, p := range test.Pixels {
					if p.Beauty() != raw.Pixels[i].Beauty() {
						t.Fatal("raw samples changed", view, i)
					}
					energy += float64(p.Beauty()[0])
					filtered += float64(test.Denoised[i][0])
					if x, y := i%128-64, i/128-64; x >= -7 && x < 7 && y >= -8 && y < 8 {
						b := ref.Pixels[i].Beauty()
						before += float64(p.Beauty().Sub(b).LenSqr())
						after += float64(test.Denoised[i].Sub(b).LenSqr())
					}
				}
				t.Logf("%s %d photons seed %d RMS ratio %.5f energy %.6f", view, photons, seed, math.Sqrt(after/before), filtered/energy)
				if !(after < .25*before && math.Abs(filtered/energy-1) < .0001) {
					t.Error(view, photons, before, after, energy, filtered)
				}
			}
		}
	}
}
