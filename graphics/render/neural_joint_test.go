package render

import (
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/resources/neuraltexture"
	"github.com/trogonengine/trogon/graphics/render/scene/surfaces"
)

func neuralSquare(s *stage) gfx.MeshID {
	return s.mesh(&gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Vertices: []float32{
		-1, -1, 0, 0, 0, 1, 0, 1, 1, 0, 0, 1, 1, -1, 0, 0, 0, 1, 1, 1, 1, 0, 0, 1,
		1, 1, 0, 0, 0, 1, 1, 0, 1, 0, 0, 1, -1, 1, 0, 0, 0, 1, 0, 0, 1, 0, 0, 1,
	}, Indices: []uint32{0, 1, 2, 0, 2, 3}})
}

func neuralJointSource(t *testing.T, f surfaces.Finish) neuraltexture.JointSource {
	t.Helper()
	set, err := surfaces.Generate(f, 128)
	if err != nil {
		t.Fatal(err)
	}
	occ := set.Packed
	occ.Mips = nil
	for _, p := range set.Packed.Mips {
		b := make([]byte, len(p))
		for i := 0; i < len(p); i += 4 {
			b[i] = 120 + p[i]/2
			b[i+1], b[i+2], b[i+3] = 255, 255, 255
		}
		occ.Mips = append(occ.Mips, b)
	}
	return neuraltexture.JointSource{BaseColor: &set.Color, MetallicRoughness: &set.Packed, Normal: &set.Normal, Occlusion: &occ}
}

func TestNeuralJointValidation(t *testing.T) {
	src := neuralJointSource(t, surfaces.Linen)
	packed, err := neuraltexture.CompressJoint(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, off := range []int{0, 4, 17, 18, 532 + 8, 2*532 + 16, 3*532 + 17} {
		packed[off] ^= 255
		if _, e := neuraltexture.OpenJoint(packed); e == nil {
			t.Fatal("corrupt joint", off)
		}
		packed[off] ^= 255
	}
	if _, e := neuraltexture.OpenJoint(packed[:len(packed)-1]); e == nil {
		t.Fatal("missing block")
	}
	if _, e := neuraltexture.Open(packed); e == nil {
		t.Fatal("accepted as single chain")
	}
	bad := *src.Normal
	src.Normal = &bad
	bad.Width /= 2
	if _, e := neuraltexture.CompressJoint(src); e == nil {
		t.Fatal("unaligned map")
	}
}

func neuralRMS(a, b []byte) float64 {
	var sum float64
	for i, x := range a {
		d := float64(x) - float64(b[i])
		sum += d * d
	}
	return math.Sqrt(sum / float64(len(a)/4*3))
}

func TestNeuralJoint(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	s := newStage(t, 128, 128, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	r, p := s.r, s.p
	p.Views[0].Proj = orthoReverseZ(1, 1, .1, 100)
	p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{.6, 0, -.8}, Color: mgl32.Vec3{3, 3, 3}, Ambient: .4}
	mesh := neuralSquare(s)
	white := mgl32.Vec4{1, 1, 1, 1}
	draw := func(maps gfx.MaterialTextures) ([]byte, *ReferenceFrame) {
		d := defaultMaterialDesc()
		d.Textures = maps
		d.Params = gfx.MaterialParams{BaseColor: white, Roughness: .75, Metallic: .6, Occlusion: 1}
		id, e := r.CreateMaterial(&d)
		if e != nil {
			t.Fatal(e)
		}
		defer r.DestroyMaterial(id)
		if e = r.PrewarmMaterials(); e != nil {
			t.Fatal(e)
		}
		p.Frame++
		p.Instances = []gfx.Instance{{Mesh: mesh, Material: id, Color: white, Transform: mgl32.Translate3D(0, 0, -2)}}
		img := s.draw().Pix
		frame, e := r.TraceReference(t.Context(), p, ReferenceSettings{Centred: true, Scene: true, Samples: 1, Bounces: 1})
		if e != nil {
			t.Fatal(e)
		}
		return img, frame
	}
	for _, finish := range []surfaces.Finish{surfaces.Clay, surfaces.Linen, surfaces.Enamel} {
		src := neuralJointSource(t, finish)
		data, err := neuraltexture.CompressJoint(src)
		if err != nil {
			t.Fatal(err)
		}
		joint, err := r.UploadNeuralJoint("joint", data)
		if err != nil {
			t.Fatal(err)
		}
		j, err := neuraltexture.OpenJoint(data)
		if err != nil {
			t.Fatal(err)
		}
		var original, extracted gfx.MaterialTextures
		var independent NeuralMaterial
		var bytes int
		for i, m := range []*gfx.TextureData{src.BaseColor, src.MetallicRoughness, src.Normal, src.Occlusion} {
			dst := []*gfx.TextureID{&original.BaseColor, &original.MetallicRoughness, &original.Normal, &original.Occlusion}[i]
			*dst, err = r.UploadTexture(m)
			if err != nil {
				t.Fatal(err)
			}
			single, e := neuraltexture.Compress(m)
			if e != nil {
				t.Fatal(e)
			}
			bytes += len(single)
			*([]*[]byte{&independent.BaseColor, &independent.MetallicRoughness, &independent.Normal, &independent.Occlusion}[i]) = single
			split, e := j.Channel(i)
			if e != nil {
				t.Fatal(e)
			}
			dst = []*gfx.TextureID{&extracted.BaseColor, &extracted.MetallicRoughness, &extracted.Normal, &extracted.Occlusion}[i]
			*dst, err = r.UploadNeuralTexture("cpu", split)
			if err != nil {
				t.Fatal(err)
			}
		}
		separate, err := r.UploadNeuralMaterial("independent", independent)
		if err != nil {
			t.Fatal(err)
		}
		originalImage, _ := draw(original)
		reference, _ := draw(extracted)
		independentImage, _ := draw(separate)
		combined, ray := draw(joint)
		packedBase, e := j.Channel(0)
		if e != nil {
			t.Fatal(e)
		}
		decoded, err := r.UploadNeuralBaseColor("control", packedBase)
		if err != nil {
			t.Fatal(err)
		}
		extracted.BaseColor = decoded
		_, control := draw(extracted)
		var rayDelta float32
		for i, v := range ray.Pixels {
			rayDelta = max(rayDelta, v.Albedo.Sub(control.Pixels[i].Albedo).Len())
		}
		a, b, c := neuralRMS(independentImage, originalImage), neuralRMS(combined, originalImage), neuralRMS(combined, reference)
		t.Logf("%s: %d to %d bytes, independent RMS %.3f, joint %.3f, GPU vs CPU %.3f, ray albedo delta %.7f", finish, bytes, len(data), a, b, c, rayDelta)
		if len(data)*10 > bytes*7 || b > max(15, 2*a) || c > 2 || rayDelta > 1e-5 {
			t.Fatal("joint storage or reconstruction")
		}
		for _, id := range []gfx.TextureID{joint.Normal, joint.BaseColor, joint.Occlusion, joint.MetallicRoughness} {
			if err = r.DestroyTexture(id); err != nil {
				t.Fatal(err)
			}
		}
	}
}
