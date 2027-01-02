package render

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestNeuralQuad(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	const side = 512
	s := newStage(t, side, side, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	r, p := s.r, s.p
	if !r.Caps().Features.Has(gfx.FeatureSubgroupOperations) {
		t.Skip("no fragment quad operations")
	}
	p.Views[0].Proj = orthoReverseZ(1, 1, .1, 100)
	data, _ := neuralSource(t, gfx.FormatRGBA8UnormSRGB)
	id, err := r.UploadNeuralBaseColor("quad", data)
	if err != nil {
		t.Fatal(err)
	}
	// Count actual packed_word calls in a separate masked variant.
	// Read the counter from the linear blue channel. The unmasked
	// timing variants contain no instrumentation.
	r.cache.mu.Lock()
	src := &r.cache.programs[neuralShader].src.WGSL
	*src = strings.Replace(*src, "fn packed_word(", `#ifdef ALPHA_MASK
var<private> word_count:u32;
#endif
fn packed_word(`, 1)
	*src = strings.Replace(*src, "let w = textureDimensions(tex).x;", `#ifdef ALPHA_MASK
word_count++;
#endif
    let w = textureDimensions(tex).x;`, 1)
	*src = strings.Replace(*src, "let unlit = surface_fog(base.rgb, in.world);", `#ifdef ALPHA_MASK
    let unlit=vec3<f32>(base.rg,f32(word_count));
#else
    let unlit = surface_fog(base.rgb, in.world);
#endif`, 1)
	r.cache.mu.Unlock()
	var probes []gfx.MaterialID
	var mats []gfx.MaterialID
	for _, on := range []bool{false, true} {
		r.cfg.NeuralQuadSampling = on
		d := defaultMaterialDesc()
		d.Textures.BaseColor = id
		d.Features = []string{"UNLIT"}
		mat, err := r.CreateMaterial(&d)
		if err != nil {
			t.Fatal(err)
		}
		mats = append(mats, mat)
		d.Alpha = gfx.AlphaMask
		d.Params.AlphaCutoff = .01
		probe, err := r.CreateMaterial(&d)
		if err != nil {
			t.Fatal(err)
		}
		probes = append(probes, probe)
	}
	if err := r.PrewarmMaterials(); err != nil {
		t.Fatal(err)
	}
	a, _ := r.material(mats[0])
	b, _ := r.material(mats[1])
	if a.lit == b.lit {
		t.Fatal("missing quad variant")
	}
	for _, repeat := range []float32{1, 16} {
		mesh := s.mesh(&gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Vertices: []float32{
			-1, -1, 0, 0, 0, 1, 0, repeat, 1, 0, 0, 1, 1, -1, 0, 0, 0, 1, repeat, repeat, 1, 0, 0, 1,
			1, 1, 0, 0, 0, 1, repeat, 0, 1, 0, 0, 1, -1, 1, 0, 0, 0, 1, 0, 0, 1, 0, 0, 1,
		}, Indices: []uint32{0, 1, 2, 0, 2, 3}})
		var scalar []byte
		var baseline int
		for k, m := range mats {
			p.Frame++
			p.Instances = []gfx.Instance{{Mesh: mesh, Material: m, Transform: mgl32.Translate3D(0, 0, -2), Color: mgl32.Vec4{1, 1, 1, 1}}}
			img := s.draw().Pix
			if k == 0 {
				scalar = img
			}
			if !bytes.Equal(scalar, img) {
				t.Fatal("divergent quad", repeat, neuralRMS(scalar, img))
			}
			var timing []time.Duration
			for range 13 {
				p.Frame++
				samples, err := r.ProfileFrame(p)
				if err != nil {
					t.Fatal(err)
				}
				for _, sample := range samples {
					if sample.Name == "opaque" && sample.GPUIntervals > 0 {
						timing = append(timing, sample.GPU)
					}
				}
			}
			var median time.Duration
			if len(timing) > 0 {
				slices.Sort(timing)
				median = timing[len(timing)/2]
			}
			p.Instances[0].Material = probes[k]
			p.Frame++
			s.finish()
			hdr := make([]byte, side*side*8)
			if err := r.dev.ReadTextureRegion(r.views[0].hdr, side, side, hdr); err != nil {
				t.Fatal(err)
			}
			reads := 0
			for at := 4; at < len(hdr); at += 8 {
				reads += int(halfValue(hdr[at:]))
			}
			if k == 0 {
				baseline = reads
			}
			if reads == 0 || k == 1 && (repeat == 1 && reads >= baseline || repeat > 1 && reads != baseline) {
				t.Fatal("unexpected word loads", repeat, reads, baseline)
			}
			t.Logf("repeat %.0f quad %t logical word loads %d, opaque median %v", repeat, k == 1, reads, median)
		}
	}
}
