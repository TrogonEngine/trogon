package scene3d

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"slices"
	"testing"
)

func TestUSDCompositionLayers(t *testing.T) {
	// A reference inside a sublayer maps the external file's local clock.
	// An internal reference maps the already composed stack clock.
	layers := map[string]string{
		"layers/layout.usda": `(timeCodesPerSecond=12)
		def Xform "Template" {
			double3 xformOp:translate.timeSamples={0:(0,0,0),12:(12,0,0)}
			uniform token[] xformOpOrder=["xformOp:translate"]
			def Cube "Box" {}
		}
		def "Internal" (references=</Template> (offset=2;scale=1.5)) {}
		def "External" (references=@../parts/model.usda@ (offset=2;scale=1.5)) {}
		def "Static" (references=</Template>) {}
		def "Hidden" (references=@missing.usda@) {}
		def "Deleted" (prepend references=[@missing.usda@,</Template>]) {}
		def "Cleared" (references=@missing.usda@) {}
		over "Undefined" { def Sphere "Ghost" {} }
		`,
		"parts/model.usda": `(defaultPrim="Source" timeCodesPerSecond=12)
		def Xform "Source" {
			double3 xformOp:translate.timeSamples={0:(0,0,0),12:(12,0,0)}
			uniform token[] xformOpOrder=["xformOp:translate"]
			def Cube "Body" {
				rel material:binding=<../Mat>
			}
			def Material "Mat" {
				token outputs:surface.connect=<Shader.outputs:surface>
				def Shader "Shader" {
					uniform token info:id="UsdPreviewSurface"
					color3f inputs:diffuseColor=(.2,.5,.7)
					color3f inputs:diffuseColor.connect=</Source/Mat/Image.outputs:rgb>
				}
				def Shader "Image" {
					uniform token info:id="UsdUVTexture"
					asset inputs:file=@../maps/texture.png@
				}
			}
		}`,
		"strong.usda": `over "Static" {double3 xformOp:translate=(2,0,0)}
			over "External" {over "Mat" { over "Shader" {float inputs:roughness=.78} }}
			over "Template" {double3 xformOp:translate}`,
	}
	var reads []string
	resolver := func(ctx context.Context, path string) ([]byte, error) {
		reads = append(reads, path)
		if path == "maps/texture.png" {
			var b bytes.Buffer
			err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 1, 1)))
			return b.Bytes(), err
		}
		if s, ok := layers[path]; ok {
			return []byte("#usda 1.0\n" + s), nil
		}
		return nil, fmt.Errorf("unexpected resource %s", path)
	}
	root, err := DecodeUSD(t.Context(), []byte(`#usda 1.0
	(metersPerUnit=1 timeCodesPerSecond=24 startTimeCode=0 endTimeCode=96
	 subLayers=[@strong.usda@,@layers/layout.usda@ (offset=3;scale=2)])
	over "Hidden" (active=false) {}
	over "Deleted" (delete references=@missing.usda@) {}
	over "Cleared" (references=None) {}
	over "Static" {double3 xformOp:translate=(4,0,0)}
	`), resolver)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(reads, []string{"strong.usda", "layers/layout.usda", "parts/model.usda", "maps/texture.png"}) {
		t.Fatal(reads)
	}
	if root.Mixer == nil || !root.Mixer.Play(0) {
		t.Fatal("missing layer animation")
	}
	root.Mixer.Seek(1.5)
	var items []drawItem
	root.walk(root.parentMatrix(), true, func(d drawItem) { items = append(items, d) })
	want := []float32{(36 - 3) / 4., (36 - 6.5) / 6., (36 - 11) / 6., 4, (36 - 3) / 4.}
	if len(items) != len(want) {
		t.Fatalf("got %d meshes", len(items))
	}
	for i, d := range items {
		if dx := d.transform[12] - want[i]; dx > .00001 || dx < -.00001 {
			t.Fatalf("mesh %d at %f, want %f", i, d.transform[12], want[i])
		}
	}
	if items[2].mat.Roughness != .78 {
		t.Fatal("lost override", items[2].mat.Roughness)
	}
}

