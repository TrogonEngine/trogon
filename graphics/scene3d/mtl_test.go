package scene3d

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/qmuntal/gltf"
)

func readPaint(t *testing.T, library string) (*Object, error) {
	t.Helper()
	const obj = `mtllib "lib/fine paint.mtl"
v 0 0 0
v 1 0 0
v 0 1 0
vt 0 0
vt 1 0
vt 0 1
usemtl Glaze
f 1/1 2/2 3/3`
	im := image.NewNRGBA(image.Rect(0, 0, 3, 1))
	copy(im.Pix, []byte{0, 40, 10, 255, 128, 50, 20, 255, 255, 60, 30, 255})
	var b bytes.Buffer
	if err := png.Encode(&b, im); err != nil {
		t.Fatal(err)
	}
	reads := 0
	return DecodeOBJ(t.Context(), []byte(obj), func(_ context.Context, name string) ([]byte, error) {
		switch name {
		case "lib/fine paint.mtl":
			return []byte("newmtl Glaze\n" + library), nil
		case "glaze tile.png":
			reads++
			if reads > 1 {
				t.Fatal("read texture twice")
			}
			return b.Bytes(), nil
		}
		return nil, fmt.Errorf("unexpected file %q", name)
	})
}

func TestMTLTextureOptions(t *testing.T) {
	root, err := readPaint(t, `map_d -s 2 3 -o -.125 .5 -clamp on -imfchan g ../glaze tile.png
map_Kd -clamp on -o -.125 .5 0 -s 2 3 1 "../glaze tile.png"
map_Ke -mm .25 .5 -o 1 ../glaze%20tile.png
map_Ks -s 4 ../glaze tile.png
Ks .5 .25 1
Ni 1.45
map_Pm -imfchan b ../glaze tile.png
map_Pr -imfchan r ../glaze tile.png
Pr .75
map_Bump -clamp on -bm -2 -imfchan r -s -1 1 ../glaze tile.png
d .75`)
	if err != nil {
		t.Fatal(err)
	}
	for _, format := range []string{"obj", "glb", "gltf"} {
		o := root
		if format != "obj" {
			var loader Loader
			var buf bytes.Buffer
			if err := loader.Export(root, format, &buf); err != nil {
				t.Fatal(err)
			}
			o, err = loader.codec(format, nil).Decode(t.Context(), buf.Bytes())
			if err != nil {
				t.Fatal(err)
			}
		}
		count := 0
		o.Visit(func(n *Object) {
			if n.Geometry == nil {
				return
			}
			count++
			if format != "obj" && !n.Geometry.authoredTangents {
				t.Fatalf("%s lacks exported tangent basis", format)
			}
			m := n.Material
			if m.Base[3] != .75 || !m.Blend || m.Metallic != 1 || m.Roughness != .75 || m.Emissive != (Vec3{1, 1, 1}) || m.specularTint() != (Vec3{.5, .25, 1}) || m.IOR != 1.45 {
				t.Fatalf("%s: lost MTL coefficients", format)
			}
			if m.Transforms[MapBase] == nil || *m.Transforms[MapBase] != (TextureTransform{Scale: Vec2{2, 3}, Offset: Vec2{-.125, -2.5}}) || m.Transforms[MapSpecularColor].Scale != (Vec2{4, 1}) || m.Transforms[MapEmissive].Offset != (Vec2{1, 0}) {
				t.Errorf("%s: bad UV conversion", format)
			}
			if m.Samplers[MapBase].S != gltf.WrapClampToEdge || m.Samplers[MapBase].T != gltf.WrapClampToEdge || factor(m.NormalScale) != -2 {
				t.Errorf("%s: clamp or bump scale", format)
			}
			if !bytes.Equal(m.BaseMap.Pix, []byte{0, 40, 10, 40, 128, 50, 20, 50, 255, 60, 30, 60}) {
				t.Errorf("%s: color + alpha %v", format, m.BaseMap.Pix)
			}
			if !bytes.Equal(m.MetalRoughMap.Pix, []byte{255, 0, 10, 255, 255, 128, 20, 255, 255, 255, 30, 255}) {
				t.Errorf("%s: metallic and roughness %v", format, m.MetalRoughMap.Pix)
			}
			if m.SpecularColorMap.Pix[0] != 0 || m.EmissiveMap.Pix[0] != 64 || m.EmissiveMap.Pix[8] != 191 {
				t.Errorf("%s: remap leaked to another map", format)
			}
			if m.NormalMap.Pix[0] >= 128 || m.NormalMap.Pix[4] >= m.NormalMap.Pix[0] || m.NormalMap.Pix[5] != 128 || m.NormalMap.Pix[6] < 220 || n.Geometry.vertices[8] > -.99 {
				t.Errorf("%s: wrong normal or mirrored tangent %v %v", format, m.NormalMap.Pix, n.Geometry.vertices[:stride])
			}
		})
		if count != 1 {
			t.Fatal(format, count)
		}
	}
}

func TestMTLNormalAndOpacity(t *testing.T) {
	o, err := readPaint(t, `norm -bm 0 ../glaze tile.png
bump -bm 1 ../glaze tile.png
map_Ke ../glaze tile.png
Ke 0 0 0
map_d -imfchan r ../glaze tile.png`)
	if err != nil {
		t.Fatal(err)
	}
	m := o.children[0].Material
	if factor(m.NormalScale) != 0 || m.NormalMap != m.EmissiveMap || m.Emissive != (Vec3{}) || !m.Blend || !bytes.Equal(m.BaseMap.Pix[:4], []byte{255, 255, 255, 0}) {
		t.Fatal("lost normal, opacity or explicit zero")
	}
}

func TestMTLInvalidOptions(t *testing.T) {
	for _, fields := range []string{"", "-s", "-s name", "-o NaN a", "-clamp maybe a", "-bm Inf a", "-mm 1", "-imfchan z a", "-unknown x a", "-s 1 2 3", "-o 1e50 a", "/absolute.png"} {
		if _, err := parseMTLMap(strings.Fields(fields)); err == nil {
			t.Errorf("accepted %q", fields)
		}
	}
	for _, field := range []string{"map_d", "map_Pr"} {
		pair := "map_Kd"
		if field == "map_Pr" {
			pair = "map_Pm"
		}
		_, err := readPaint(t, pair+" ../glaze tile.png\n"+field+" -o .25 ../glaze tile.png")
		if err == nil || !strings.Contains(err.Error(), "matching UV") {
			t.Fatalf("mismatched UV settings: %v", err)
		}
	}
}
