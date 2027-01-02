package render

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/resources/neuraltexture"
)

func TestNeuralAtlas(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	const size = 100
	s := newStage(t, size, size, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	r, p := s.r, s.p
	p.Views[0].Proj = orthoReverseZ(5, 5, .1, 100)
	white := mgl32.Vec4{1, 1, 1, 1}
	q := gfx.MeshData{Format: gfx.MeshPosNormalUVTangentUV1Color}
	extraQuad(&q, 0, 0, mgl32.Vec2{}, mgl32.Vec2{}, white)
	mesh := s.mesh(standardOf(&q))
	var ids [100]gfx.TextureID
	var payload [100][]byte
	var colors [100]mgl32.Vec3
	var logical uint64
	for i := range ids {
		col := []byte{byte(i*2 + 20), byte(230 - i*2), byte(i%5*40 + 15), 255}
		colors[i] = mgl32.Vec3{float32(col[0]), float32(col[1]), float32(col[2])}.Mul(1.0 / 255)
		data, err := neuraltexture.Compress(&gfx.TextureData{Width: 32, Height: 32, Format: gfx.FormatRGBA8Unorm, Mips: [][]byte{bytes.Repeat(col, 32*32)}})
		if err != nil {
			t.Fatal(err)
		}
		payload[i] = data
		logical += uint64(len(data))
		ids[i], err = r.UploadNeuralBaseColor("swatch", data)
		if err != nil {
			t.Fatal(err)
		}
		d := defaultMaterialDesc()
		d.Features = []string{"UNLIT"}
		d.Textures.BaseColor = ids[i]
		mat, err := r.CreateMaterial(&d)
		if err != nil {
			t.Fatal(err)
		}
		model := mgl32.Translate3D(float32(i%10)-4.5, 4.5-float32(i/10), -5).Mul4(mgl32.Scale3D(.47, .47, .47))
		p.Instances = append(p.Instances, gfx.Instance{Mesh: mesh, Material: mat, Transform: model, Color: white})
	}
	if err := r.PrewarmMaterials(); err != nil {
		t.Fatal(err)
	}
	before := s.draw()
	atlas := r.neural.atlas
	storage := r.dev.Bytes(atlas.Resource())
	for _, id := range ids {
		storage += r.dev.Bytes(id.Resource())
	}
	if storage < logical || storage > logical*16/10 {
		t.Fatal(logical, storage)
	}
	p.Environment.RayTracing = true
	p.Frame++
	after := s.draw()
	if !r.views[0].rtOn || r.neural.atlas != atlas {
		t.Fatal("failed to share raster storage")
	}
	ref, err := r.TraceReference(t.Context(), p, ReferenceSettings{Samples: 1, Bounces: 1, Centred: true, Scene: true})
	if err != nil {
		t.Fatal(err)
	}
	packed := make([]byte, r.dev.Bytes(atlas.Resource()))
	if err := r.dev.ReadTexture(atlas, packed); err != nil {
		t.Fatal(err)
	}
	c := &r.rt.coverage
	seen := make(map[gfx.TextureID]bool)
	for k, h := range c.headers {
		id := k.maps[0]
		if id == 0 {
			continue
		}
		at := binary.LittleEndian.Uint32(c.data[(h+7)*4:])
		if at != r.neural.resident[id].base|1<<31 {
			t.Fatalf("wrong address %x", at)
		}
		seen[id] = true
	}
	if len(seen) != len(ids) || uint64(len(c.data)) >= logical || len(c.tiles.jobs) != 0 {
		t.Fatal("unexpected ray storage", len(seen), len(c.data))
	}
	var peak float32
	for i, id := range ids {
		at := r.neural.resident[id].base * 4
		if !bytes.HasPrefix(packed[at:], payload[i]) || bytes.Contains(c.data, payload[i]) {
			t.Fatal("incorrect storage", i)
		}
		x, y := i%10*10+5, i/10*10+5
		if before.NRGBAAt(x, y) != after.NRGBAAt(x, y) {
			t.Fatal("raster changed", i)
		}
		if i%10 > 0 && before.NRGBAAt(x-10, y) == before.NRGBAAt(x, y) {
			t.Fatal("lost raster address", i)
		}
		peak = max(peak, ref.Pixels[y*size+x].Albedo.Sub(colors[i]).Len())
	}
	t.Logf("100 maps: %d encoded, %d allocated with padding and handles, %d ray metadata bytes, peak albedo error %.8f", logical, storage, len(c.data), peak)
	if peak > 1e-4 {
		t.Fatal("wrong ray texel")
	}
	old := r.neural.resident[ids[43]].base
	if err := r.DestroyMaterial(p.Instances[43].Material); err != nil {
		t.Fatal(err)
	}
	if err := r.DestroyTexture(ids[43]); err != nil {
		t.Fatal(err)
	}
	fresh, err := r.UploadNeuralBaseColor("replacement", payload[97])
	if err != nil || r.neural.atlas != atlas || r.neural.resident[fresh].base != old {
		t.Fatal("range reuse", err)
	}
	if err := r.dev.ReadTexture(atlas, packed); err != nil {
		t.Fatal(err)
	}
	for i, id := range ids {
		if i == 43 {
			id = fresh
			payload[i] = payload[97]
		}
		if !bytes.HasPrefix(packed[r.neural.resident[id].base*4:], payload[i]) {
			t.Fatal("corrupted neighbour", i)
		}
	}
}
