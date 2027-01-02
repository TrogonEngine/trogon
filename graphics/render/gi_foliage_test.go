package render

import (
	"encoding/binary"
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
)

func giLeafSheet(n int) *gfx.MeshData {
	mesh := giFloor(n)
	old := mesh.Vertices
	mesh.Vertices = nil
	mesh.Format = gfx.MeshPosNormalUVTangent
	for j := 0; j < len(old); j += 6 {
		u, v := old[j], old[j+2]
		mesh.Vertices = append(mesh.Vertices, 4*u-2, 4*v, 0, 0, 0, 1, u, v, 1, 0, 0, 1)
	}
	return mesh
}

func TestGIWindCharts(t *testing.T) {
	m := giLeafSheet(36)
	if proxy := clusterGIChart(m, true); proxy == m || len(proxy.Indices) > len(m.Indices)/2 {
		t.Fatalf("reduction %d -> %d", len(m.Indices), len(proxy.Indices))
	}
	m.Vertices[12+6] = .9
	if clusterGIChart(m, true) != m {
		t.Fatal("simplified a folded UV chart")
	}
}

func TestVulkanGIWindCharts(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	cfg := GIConfig{Enabled: true, Rays: 1024, Bounces: 1, Sweeps: 1, ProbeBudget: 1}
	s, d := newParityStage(t, 48, 48, Config{DynamicGI: cfg, AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true})
	r, p := s.r, s.p
	mid := s.mesh(giLeafSheet(36))
	pixels := make([]byte, 4*4*4)
	for j := range 16 {
		if (j+j/4)%2 == 0 {
			pixels[4*j+3] = 255
		}
	}
	tex, err := r.UploadTexture(&gfx.TextureData{Width: 4, Height: 4, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{pixels}})
	if err != nil {
		t.Fatal(err)
	}
	mat := defaultMaterialDesc()
	mat.Alpha = gfx.AlphaMask
	mat.DoubleSided = true
	mat.Params.AlphaCutoff = .5
	mat.Wind = gfx.WindBend{Sway: .04, Bend: .12, Flutter: .01}
	mat.Textures.BaseColor = tex
	id, err := r.CreateMaterial(&mat)
	if err != nil {
		t.Fatal(err)
	}
	p.Instances = []gfx.Instance{{Mesh: mid, Material: id, Transform: mgl32.Translate3D(0, -2, -1), Color: mgl32.Vec4{1, 1, 1, 1}}}
	white := mgl32.Vec3{1, 1, 1}
	p.Environment.Sky = weather.Sky{Horizon: white, Zenith: white, Ground: white}
	p.Environment.Wind = weather.Wind{Velocity: mgl32.Vec2{3, .5}, Gust: .12}
	p.Environment.Irradiance = &gfx.IrradianceVolume{Res: [3]int{1, 1, 1}, SH: make([][4][3]float32, 1)}
	var full [3]float32
	for _, reduced := range []bool{false, true} {
		cfg.AutoProxies = reduced
		if err := r.SetDynamicGI(cfg); err != nil {
			t.Fatal(err)
		}
		for j := range full {
			p.Frame++
			p.Environment.Wind.Seconds = float32(j) * .73
			if err := r.Render(p); err != nil {
				t.Fatal(err)
			}
			var raw [4]byte
			if err := d.ReadBuffer(r.gi.buf, 0, raw[:]); err != nil {
				t.Fatal(err)
			}
			dc := math.Float32frombits(binary.LittleEndian.Uint32(raw[:]))
			st := r.GIWork()
			t.Logf("proxy %v time %g DC %.4f saved %d", reduced, p.Environment.Wind.Seconds, dc, st.TrianglesSaved)
			if !(dc > 2.3 && dc < 3.5) {
				t.Fatal("lost alpha coverage", dc)
			}
			if !reduced {
				full[j] = dc
				continue
			}
			if st.TrianglesSaved < 1296 || abs32(full[j]-dc) > .12 {
				t.Fatal("poor retention", st, dc, full[j])
			}
		}
	}
}
