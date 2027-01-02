package film

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestCryptomatte(t *testing.T) {
	// Published identifier vectors, including a UTF-8 name.
	if matteHash("torus") != 4053562365 || matteHash("равнина") != 2518896926 || matteID(0) != 1<<23 || matteID(0xff800000) != 0xff000000 {
		t.Fatal("hash or exponent")
	}
	f := &render.ReferenceFrame{Width: 1, Height: 1, Pixels: make([]render.ReferencePixel, 1), Instances: []gfx.Instance{{Material: 7}, {Material: 5}, {Material: 7}}, Coverage: [][]render.ReferenceCoverage{{{Object: 2, Weight: .375}, {Object: 1, Weight: .25}, {Object: 3, Weight: .25}}}}
	var buf bytes.Buffer
	if err := EXR(&buf, f); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(buf.Bytes(), []byte(fmt.Sprintf("\"material_7\":\"%08x\"", matteHash("material_7")))) || !bytes.Contains(buf.Bytes(), []byte("uint32_to_float32")) {
		t.Fatal("manifest")
	}
	c := readChannels(t, buf.Bytes(), 1, 1)
	if c["CryptoObject00.G"][0] != .375 || c["CryptoObject01.G"][0] != .25 || c["CryptoMaterial00.G"][0] != .5 || math.Float32bits(c["CryptoMaterial00.R"][0]) != matteID(matteHash("material_7")) || c["CryptoMaterial00.A"][0] != .375 {
		t.Fatal("ranking", c)
	}
	f.Coverage[0][0].Object = 4
	if EXR(&buf, f) == nil {
		t.Fatal("out of range instance")
	}
}

// TestCryptomatteManifest uses names whose hash is no ordinary float. The
// manifest has the identifier of the pixels for them, not the plain hash.
func TestCryptomatteManifest(t *testing.T) {
	f := &render.ReferenceFrame{Width: 1, Height: 1, Pixels: make([]render.ReferencePixel, 1), Instances: []gfx.Instance{{MotionID: 108, Material: 75}, {MotionID: 381, Material: 294}}, Coverage: [][]render.ReferenceCoverage{{{Object: 1, Weight: .5}, {Object: 2, Weight: .25}}}}
	var buf bytes.Buffer
	if err := EXR(&buf, f); err != nil {
		t.Fatal(err)
	}
	c := readChannels(t, buf.Bytes(), 1, 1)
	for channel, name := range map[string]string{"CryptoObject00.R": "motion_108", "CryptoObject00.B": "motion_381", "CryptoMaterial00.R": "material_75", "CryptoMaterial00.B": "material_294"} {
		id := math.Float32bits(c[channel][0])
		if id == matteHash(name) {
			t.Errorf("the hash of %s needs no change: pick another name", name)
		}
		if entry := fmt.Sprintf("%q:\"%08x\"", name, id); !bytes.Contains(buf.Bytes(), []byte(entry)) {
			t.Errorf("the manifest lacks %s", entry)
		}
	}
}

