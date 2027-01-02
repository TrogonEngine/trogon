//go:build !js

package scene3d

import (
	"bytes"
	"context"
	"image"
	"os"
	"os/exec"
	"testing"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

func TestAVIFScene(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("native codec requires Node")
	}
	tile, err := os.ReadFile("../../content/assets/bake/testdata/teal.avif")
	if err != nil {
		t.Fatal(err)
	}
	input := func(required bool, data []byte) []byte {
		return sample(t, func(d *gltf.Document) {
			p := d.Meshes[0].Primitives[0]
			p.Attributes["TEXCOORD_0"] = modeler.WriteTextureCoord(d, [][2]float32{{0, 0}, {1, 0}, {0, 1}})
			p.Material = gltf.Index(0)
			m := Paint(0xffffff)
			m.BaseMap = image.NewNRGBA(image.Rect(0, 0, 3, 2))
			if err := exportMaterial(d, m, &textureWriter{}, true); err != nil {
				t.Fatal(err)
			}
			index, err := modeler.WriteImage(d, "teal", "image/avif", bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			d.ExtensionsUsed = []string{avif}
			if required {
				d.ExtensionsRequired = d.ExtensionsUsed
			}
			d.Textures[0].Extensions = gltf.Extensions{avif: map[string]int{"source": index}}
		})
	}
	inspect := func(data []byte, want int) *Object {
		t.Helper()
		root, err := DecodeGLB(data)
		if err != nil {
			t.Fatal(err)
		}
		var tex *image.NRGBA
		root.Visit(func(o *Object) {
			if o.Material != nil {
				tex = o.Material.BaseMap
			}
		})
		if tex == nil || tex.Rect.Dx() != want {
			t.Fatalf("missing %d-pixel map", want)
		}
		if want == 12 && (tex.Rect.Dy() != 8 || tex.Pix[1] < 176 || tex.Pix[3] != 255) {
			t.Fatal("bad AVIF", tex.Pix[:4])
		}
		return root
	}
	required, optional := input(true, tile), input(false, tile)
	root := inspect(required, 12)
	inspect(optional, 12)
	var b bytes.Buffer
	if err := root.WriteSceneGLB(&b); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b.Bytes(), []byte(avif)) || !bytes.Contains(b.Bytes(), []byte("image/png")) {
		t.Fatal("expected portable PNG")
	}
	inspect(b.Bytes(), 12)
	if _, err := DecodeGLB(input(true, []byte("wrong format"))); err == nil {
		t.Fatal("missing AVIF accepted")
	}
	if _, err := decodeImageBudget(context.Background(), tile, avif, 95); err == nil {
		t.Fatal("exceeded pixel budget")
	}
	if img, err := decodeTexture(context.Background(), tile); err != nil || img.Rect.Dx() != 12 {
		t.Fatal("texture stream", err)
	}
	t.Setenv("PATH", t.TempDir())
	inspect(optional, 3)
	if _, err := DecodeGLB(required); err == nil {
		t.Fatal("silently replaced required AVIF")
	}
}
