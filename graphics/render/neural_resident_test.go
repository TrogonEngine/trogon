package render

import (
	"bytes"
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

func TestResidentNeuralBudget(t *testing.T) {
	r, dev := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, dev)
	data, ref := neuralSource(t, gfx.FormatRGBA8UnormSRGB)
	if _, err := r.UploadNeuralBaseColor("bad", data[:len(data)-1]); err == nil {
		t.Fatal("malformed payload")
	}
	if _, err := r.UploadNeuralBaseColor("null", data); !errors.Is(err, gfx.ErrUnsupported) {
		t.Fatal("unsupported device", err)
	}
	d, err := neuraltexture.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	if d.LastAlphaLevel() != d.Levels()-2 {
		t.Fatal("only the final 1x1 level is opaque", d.LastAlphaLevel())
	}
	base := dev.Stats().Memory.Total()
	for i := range d.Levels() {
		header, body, err := d.PackedTail(i)
		if err != nil {
			t.Fatal(err)
		}
		w, h := wordExtent(uint64(len(header)+len(body)), r.limits.MaxTextureDimension2D)
		r.cfg.VRAMBudget = base + w*h*4
		tail, err := r.chooseNeuralTail(d)
		if err != nil || tail.first != i || tail.bytes != w*h*4 {
			t.Fatal(i, tail.first, tail.bytes, err)
		}
	}
	r.cfg.VRAMBudget--
	if _, err := r.chooseNeuralTail(d); !errors.Is(err, gfx.ErrUnsupported) {
		t.Fatal("ignored budget", err)
	}
	// A partial chain also has to fit its compressed header and blocks.
	ref.Mips = ref.Mips[:1]
	data, err = neuraltexture.Compress(ref)
	if err != nil {
		t.Fatal(err)
	}
	d, err = neuraltexture.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	r.cfg.VRAMBudget = 0
	r.limits.MaxTextureDimension2D = 8
	if _, err := r.chooseNeuralTail(d); !errors.Is(err, gfx.ErrUnsupported) {
		t.Fatal("oversized word texture", err)
	}
	for i := 3; i < len(ref.Mips[0]); i += 4 {
		ref.Mips[0][i] = 255
	}
	data, err = neuraltexture.Compress(ref)
	if err != nil {
		t.Fatal(err)
	}
	d, err = neuraltexture.Open(data)
	if err != nil || d.LastAlphaLevel() != -1 {
		t.Fatal("expected opaque image", err)
	}
	r.limits.MaxTextureDimension2D = 128
	tail, err := r.chooseNeuralTail(d)
	if err != nil {
		t.Fatal(err)
	}
	if tail.bytes > 128*128*4 || tail.first != 0 {
		t.Fatal("partial chain", err)
	}
}

func TestResidentNeuralPixels(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	s := newStage(t, 96, 96, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true, MaterialAnisotropy: 1})
	r := s.r
	t.Log(r.Caps().Adapter)
	set, err := surfaces.Generate(surfaces.Cobble, 512)
	if err != nil {
		t.Fatal(err)
	}
	data, err := neuraltexture.Compress(&set.Color)
	if err != nil {
		t.Fatal(err)
	}
	id, err := r.UploadNeuralBaseColor("cobble", data)
	if err != nil {
		t.Fatal(err)
	}
	if r.neural.resident[id].alpha {
		t.Fatal("allocated coverage for opaque image")
	}
	w, h := wordExtent(uint64(len(data)), r.limits.MaxTextureDimension2D)
	total := r.dev.Bytes(id.Resource())
	if r.neural.atlas != 0 {
		total += r.dev.Bytes(r.neural.atlas.Resource())
		if r.dev.Bytes(id.Resource()) != 4 {
			t.Fatal("expected one word handle")
		}
	}
	plain := levelsBytes(set.Color.Mips)
	t.Logf("resident bytes packed %d, expanded %d", total, plain)
	if total != w*h*4+4 || total*2 >= plain {
		t.Fatal("unexpected residency")
	}
	draw := newTextureSheet(t, s)
	got := draw(id)
	if r.HasTexture(id) || r.neural.resident[id].shared != nil {
		t.Fatal("leaked compressed texture")
	}
	conventional, err := r.UploadNeuralTexture("reference", data)
	if err != nil {
		t.Fatal(err)
	}
	want := draw(conventional)
	var square float64
	var worst int
	lo, hi := byte(255), byte(0)
	for i, v := range want.Pix {
		if i%4 == 3 {
			continue
		}
		delta := int(v) - int(got.Pix[i])
		square += float64(delta * delta)
		worst = max(worst, delta, -delta)
		lo, hi = min(lo, v), max(hi, v)
	}
	rms := math.Sqrt(square / float64(96*96*3))
	t.Logf("range %d–%d, max difference %d, RMS %.3f", lo, hi, worst, rms)
	if hi-lo < 16 || rms > 2 || worst > 12 {
		t.Fatal("resident sampling differs from conventional material")
	}
}