func TestUSDCompositionBindings(t *testing.T) {
	// The three placements have one static geometry source. Only the last
	// instance overrides a geometry attribute, which must give it a new buffer.
	root, err := DecodeUSD(t.Context(), []byte(`#usda 1.0
	(metersPerUnit=1)
	def Material "Red" { def Shader "Surface" {
		token info:id="UsdPreviewSurface"
		color3f inputs:diffuseColor=(1,0,0)
	} }
	def Material "Blue" { def Shader "Surface" {
		token info:id="UsdPreviewSurface"
		color3f inputs:diffuseColor=(0,0,1)
	} }
	class "Library" { def Cube "Cube" { double size=2 } }
	def "Group" {
		rel material:binding=</Red> (bindMaterialAs="strongerThanDescendants")
		def "First" (references=</Library/Cube> (offset=4;scale=3)) { rel material:binding=</Blue> }
	}
	def "Second" (references=</Library/Cube>) {
		double3 xformOp:translate=(3,0,0)
		uniform token[] xformOpOrder=["xformOp:translate"]
		rel material:binding=</Blue>
	}
	def "Third" (references=</Library/Cube>) {double size=4}
	`), nil)
	if err != nil {
		t.Fatal(err)
	}
	var items []drawItem
	root.walk(root.parentMatrix(), true, func(d drawItem) { items = append(items, d) })
	if len(items) != 3 || items[0].mat.Base != (Color{1, 0, 0, 1}) || items[1].mat.Base != (Color{0, 0, 1, 1}) {
		t.Fatal("incorrect binding strength or scope")
	}
	if items[0].geometry != items[1].geometry || items[1].geometry == items[2].geometry {
		t.Fatal("incorrect mesh sharing")
	}
}

func TestUSDCompositionArcs(t *testing.T) {
	src := []byte(`#usda 1.0
(metersPerUnit=1)
class "Shape" {
	double size=4
}
class "Fallback" {
	double size=20
}
def Cube "One" (inherits=</Shape> specializes=</Fallback>) {}
def Cube "Two" (specializes=</Fallback>) {}
def Cube "Three" (inherits=</Shape>) {double size=2}
def "Four" (prepend variantSets="shape" variants={string shape="Small"}) {
	variantSet "shape"={
		"Small" {def Cube "A" {double size=1}}
		"Large" {def Cube "B" {double size=3}}
		"Unselected" (references=@missing.usda@) {}
	}
}
def "Five" (payload=@more.usda@) {}
`)
	var loader Loader
	defer loader.Close()
	choices := map[string]map[string]string{"/Four": {"shape": "Large"}}
	loader.SetUSDOptions(USDOptions{VariantSelections: choices, SkipPayloads: true})
	choices["/Four"]["shape"] = "Small"
	delete(choices, "/Four")
	never := func(context.Context, string) ([]byte, error) { t.Fatal("loaded suppressed asset"); return nil, nil }
	root, err := loader.codec("usda", never).Decode(t.Context(), src)
	if err != nil {
		t.Fatal(err)
	}
	check := func(root *Object, want []float32) {
		t.Helper()
		var sizes []float32
		root.walk(root.parentMatrix(), true, func(d drawItem) {
			p := d.geometry.point(0)[0]
			sizes = append(sizes, max(p, -p)*2)
		})
		if !slices.Equal(sizes, want) {
			t.Fatalf("got %v want %v", sizes, want)
		}
	}
	check(root, []float32{4, 20, 2, 3})
	root, err = DecodeUSD(t.Context(), src, func(_ context.Context, name string) ([]byte, error) {
		if name != "more.usda" {
			t.Fatal(name)
		}
		return []byte(`#usda 1.0
		(defaultPrim="Extra")
		def Cube "Extra" {double size=5}`), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	check(root, []float32{4, 20, 2, 1, 5})
}

func TestUSDCompositionLimits(t *testing.T) {
	for _, src := range []string{
		`(subLayers=[@../no.usda@])`,
		`(subLayers=[@/no.usda@])`,
		`(subLayers=[@a.usda@])`,
		`def "Bad" (payload=</Bad>) {}`,
		`class "A" (inherits=</B>) {} class "B" (inherits=</A>) {}`,
		`def "Bad" (references=</Base> (scale=0)) {}`,
		`def "Bad" (references=</Base> (scale=-1)) {}`,
		`def "Bad" (references=@bad.usda@) {}`,
		`def "Bad" (references=@a.usda@</Missing>) {}`,
		`def "Bad" (variantSets="pick") {variantSet "pick"={"X" {def Mesh "Y" {}}`,
	} {
		_, err := DecodeUSD(t.Context(), []byte("#usda 1.0\n"+src+"\ndef Cube \"Base\" {}"), func(_ context.Context, path string) ([]byte, error) {
			switch path {
			case "a.usda":
				return []byte(`#usda 1.0
				(subLayers=[@a.usda@])`), nil
			case "bad.usda":
				return []byte(`#usda 1.0
				def Cube "NoDefault" {}`), nil
			default:
				t.Fatalf("unexpected lookup %q", path)
				return nil, nil
			}
		})
		if err == nil {
			t.Errorf("accepted %s", src)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	_, err := DecodeUSD(ctx, []byte("#usda 1.0\n(subLayers=[@a.usda@])"), func(context.Context, string) ([]byte, error) {
		cancel()
		return []byte("#usda 1.0\n"), nil
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
