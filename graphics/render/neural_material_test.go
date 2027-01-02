package render

import (
	"errors"
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/resources/neuraltexture"
	"github.com/trogonengine/trogon/graphics/render/scene/surfaces"
)

func TestNeuralMaterialSet(t *testing.T) {
	dev := null.New(null.Config{})
	r, err := New(neuralTestDevice{dev}, Config{Logger: quietLogger(), NoBackgroundPrewarm: true})
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll(t, r, dev)
	rgb, _ := neuralSource(t, gfx.FormatRGBA8UnormSRGB)
	linear, _ := neuralSource(t, gfx.FormatRGBA8Unorm)
	for _, bad := range []NeuralMaterial{{}, {Normal: rgb}, {MetallicRoughness: rgb}, {Occlusion: rgb}, {BaseColor: rgb, Normal: linear[:99]}} {
		if _, err := r.UploadNeuralMaterial("invalid", bad); err == nil {
			t.Fatal("invalid set")
		}
	}
	set := NeuralMaterial{BaseColor: rgb, MetallicRoughness: linear, Normal: linear, Occlusion: linear, Emissive: rgb}
	limit := r.limits.MaxStorageBufferBindingSize
	r.limits.MaxStorageBufferBindingSize = uint64(5*len(rgb)) - 1
	maps, _, err := r.planNeuralMaterial(set)
	if err != nil {
		t.Fatal(err)
	}
	for i, m := range maps {
		if m.tail.first != 1 || m.tail.bytes < uint64(len(m.tail.prefix)+len(m.tail.blocks)) {
			t.Fatal("incorrect joint budget", i, m.tail.first)
		}
	}
	r.limits.MaxStorageBufferBindingSize = 1024
	if _, err := r.UploadNeuralMaterial("tight", set); !errors.Is(err, gfx.ErrUnsupported) {
		t.Fatal("exceeded budget", err)
	}
	r.limits.MaxStorageBufferBindingSize = limit
	ids, err := r.UploadNeuralMaterial("full", set)
	if err != nil {
		t.Fatal(err)
	}
	entry := r.neural.resident[ids.BaseColor]
	mat, err := r.CreateMaterial(&gfx.MaterialDesc{Textures: ids, Alpha: gfx.AlphaMask})
	if err != nil {
		t.Fatal(err)
	}
	if err = r.DestroyMaterial(mat); err != nil {
		t.Fatal(err)
	}
	partial, err := r.UploadNeuralMaterial("normal", NeuralMaterial{Normal: linear})
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []gfx.MaterialTextures{{Normal: ids.MetallicRoughness}, {BaseColor: ids.BaseColor, Normal: partial.Normal}} {
		if _, err := r.CreateMaterial(&gfx.MaterialDesc{Textures: bad}); err == nil {
			t.Fatal("accepted wrong slot or mixed buffers")
		}
	}
	for index, id := range []gfx.TextureID{ids.BaseColor, ids.Occlusion, ids.Normal, ids.Emissive, ids.MetallicRoughness} {
		if e := r.neural.resident[id]; e.shared != entry.shared || entry.shared.remaining != 5-index {
			t.Fatal("buffer lifetime")
		}
		if err := r.DestroyTexture(id); err != nil {
			t.Fatal(err)
		}
	}
	if entry.shared.remaining != 0 {
		t.Fatal("leaked bundle")
	}
}

func TestNeuralMaterialPixels(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	s := newStage(t, 96, 96, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true, MaterialAnisotropy: 1})
	r, p := s.r, s.p
	set, err := surfaces.Generate(surfaces.Cobble, 128)
	if err != nil {
		t.Fatal(err)
	}
	var bytes uint64
	channel := func(tex *gfx.TextureData) ([]byte, gfx.TextureID) {
		data, err := neuraltexture.Compress(tex)
		if err != nil {
			t.Fatal(err)
		}
		id, err := r.UploadNeuralTexture("expanded", data)
		if err != nil {
			t.Fatal(err)
		}
		bytes += r.dev.Bytes(id.Resource())
		return data, id
	}
	var data NeuralMaterial
	var plain gfx.MaterialTextures
	data.BaseColor, plain.BaseColor = channel(&set.Color)
	data.Normal, plain.Normal = channel(&set.Normal)
	data.MetallicRoughness, plain.MetallicRoughness = channel(&set.Packed)
	data.Occlusion, plain.Occlusion = channel(&set.Packed)
	data.Emissive, plain.Emissive = channel(&set.Color)
	ids, err := r.UploadNeuralMaterial("channels", data)
	if err != nil {
		t.Fatal(err)
	}
	resident := r.dev.Bytes(r.neural.atlas.Resource())
	for _, id := range []gfx.TextureID{ids.BaseColor, ids.Normal, ids.MetallicRoughness, ids.Occlusion, ids.Emissive} {
		resident += r.dev.Bytes(id.Resource())
		if _, ok := r.rt.alpha[id]; ok {
			t.Fatal("expanded alpha plane")
		}
	}
	t.Log("material bytes", resident, "expanded", bytes)
	if resident >= bytes {
		t.Fatal("material grew")
	}
	sheet := s.mesh(&gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Vertices: []float32{
		-1, -1, 0, 0, 0, 1, 0, 1, 1, 0, 0, 1, 1, -1, 0, 0, 0, 1, 1, 1, 1, 0, 0, 1,
		1, 1, 0, 0, 0, 1, 1, 0, 1, 0, 0, 1, -1, 1, 0, 0, 0, 1, 0, 0, 1, 0, 0, 1,
	}, Indices: []uint32{0, 1, 2, 0, 2, 3}})
	p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{.6, 0, -.8}, Color: mgl32.Vec3{2, 2, 2}, Ambient: .4}
	white := mgl32.Vec4{1, 1, 1, 1}
	draw := func(maps gfx.MaterialTextures) []byte {
		mat, err := r.CreateMaterial(&gfx.MaterialDesc{Textures: maps, Params: gfx.MaterialParams{BaseColor: white, Metallic: .5, Roughness: .65, Emissive: mgl32.Vec3{.2, .05, .1}, Occlusion: 1}})
		if err != nil {
			t.Fatal(err)
		}
		p.Instances = []gfx.Instance{{Mesh: sheet, Material: mat, Color: white, Transform: mgl32.Translate3D(0, 0, -1.5)}}
		p.Frame++
		if err := r.PrewarmMaterials(); err != nil {
			t.Fatal(err)
		}
		return s.draw().Pix
	}
	ref := draw(plain)
	for i := range 2 {
		seen := draw(ids)
		var sum float64
		for j, x := range seen {
			d := float64(x) - float64(ref[j])
			sum += d * d
		}
		rms := math.Sqrt(sum / (96 * 96 * 3))
		t.Logf("material %d RMS %.4f", i, rms)
		if rms > 3 || r.Stats().Shaders.ErrorDraws != 0 {
			t.Fatal("incorrect material reconstruction")
		}
		ids.BaseColor, ids.Emissive = plain.BaseColor, plain.Emissive
	}
}
