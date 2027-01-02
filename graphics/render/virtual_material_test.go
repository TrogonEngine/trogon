package render

import (
	"encoding/binary"
	"image"
	"math"
	"os"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/resources/virtualtexture"
)

// mappedWall faces the camera. Its second UV set is the first one mirrored
// and half as wide.
func mappedWall() *gfx.MeshData {
	m := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangentUV1Color, Indices: []uint32{0, 1, 2, 0, 2, 3}}
	for _, q := range [][2]float32{{0, 0}, {1, 0}, {1, 1}, {0, 1}} {
		m.Vertices = append(m.Vertices, 4*q[0]-2, 4*q[1]-2, -3, 0, 0, 1, q[0], 1-q[1], 1, 0, 0, 1, 1-.5*q[0], 1-q[1], 1, 1, 1, 1)
	}
	return m
}

func waves(w, h uint32, f gfx.TextureFormat, texel func(u, v float64) [4]float64) *gfx.TextureData {
	d := &gfx.TextureData{Width: w, Height: h, Format: f, Mips: [][]byte{make([]byte, 0, w*h*4)}}
	for y := range h {
		for x := range w {
			for _, c := range texel((float64(x)+.5)/float64(w), (float64(y)+.5)/float64(h)) {
				d.Mips[0] = append(d.Mips[0], byte(255*min(1, max(0, c))+.5))
			}
		}
	}
	return d
}