func TestVulkanFilmLayers(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	s, p := scene()
	s.Lens.Shutter = 1.0 / 24
	s.Tracks = s.Tracks[:3]
	s.Tracks[2].Keys = []Key{{0, mgl32.Vec4{-.75, 0, -4}, false}, {1, mgl32.Vec4{.75, 0, -4}, false}}
	p.GPUEmitters = nil
	dev, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendVulkan, NoFallback: true})
	if err != nil {
		t.Fatal(err)
	}
	defer dev.Close()
	r, err := render.New(dev, render.Config{NoBackgroundPrewarm: true, HardwareRayQueries: true, ShadowSize: 128, ProbeSize: 16, AntiAliasing: render.AAOff})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	mesh, err := r.CreateMesh(shapes.CubeMesh())
	if err != nil {
		t.Fatal(err)
	}
	white := mgl32.Vec4{1, 1, 1, 1}
	create := func(key byte) gfx.MaterialID {
		id, err := r.CreateMaterial(&gfx.MaterialDesc{AssetID: [16]byte{key}, Label: "Paint", Params: gfx.MaterialParams{BaseColor: white, Roughness: .6, Emissive: mgl32.Vec3{float32(key), .25, .5}}})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	p.Instances[0].Material = create(1)
	mat := create(2)
	p.Instances[0].Mesh = mesh
	p.Instances[0].Color = white
	p.Instances = append(p.Instances, gfx.Instance{MotionID: 2, Mesh: mesh, Material: mat, Color: white, Transform: mgl32.Translate3D(0, 0, -6).Mul4(mgl32.Scale3D(3, 2, 1))})
	p.Lights = nil
	job := Job{SceneKey: "film layers", SeparatePasses: true, Samples: 16, Bounces: 2, Subframes: 4, Mattes: true, Adaptive: .05, DenoisePasses: 2, Readout: .0002, BandRows: 24, CompressEXR: true}
	for j, name := range []string{"Key", "Fill", "Rim"} {
		var color mgl32.Vec3
		color[j] = 1
		p.Lights = append(p.Lights, gfx.Light{Position: mgl32.Vec3{float32(j) - 1, 1, -1}, Intensity: 10, Range: 12, Color: color})
		job.LightGroups = append(job.LightGroups, render.ReferenceLightGroup{Name: name, Lights: []int{j}})
	}
	dir := t.TempDir()
	if err := s.Run(t.Context(), r, p, dir, job); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "00000000.exr"))
	if err != nil {
		t.Fatal(err)
	}
	c := readChannels(t, data, 64, 48)
	var total [3]float32
	var residual, passError, maxMesh float32
	mixed := 0
	for i := range 64 * 48 {
		for k, ch := range []string{"R", "G", "B"} {
			var combined float32
			for _, name := range []string{"Direct", "Indirect", "LampEmission", "MeshEmission", "Environment", "Scattering", "PhotonGather"} {
				combined += c[name+"."+ch][i]
			}
			passError = max(passError, float32(math.Abs(float64(c["Raw."+ch][i]-combined))))
			maxMesh = max(maxMesh, c["MeshEmission."+ch][i])
			sum := c["Light.Other."+ch][i]
			for g, name := range []string{"Key", "Fill", "Rim"} {
				v := c["Light."+name+"."+ch][i]
				if k != g && v != 0 {
					t.Fatalf("group %s picked up %s %g", name, ch, v)
				}
				total[g] += v
				sum += v
			}
			residual = max(residual, float32(math.Abs(float64(c["Raw."+ch][i]-sum))))
		}
		a, b := c["CryptoObject00.G"][i], c["CryptoObject00.A"][i]
		if b > .05 {
			mixed++
			if a < b || a+b > 1.0001 || c["CryptoMaterial00.G"][i] != a || c["CryptoMaterial00.A"][i] != b {
				t.Fatalf("bad shared edge %d %g %g", i, a, b)
			}
			for _, ch := range []string{"R", "B"} {
				id := math.Float32bits(c["CryptoObject00."+ch][i])
				if id != matteID(matteHash("motion_1")) && id != matteID(matteHash("motion_2")) {
					t.Fatal("unrecognised object")
				}
			}
		}
	}
	t.Logf("seven passes max residual %g, peak mesh %g", passError, maxMesh)
	if !(passError < 2e-5 && maxMesh > .9) {
		t.Fatal("invalid light decomposition")
	}
	t.Logf("light sums %v, max residual %g, mixed pixels %d", total, residual, mixed)
	if min(total[0], total[1], total[2]) <= 1 || !(residual < 1e-5) || mixed < 32 {
		t.Fatal("film layers")
	}
	// Rebuild both identically named materials in reverse order.
	for i := range p.Instances {
		if err := r.DestroyMaterial(p.Instances[i].Material); err != nil {
			t.Fatal(err)
		}
	}
	p.Instances[1].Material = create(2)
	p.Instances[0].Material = create(1)
	dir = t.TempDir()
	if err := s.Run(t.Context(), r, p, dir, job); err != nil {
		t.Fatal(err)
	}
	reloaded, err := os.ReadFile(filepath.Join(dir, "00000000.exr"))
	if err != nil {
		t.Fatal(err)
	}
	again := readChannels(t, reloaded, 64, 48)
	for _, ch := range []string{"R", "G", "B", "A"} {
		name := "CryptoMaterial00." + ch
		if !slices.Equal(c[name], again[name]) {
			t.Fatalf("%s changed on reload", name)
		}
	}
	for _, key := range []string{"01000000-0000-0000-0000-000000000000", "02000000-0000-0000-0000-000000000000"} {
		if !bytes.Contains(reloaded, []byte(fmt.Sprintf("%q:\"Paint\"", key))) || !slices.Contains(again["CryptoMaterial00.R"], math.Float32frombits(matteID(matteHash(key)))) {
			t.Fatalf("missing matte %q", key)
		}
	}
	deep := Job{SceneKey: "deep", Samples: 4, Bounces: 2, Subframes: 2, Readout: .0002, BandRows: 24, DeepSamples: 4, CheckpointRows: 16}
	d := t.TempDir()
	if err := s.Run(t.Context(), r, p, d, deep); err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(filepath.Join(d, "00000000.exr"))
	if err != nil || len(file) < 8 || le.Uint32(file[4:]) != 0x802 || !bytes.Contains(file, []byte("deepscanline")) {
		t.Fatal("deep sequence", err)
	}
}
