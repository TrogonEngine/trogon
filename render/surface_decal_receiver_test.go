package render

import (
	"encoding/binary"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// decalFloor looks down at a floor of a material and returns a red decal of
// one metre at its middle.
func decalFloor(t *testing.T, cfg Config, d gfx.MaterialDesc) (*stage, gfx.Decal) {
	cfg.AntiAliasing, cfg.DisableRayTracing = AAOff, true
	s := newStage(t, 48, 48, cfg)
	d.Params.BaseColor, d.Params.Roughness = mgl32.Vec4{.1, .6, .1, 1}, 1
	mat, err := s.r.CreateMaterial(&d)
	if err != nil {
		t.Fatal(err)
	}
	white := mgl32.Vec4{1, 1, 1, 1}
	s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{2, 2, 2}}
	s.p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 5, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	s.p.Views[0].Clear = gfx.Color{B: 1, A: 1}
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(solid()), Material: mat, Color: white, Transform: mgl32.Translate3D(-4, -1, -4).Mul4(mgl32.Scale3D(8, 1, 8))}}
	return s, gfx.Decal{Transform: mgl32.HomogRotate3DX(-math.Pi / 2).Mul4(mgl32.Scale3D(1, 1, .2)), Color: white,
		Material: s.surface(gfx.MaterialParams{BaseColor: mgl32.Vec4{.9, 0, 0, 1}, Roughness: 1})}
}

func (s *stage) allSurfaceDecals() {
	s.t.Helper()
	if err := s.r.SetSurfaceDecals(func(gfx.Decal) bool { return true }); err != nil {
		s.t.Fatal(err)
	}
}

// A decal covers what the graph of its receiver paints, in each channel.
func TestSurfaceDecalOverGraphOutputs(t *testing.T) {
	outputs := gfx.SurfaceGraph{
		Nodes:   []gfx.PixelNode{{Op: "parameter", Value: .1}, {Op: "parameter", Value: .6}, {Op: "parameter", Value: 1}, {Op: "parameter"}},
		Outputs: map[string]int{"red": 1, "green": 2, "blue": 1, "roughness": 3, "metallic": 4, "glow.red": 4, "glow.green": 4, "glow.blue": 4},
	}
	for _, c := range []struct {
		name  string
		bits  DecalChannels
		paint gfx.MaterialParams
	}{
		{"colour", DecalBaseColor, gfx.MaterialParams{BaseColor: mgl32.Vec4{.9, 0, 0, 1}, Roughness: 1}},
		{"roughness", DecalRoughness, gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: .3}},
		{"metallic", DecalMetallic, gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: 1, Metallic: 1}},
		{"glow", DecalEmissive, gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: 1, Emissive: mgl32.Vec3{.5, 0, 0}}},
	} {
		var got [2][3]int
		for i, g := range []*gfx.SurfaceGraph{{}, &outputs} {
			s, decal := decalFloor(t, Config{}, gfx.MaterialDesc{Surface: g})
			decal.Material = s.surface(c.paint)
			s.allSurfaceDecals()
			if err := s.r.SetDecalChannels(func(gfx.Decal) DecalChannels { return c.bits }); err != nil {
				t.Fatal(err)
			}
			bare := s.draw().NRGBAAt(24, 24)
			s.p.Decals = []gfx.Decal{decal}
			px := s.draw().NRGBAAt(24, 24)
			if px == bare {
				t.Errorf("%s, graph %d: the decal does not show on %v", c.name, i, bare)
			}
			got[i] = [3]int{int(px.R), int(px.G), int(px.B)}
		}
		for k := range 3 {
			if d := got[0][k] - got[1][k]; d < -2 || d > 2 {
				t.Errorf("%s: %v over the outputs, %v over the same material without them", c.name, got[1], got[0])
				break
			}
		}
	}
}

// While the shader of the receivers is being built the decal is late, and
// the floor stays.
func TestSurfaceDecalFirstFrames(t *testing.T) {
	s, decal := decalFloor(t, Config{}, gfx.MaterialDesc{})
	s.allSurfaceDecals()
	floor := s.draw().NRGBAAt(4, 4)
	s.p.Decals = []gfx.Decal{decal}
	for i := 0; ; i++ {
		if err := s.r.Render(s.p); err != nil {
			t.Fatal(err)
		}
		if got := s.read().NRGBAAt(4, 4); got != floor {
			t.Fatalf("frame %d with a decal: the floor beside it is %v, was %v", i, got, floor)
		}
		if i == 0 && !s.r.lastIncomp {
			t.Fatal("the first frame claims to be complete")
		}
		if !s.r.lastIncomp {
			break
		}
		waitSettled(t, s.r.Pipelines())
	}
	if got := s.read().NRGBAAt(24, 24); got.R < floor.R {
		t.Fatalf("the decal is missing: %v", got)
	}
}

// A decal glows as before when another one with other maps joins it.
func TestSurfaceDecalSheetHDR(t *testing.T) {
	s, decal := decalFloor(t, Config{}, gfx.MaterialDesc{})
	texel := make([]byte, 0, 8)
	for _, v := range []float32{8, 8, 8, 1} {
		texel = binary.LittleEndian.AppendUint16(texel, halfBits(v))
	}
	tex, err := s.r.UploadTexture(&gfx.TextureData{Width: 1, Height: 1, Format: gfx.FormatRGBA16Float, Mips: [][]byte{texel}})
	if err != nil {
		t.Fatal(err)
	}
	glow := decal
	if glow.Material, err = s.r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{0, 0, 0, 1}, Roughness: 1, Emissive: mgl32.Vec3{.1, .1, .1}}, Textures: gfx.MaterialTextures{Emissive: tex}}); err != nil {
		t.Fatal(err)
	}
	s.allSurfaceDecals()
	s.p.Decals = []gfx.Decal{glow}
	alone := s.draw().NRGBAAt(24, 24)
	decal.Transform = mgl32.Translate3D(1.5, 0, 0).Mul4(decal.Transform)
	s.p.Decals = []gfx.Decal{glow, decal}
	if got := s.draw().NRGBAAt(24, 24); got != alone {
		t.Fatalf("%v beside another decal, %v alone", got, alone)
	}
}
