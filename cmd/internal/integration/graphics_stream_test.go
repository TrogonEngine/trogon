package integration

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/resources/virtualtexture"
)

// The first set samples red. The second set samples cyan and the vertex
// color removes blue. Only the complete import and shading chain gives green.
func paintedTriangle(t *testing.T) (gfx.MeshData, gfx.MaterialDesc, gfx.TextureData) {
	t.Helper()
	const doc = `{
 "asset":{"version":"2.0"},"scene":0,"scenes":[{"nodes":[0]}],"nodes":[{"mesh":0}],
 "meshes":[{"primitives":[{"attributes":{"POSITION":0,"NORMAL":1,"TEXCOORD_0":2,"TEXCOORD_1":3,"COLOR_0":4},"material":0}]}],
 "materials":[{"doubleSided":true,"pbrMetallicRoughness":{"baseColorTexture":{"index":0,"texCoord":1},"metallicFactor":0,"roughnessFactor":1}}],
 "textures":[{"source":0}],"images":[{"uri":"paint.png"}],
 "buffers":[{"uri":"mesh.bin","byteLength":168}],
 "bufferViews":[{"buffer":0,"byteLength":168,"byteStride":56}],
 "accessors":[
 {"bufferView":0,"componentType":5126,"count":3,"type":"VEC3","min":[-2,-2,0],"max":[2,2,0]},
 {"bufferView":0,"byteOffset":12,"componentType":5126,"count":3,"type":"VEC3"},
 {"bufferView":0,"byteOffset":24,"componentType":5126,"count":3,"type":"VEC2"},
 {"bufferView":0,"byteOffset":32,"componentType":5126,"count":3,"type":"VEC2"},
 {"bufferView":0,"byteOffset":40,"componentType":5126,"count":3,"type":"VEC4"}]}`
	var data []byte
	for _, xy := range [][2]float32{{-2, -2}, {2, -2}, {0, 2}} {
		for _, v := range []float32{xy[0], xy[1], 0, 0, 0, 1, .25 + xy[0]*.03, .5 + xy[1]*.03, .75 + xy[0]*.03, .5 + xy[1]*.03, 1, 1, 0, 1} {
			data = binary.LittleEndian.AppendUint32(data, math.Float32bits(v))
		}
	}
	im := image.NewNRGBA(image.Rect(0, 0, 1024, 1024))
	for y := 0; y < 1024; y++ {
		for x := 0; x < 1024; x++ {
			c := color.NRGBA{R: 255, A: 255}
			if x >= 512 {
				c = color.NRGBA{G: 255, B: 255, A: 255}
			}
			im.SetNRGBA(x, y, c)
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, im); err != nil {
		t.Fatal(err)
	}
	in := bake.NewImportContext("triangle.gltf", assets.GUID{15: 1}, []byte(doc), nil, assets.DefaultLimits(), func(path string) ([]byte, error) {
		switch path {
		case "mesh.bin":
			return data, nil
		case "paint.png":
			return encoded.Bytes(), nil
		}
		return nil, os.ErrNotExist
	})
	if err := (bake.GLTFImporter{}).Import(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	var mesh gfx.MeshData
	var desc gfx.MaterialDesc
	var texture gfx.TextureData
	for _, out := range in.Outputs() {
		_, item, err := assets.Decode(out.Data, assets.DefaultLimits())
		if err != nil {
			t.Fatal(err)
		}
		switch a := item.(type) {
		case *assets.Mesh:
			mesh, err = a.MeshData()
			if err != nil {
				t.Fatal(err)
			}
		case *assets.Material:
			desc = a.MaterialDesc(func(assets.GUID) gfx.TextureID { return 0 })
		case *assets.Texture:
			texture = a.TextureData()
		}
	}
	if mesh.Format != gfx.MeshPosNormalUVTangentUV1Color || desc.Textures.UV1&gfx.TexBaseColor == 0 || texture.Width != 1024 {
		t.Fatalf("incomplete glTF import: format %v UV mask %v width %d, warnings %v", mesh.Format, desc.Textures.UV1, texture.Width, in.Warnings())
	}
	return mesh, desc, texture
}

func TestVulkanStreamedGLTF(t *testing.T) {
	r := graphicsDevice(t, render.Config{VirtualTextures: true})
	mesh, desc, tx := paintedTriangle(t)
	id, err := r.CreateMesh(&mesh)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.RegisterVirtualTextures(); err != nil {
		t.Fatal(err)
	}
	cache, err := virtualtexture.FromRepeatingTexture(&tx, 128, 4)
	if err != nil {
		t.Fatal(err)
	}
	b, err := cache.BindPBR(r, desc)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	st, err := cache.Update(image.Rect(720, 470, 816, 554), 0, 4)
	if err != nil || st.Loaded == 0 {
		t.Fatal(st, err)
	}
	if err := b.Sync(); err != nil {
		t.Fatal(err)
	}
	white := mgl32.Vec3{1, 1, 1}
	p := gfx.FramePacket{
		Views:       []gfx.View{{Width: 64, Height: 64, View: mgl32.Ident4(), Proj: gfx.PerspectiveReverseZ(1, 1, .1)}},
		Instances:   []gfx.Instance{{Mesh: id, Material: b.Material(), Color: white.Vec4(1), Transform: mgl32.Translate3D(0, 0, -3)}},
		Environment: gfx.Environment{NoBloom: true, NoAO: true, Sky: weather.Sky{Horizon: white, Zenith: white, Ground: white}},
	}
	c := graphicsFrame(t, r, &p).NRGBAAt(32, 32)
	t.Logf("UV1 and vertex tint, %d streamed pages: %v", st.Loaded, c)
	if int(c.G) < int(c.R)+60 || int(c.G) < int(c.B)+60 {
		t.Fatalf("expected green, got %v", c)
	}
}