// Paged maps of any size and UV set must look like the whole maps, in the
// raster passes and to the rays, which see the first page.
func TestVulkanPagedMaterialMatchesWhole(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	wave := func(x float64) float64 { return .5 + .4*math.Sin(2*math.Pi*x) }
	colour := func(w, h uint32) *gfx.TextureData {
		return waves(w, h, gfx.FormatRGBA8UnormSRGB, func(u, v float64) [4]float64 { return [4]float64{wave(u), wave(v), wave(u + v), wave(u + .25)} })
	}
	normal := waves(48, 48, gfx.FormatRGBA8Unorm, func(u, v float64) [4]float64 {
		x, y := .5*math.Sin(2*math.Pi*u), .4*math.Cos(2*math.Pi*v)
		return [4]float64{.5 + .5*x, .5 + .5*y, .5 + .5*math.Sqrt(1-x*x-y*y), 1}
	})
	rough := waves(40, 24, gfx.FormatRGBA8Unorm, func(u, v float64) [4]float64 { return [4]float64{1, wave(u), wave(v + .3), 1} })
	white := mgl32.Vec4{1, 1, 1, 1}
	for _, tc := range []struct {
		name       string
		base       *gfx.TextureData
		normal, mr *gfx.TextureData
		uv1        gfx.TextureSet
		mask       bool
		graph      *gfx.SurfaceGraph
	}{
		{name: "rectangle", base: colour(128, 64)},
		{name: "odd size", base: colour(100, 72)},
		{name: "mask", base: colour(128, 128), mask: true},
		{name: "graph", base: colour(128, 128), mr: rough, mask: true, graph: &gfx.SurfaceGraph{Nodes: []gfx.PixelNode{{Op: "base_g"}, {Op: "roughness_map"}, {Op: "multiply", Inputs: []int{1, 2}}}, Outputs: map[string]int{"green": 3}}},
		{name: "roughness alone", base: colour(128, 128), mr: rough},
		{name: "small maps", base: colour(128, 128), normal: normal, mr: rough},
		{name: "normal on UV1", base: colour(128, 128), normal: normal, mr: rough, uv1: gfx.TexNormal},
		{name: "roughness on UV1", base: colour(128, 128), normal: normal, mr: rough, uv1: gfx.TexMetallicRoughness},
		{name: "colour on UV1", base: colour(128, 64), normal: normal, mr: rough, uv1: gfx.TexBaseColor, mask: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newStage(t, 96, 96, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
			s.p.Views[0].Proj = gfx.PerspectiveReverseZ(math.Pi/3, 1, .1)
			s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{-.3, -.4, -1}, Color: mgl32.Vec3{2, 2, 2}, Ambient: .3}
			d := gfx.MaterialDesc{Surface: tc.graph, Params: gfx.MaterialParams{BaseColor: white, Roughness: 1, Metallic: 1, AlphaCutoff: .5}, Textures: gfx.MaterialTextures{UV1: tc.uv1}}
			if tc.mr == nil {
				d.Params.Metallic = 0
			}
			if tc.mask {
				d.Alpha = gfx.AlphaMask
			}
			whole := d
			for _, m := range []struct {
				id  *gfx.TextureID
				tex *gfx.TextureData
			}{{&whole.Textures.BaseColor, tc.base}, {&whole.Textures.Normal, tc.normal}, {&whole.Textures.MetallicRoughness, tc.mr}} {
				if m.tex == nil {
					continue
				}
				id, err := s.r.UploadTexture(m.tex)
				if err != nil {
					t.Fatal(err)
				}
				*m.id = id
			}
			id, err := s.r.CreateMaterial(&whole)
			if err != nil {
				t.Fatal(err)
			}
			c, err := virtualtexture.FromMaterial(tc.base, tc.normal, tc.mr, 32, 6, true)
			if err != nil {
				t.Fatal(err)
			}
			b, err := c.BindPBR(s.r, d)
			if err != nil {
				t.Fatal(err)
			}
			defer b.Close()
			extent := virtualtexture.Extent(tc.base.Width, tc.base.Height, 32)
			if st, err := c.UpdatePyramid([]image.Rectangle{image.Rect(0, 0, extent, extent)}, 0, 100); err != nil || st.Pending != 0 {
				t.Fatal(st, err)
			}
			if err := b.Sync(); err != nil {
				t.Fatal(err)
			}
			s.p.Instances = []gfx.Instance{{Mesh: s.mesh(mappedWall()), Transform: mgl32.Ident4(), Color: white}}
			show := func(id gfx.MaterialID) ([]mgl32.Vec3, []ReferencePixel) {
				s.p.Instances[0].Material = id
				s.p.Frame++
				s.finish()
				light := s.hdr()
				s.p.Frame++
				frame, err := s.r.TraceReference(t.Context(), s.p, ReferenceSettings{Centred: true, Samples: 1, Bounces: 1})
				if err != nil {
					t.Fatal(err)
				}
				return light, frame.Pixels
			}
			want, wantRays := show(id)
			got, gotRays := show(b.Material())
			sum, total, wrong, covered := 0.0, 0.0, 0, 0
			ray, rays, missed := 0.0, 0, 0
			for i := range want {
				sum += float64(got[i].Sub(want[i]).Len())
				total += float64(want[i].Len())
				if want[i].Len() > .05 {
					covered++
				}
				if got[i].Sub(want[i]).Len() > .1+.15*want[i].Len() {
					wrong++
				}
				a, b := &gotRays[i], &wantRays[i]
				if a.Object != b.Object {
					missed++
				} else if b.Object != 0 {
					rays++
					ray += float64(a.Albedo.Sub(b.Albedo).Len()) + math.Abs(float64(a.Roughness-b.Roughness))
				}
			}
			t.Logf("raster error %.4f of %.4f, %d wrong pixels of %d; ray error %.4f over %d, %d on the other side of the cutout", sum/total, total/float64(len(want)), wrong, covered, ray/float64(max(1, rays)), rays, missed)
			if covered < 1000 || rays < 1000 {
				t.Fatal("the wall is not in view")
			}
			if sum/total > .03 || wrong > len(want)/50 {
				t.Error("the paged material looks different")
			}
			if ray/float64(rays) > .06 || missed > len(want)/20 {
				t.Error("rays see a different material")
			}
		})
	}
}

// One picture reports the tiles of both UV sets.
func TestVulkanTileFeedbackDetailUV(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	s := newStage(t, 128, 128, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	flat := func(w uint32, f gfx.TextureFormat) *gfx.TextureData {
		return waves(w, w, f, func(_, _ float64) [4]float64 { return [4]float64{.5, .5, 1, 1} })
	}
	c, err := virtualtexture.FromMaterial(flat(128, gfx.FormatRGBA8UnormSRGB), nil, flat(32, gfx.FormatRGBA8Unorm), 16, 4, true)
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.BindPBR(s.r, gfx.MaterialDesc{Alpha: gfx.AlphaMask, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: 1}, Textures: gfx.MaterialTextures{UV1: gfx.TexMetallicRoughness}})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	f, err := s.r.NewTileFeedback(b.Material(), 8)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	m := &gfx.MeshData{Format: gfx.MeshPosNormalUVTangentUV1Color, Indices: []uint32{0, 1, 2, 0, 2, 3}}
	for _, q := range [][2]float32{{0, 0}, {1, 0}, {1, 1}, {0, 1}} {
		// The first set stays in tile 0,0 and the second in tile 7,7.
		m.Vertices = append(m.Vertices, 4*q[0]-2, 4*q[1]-2, -3, 0, 0, 1, .01+.1*q[0], .01+.1*q[1], 1, 0, 0, 1, .89+.1*q[0], .89+.1*q[1], 1, 1, 1, 1)
	}
	s.p.Instances = []gfx.Instance{{Mesh: s.mesh(m), Material: b.Material(), Transform: mgl32.Ident4(), Color: mgl32.Vec4{1, 1, 1, 1}}}
	s.p.Frame++
	s.finish()
	for end := time.Now().Add(4 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		pages, fresh, err := f.Poll(nil)
		if err != nil {
			t.Fatal(err)
		}
		if !fresh {
			continue
		}
		first, second := false, false
		for _, p := range pages {
			first = first || p == virtualtexture.Page{}
			second = second || p == virtualtexture.Page{X: 7, Y: 7}
		}
		if len(pages) != 2 || !first || !second {
			t.Fatal("requested", pages)
		}
		return
	}
	t.Fatal("no answer")
}