// A null device with desktop capabilities validates binding and release
// paths without requiring any Vulkan driver in CI.
type neuralTestDevice struct{ *null.Device }

func (d neuralTestDevice) Caps() gfx.Caps {
	c := d.Device.Caps()
	c.Backend = gfx.BackendVulkan
	return c
}

func TestResidentNeuralAlphaTail(t *testing.T) {
	dev := null.New(null.Config{})
	r, err := New(neuralTestDevice{dev}, Config{Logger: quietLogger(), NoBackgroundPrewarm: true})
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll(t, r, dev)
	// The top is opaque but its proxy is transparent. A smaller budget
	// moves a different alpha plane to the front of the chain.
	data, err := neuraltexture.Compress(&gfx.TextureData{Width: 8, Height: 8, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{
		bytes.Repeat([]byte{255}, 8*8*4), bytes.Repeat([]byte{80}, 4*4*4), make([]byte, 2*2*4),
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		limit, dropped uint64
		disableRays    bool
	}{{8, 0, false}, {4, 1, false}, {4, 1, true}} {
		r.limits.MaxStorageBufferBindingSize = uint64(len(data))
		if tc.limit == 4 {
			r.limits.MaxStorageBufferBindingSize -= 64
		}
		r.cfg.DisableRayTracing = tc.disableRays
		before := r.stats.Memory.DroppedMips
		id, err := r.UploadNeuralBaseColor("mixed", data)
		if err != nil {
			t.Fatal(err)
		}
		if !r.neural.resident[id].alpha || r.stats.Memory.DroppedMips-before != tc.dropped {
			t.Fatal("incorrect mip tail", tc)
		}
		entry := r.neural.resident[id]
		if _, ok := r.rt.alpha[id]; ok || tc.disableRays != (len(entry.words) == 0) {
			t.Fatal("unexpected coverage copy")
		}
		if !tc.disableRays && uint64(entry.words[4]) != tc.limit {
			t.Fatal("wrong ray mip")
		}
		if err := r.DestroyTexture(id); err != nil {
			t.Fatal(err)
		}
	}
}

func TestResidentNeuralMaterials(t *testing.T) {
	dev := null.New(null.Config{})
	r, err := New(neuralTestDevice{dev}, Config{Logger: quietLogger(), NoBackgroundPrewarm: true})
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll(t, r, dev)
	data, ref := neuralSource(t, gfx.FormatRGBA8Unorm)
	id, err := r.UploadNeuralBaseColor("shared", data)
	if err != nil {
		t.Fatal(err)
	}
	entry := r.neural.resident[id]
	if !entry.alpha || !bytes.Equal(entry.words, data) || int(entry.words[4]) != int(ref.Width) {
		t.Fatal("rays need the same compressed words")
	}
	if _, ok := r.rt.alpha[id]; ok {
		t.Fatal("extra alpha plane")
	}
	params := gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: .5}
	desc := gfx.MaterialDesc{Params: params, Textures: gfx.MaterialTextures{BaseColor: id}}
	for _, bad := range []gfx.MaterialDesc{{Alpha: gfx.AlphaBlend, Textures: desc.Textures, Features: []string{"THIN_GLASS"}}, {Shader: "other", Textures: desc.Textures}, {Textures: gfx.MaterialTextures{Normal: id}}, {Shader: neuralShader}} {
		if _, err := r.CreateMaterial(&bad); err == nil {
			t.Fatal("accepted incompatible material")
		}
	}
	for _, mode := range []gfx.AlphaMode{gfx.AlphaOpaque, gfx.AlphaMask, gfx.AlphaBlend} {
		desc.Alpha = mode
		for _, features := range [][]string{nil, {"UNLIT"}} {
			desc.Features = features
			mat, err := r.CreateMaterial(&desc)
			if err != nil {
				t.Fatal(err)
			}
			m, _ := r.material(mat)
			if (m.lit.Features&LitAlphaMask != 0) != (mode == gfx.AlphaMask) || m.blend != (mode == gfx.AlphaBlend) || m.maps.BaseColorTex != id {
				t.Fatal("wrong material mode", mode)
			}
			if m.lit.Shader != neuralShader || m.group == 0 || m.rayMaps.BaseColor != id {
				t.Fatal("neural bindings")
			}
			if mode != gfx.AlphaOpaque {
				packet := &gfx.FramePacket{Decals: []gfx.Decal{{Transform: mgl32.Ident4(), Material: mat, Color: params.BaseColor}}}
				if err := r.prepareDecals(packet); err != nil || m.maps.BaseColorTex != id {
					t.Fatal("decal projector lost compressed map", err)
				}
			}
			if err := r.DestroyMaterial(mat); err != nil {
				t.Fatal(err)
			}
			if !r.HasTexture(id) || r.neural.resident[id].shared == nil {
				t.Fatal("premature release")
			}
		}
	}
	// Leave the shared texture live so Close also exercises its cleanup.
}

// Drive the UVs across zero in both axes. The odd-sized colour ramps
// exercise repeat seams, partial blocks and non-square mip chains.
func TestResidentNeuralFiltering(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	const side = 80
	s := newStage(t, side, side, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true, MaterialAnisotropy: 1})
	r, p := s.r, s.p
	p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, 0, -1}, Color: mgl32.Vec3{2, 2, 2}, Ambient: .1}
	white := mgl32.Vec4{1, 1, 1, 1}
	set, err := surfaces.Generate(surfaces.Clay, 64)
	if err != nil {
		t.Fatal(err)
	}
	normal, err := r.UploadTexture(&set.Normal)
	if err != nil {
		t.Fatal(err)
	}
	defer r.DestroyTexture(normal)
	// Sample a centred half-UV offset so the most visible seam crosses
	// the centre of the frame instead of lying just outside it.
	draw := func(id gfx.TextureID, mesh gfx.MeshID, lit bool) []byte {
		t.Helper()
		d := gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: white, Roughness: .7}, Textures: gfx.MaterialTextures{BaseColor: id}}
		if lit {
			d.Textures.Normal = normal
		} else {
			d.Features = []string{"UNLIT"}
		}
		mat, err := r.CreateMaterial(&d)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.PrewarmMaterials(); err != nil {
			t.Fatal(err)
		}
		p.Instances = []gfx.Instance{{Mesh: mesh, Material: mat, Color: white, Transform: mgl32.Translate3D(0, 0, -1.5)}}
		p.Frame++
		img := s.draw()
		if err := r.DestroyMaterial(mat); err != nil {
			t.Fatal(err)
		}
		return img.Pix
	}
	for _, f := range []gfx.TextureFormat{gfx.FormatRGBA8Unorm, gfx.FormatRGBA8UnormSRGB} {
		data, ref := neuralSource(t, f)
		// Force a dropped level on linear data, and compare against the
		// same chain uploaded through ordinary material sampling.
		if !f.IsSRGB() {
			ref.Width, ref.Height = gfx.MipSize(ref.Width, ref.Height, 1)
			ref.Mips = ref.Mips[1:]
		}
		limit := r.limits.MaxStorageBufferBindingSize
		r.limits.MaxStorageBufferBindingSize = uint64(len(data))
		if !f.IsSRGB() {
			r.limits.MaxStorageBufferBindingSize--
		}
		id, err := r.UploadNeuralBaseColor("odd", data)
		r.limits.MaxStorageBufferBindingSize = limit
		if err != nil {
			t.Fatal(err)
		}
		standard, err := r.UploadTexture(ref)
		if err != nil {
			t.Fatal(err)
		}
		for _, repeat := range []float32{.49, 2.25, 100} {
			mesh := s.mesh(&gfx.MeshData{Format: gfx.MeshPosNormalUVTangent, Vertices: []float32{
				-1, -1, 0, 0, 0, 1, -repeat, repeat, 1, 0, 0, 1,
				1, -1, 0, 0, 0, 1, repeat, repeat, 1, 0, 0, 1,
				1, 1, 0, 0, 0, 1, repeat, -repeat, 1, 0, 0, 1,
				-1, 1, 0, 0, 0, 1, -repeat, -repeat, 1, 0, 0, 1,
			}, Indices: []uint32{0, 1, 2, 0, 2, 3}})
			lit := repeat == 2.25
			got, want := draw(id, mesh, lit), draw(standard, mesh, lit)
			worst := 0
			var sum float64
			for i, v := range want {
				diff := int(v) - int(got[i])
				worst = max(worst, diff, -diff)
				sum += float64(diff * diff)
			}
			rms := math.Sqrt(sum / (side * side * 3))
			t.Logf("%s extent %.2f lit %t, max difference %d, RMS %.3f", f, repeat, lit, worst, rms)
			if rms > 2 || worst > 12 || r.Stats().Shaders.ErrorDraws != 0 {
				t.Fatal("incorrect neural sampling")
			}
		}
		if err := r.DestroyTexture(standard); err != nil {
			t.Fatal(err)
		}
		if err := r.DestroyTexture(id); err != nil {
			t.Fatal(err)
		}
	}
}