// Rays and indirect light must read the first page, not the atlas around it.
func TestPagedMaterialFirstPage(t *testing.T) {
	r, dev := newRenderer(t, null.Config{Features: gfx.FeatureBindlessTextures}, Config{MaterialTextures: 64, DynamicGI: GIConfig{Enabled: true}})
	defer closeAll(t, r, dev)
	base := waves(64, 64, gfx.FormatRGBA8UnormSRGB, func(u, _ float64) [4]float64 {
		if u < .5 {
			return [4]float64{1, 0, 0, .25}
		}
		return [4]float64{0, 1, 0, .75}
	})
	rough := waves(16, 16, gfx.FormatRGBA8Unorm, func(_, _ float64) [4]float64 { return [4]float64{1, .2, .8, 1} })
	c, err := virtualtexture.FromMaterial(base, nil, rough, 16, 3, false)
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.BindPBR(r, gfx.MaterialDesc{Alpha: gfx.AlphaMask, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: 1, Metallic: 1}, Textures: gfx.MaterialTextures{UV1: gfx.TexMetallicRoughness}})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	m, ok := r.material(b.Material())
	if !ok || !m.clampBase || !m.virtualDetail || m.lit.Features&litBasic != 0 || m.table != 0 {
		t.Fatalf("wrong material: %+v", m)
	}
	if a := m.rootAlpha; a == nil || a.width != 16 || a.height != 16 || a.pixels[0] != 64 || a.pixels[15] != 191 || a.pixels[255] != 191 {
		t.Fatalf("wrong cutout for rays: %+v", a)
	}
	gi := r.autoGI.src.Materials[b.Material()]
	if gi == nil || gi.Textures.UV1 != gfx.TexMetallicRoughness {
		t.Fatalf("wrong material for indirect light: %+v", gi)
	}
	color, metal := r.autoGI.src.Textures[gi.Textures.BaseColor], r.autoGI.src.Textures[gi.Textures.MetallicRoughness]
	if color == nil || color.Width != 16 || color.Mips[0][0] != 255 || color.Mips[0][4*15+1] != 255 {
		t.Fatalf("wrong colour for indirect light: %+v", color)
	}
	if metal == nil || metal.Width != 16 || metal.Mips[0][1] != 51 || metal.Mips[0][2] != 204 {
		t.Fatalf("wrong metal for indirect light: %+v", metal)
	}

	key := coverageKey{texture: m.maps.BaseColorTex, rootAlpha: m.rootAlpha, detail: true, clampBase: true, threshold: .5}
	cov := rayCoverage{active: map[coverageKey]uint32{key: 0}, keys: []coverageKey{key}}
	if !cov.pack(r.rt.alpha, 1<<20) {
		t.Fatal("cutout does not fit")
	}
	head := cov.data[4*cov.active[key]:]
	word := func(i int) uint32 { return binary.LittleEndian.Uint32(head[4*i:]) }
	if word(3) != 16 || word(4) != 16 || word(6)&(1<<10) == 0 || word(6)&(1<<31) == 0 || cov.data[4*word(2)] != 64 {
		t.Fatalf("wrong header: %v", head[:48])
	}

	for _, d := range []gfx.MaterialDesc{
		{VirtualTile: 16},
		{VirtualTile: 16, Alpha: gfx.AlphaBlend, Textures: gfx.MaterialTextures{BaseColor: m.maps.BaseColorTex, MetallicRoughness: m.maps.BaseColorTex}},
		{Shader: virtualtexture.Shader},
	} {
		if _, err := r.CreateMaterial(&d); err == nil {
			t.Errorf("accepted %+v", d)
		}
	}
}
