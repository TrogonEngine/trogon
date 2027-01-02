package scene3d

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"math"
	"strings"
	"testing"
)

func TestUSDInvalidInput(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := DecodeUSD(ctx, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	never := func(context.Context, string) ([]byte, error) {
		t.Fatal("unexpected resource lookup")
		return nil, nil
	}
	for _, text := range []string{
		`def Cube "a" {}`,
		"#usda 1.0\ndef Cube \"a\" {",
		"#usda 1.0\ndef Xform \"x\" (references=</x>) {}",
		"#usda 1.0\ndef Cube \"x\" (references=@../a.usdc@) {}",
		"#usda 1.0\ndef Cube \"x\" (references=@https://example.org/x.usdc@) {}",
		"#usda 1.0\ndef Cube \"x\" {double size = 1e200}",
		"#usda 1.0\ndef Cube \"x\" {double xformOp:rotateX.timeSamples = {0:1,0:2}}",
		`#usda 1.0
def Mesh "bad" {
 point3f[] points=[(0,0,0),(1,0,0),(1,1,0)]
 int[] faceVertexCounts=[3]
 int[] faceVertexIndices=[0,1,3]
}`,
	} {
		if _, err := DecodeUSD(t.Context(), []byte(text), never); err == nil {
			t.Errorf("accepted invalid scene %q", text)
		}
	}
	for _, entry := range []string{"../part.usda", "a.usda", "local.usda"} {
		var buf bytes.Buffer
		z := zip.NewWriter(&buf)
		for _, name := range []string{"a.usda", entry} {
			file, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = file.Write([]byte("#usda 1.0\ndef Cube \"a\" (references=@missing.usd@) {}")); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := DecodeUSD(t.Context(), buf.Bytes(), never); err == nil {
			t.Error("invalid package accepted", entry)
		}
	}
}

func TestUSDTopology(t *testing.T) {
	data := []byte(`#usda 1.0
(metersPerUnit=1)
def Material "Red" {
 def Shader "surface" {
  uniform token info:id = "UsdPreviewSurface"
  color3f inputs:diffuseColor = (1, 0, 0)
 }
}
def Mesh "Patch" {
 uniform token subdivisionScheme="none"
 point3f[] points = [(0,0,0),(1,0,0),(1,1,0),(0,1,0)]
 int[] faceVertexCounts = [3,3,3]
 int[] faceVertexIndices = [0,1,2,0,2,3,0,1,2]
 int[] holeIndices = [2]
 texCoord2f[] primvars:st = [(0,.25),(1,.25),(.5,1)] (interpolation="faceVarying")
 int[] primvars:st:indices = [0,1,2,0,1,2,0,1,2]
 def GeomSubset "Subset" {
  int[] indices=[1]
  rel material:binding = </Red>
 }
}
def Points "Dots" {
 point3f[] points=[(0,0,0),(1,0,0)]
 color3f[] primvars:displayColor=[(0,1,0),(0,0,1)] (interpolation="vertex")
 float[] primvars:displayOpacity=[.5] (interpolation="constant")
}
def BasisCurves "Loop" {
 token type="linear"
 token wrap="periodic"
 int[] curveVertexCounts=[3]
 point3f[] points=[(0,0,0),(1,0,0),(0,1,0)]
}
def Cube "Tint" {
 color3f[] primvars:displayColor=[(.5,.25,.125)]
 float[] primvars:displayOpacity=[.75]
}`)
	for _, ext := range []string{"usda", "usdz"} {
		o, err := DecodeUSD(t.Context(), data, nil)
		if err != nil {
			t.Fatal(ext, err)
		}
		red, triangles, points, lines, cubes := 0, 0, 0, 0, 0
		o.Visit(func(n *Object) {
			g := n.Geometry
			if g == nil {
				return
			}
			switch n.Name {
			case "Patch":
				triangles += g.Triangles()
				if g.vertices[7] != .75 {
					t.Error("incorrect UV origin")
				}
				if n.Material.Base == (Vec4{1, 0, 0, 1}) {
					red++
				}
			case "Dots":
				points += g.Points()
				if !n.Material.Blend || g.colors[1] != ([4]float32{0, 0, 1, .5}) {
					t.Error("point color or alpha lost")
				}
			case "Loop":
				lines += g.Lines()
			case "Tint":
				cubes++
				if !n.Material.Blend || g.colors[0] != ([4]float32{.5, .25, .125, .75}) {
					t.Error("analytic shape tint lost")
				}
			}
		})
		if red != 1 || triangles != 2 || points != 2 || lines != 3 || cubes != 1 {
			t.Fatal(ext, red, triangles, points, lines, cubes)
		}
		var b bytes.Buffer
		if err = o.WriteUSDZ(&b); err != nil {
			t.Fatal(err)
		}
		data = b.Bytes()
	}
}

func TestUSDTextureChannels(t *testing.T) {
	data := []byte(`#usda 1.0
def Cube "sample" { rel material:binding = </Mat> }
def Material "Mat" {
 def Shader "Surface" {
  uniform token info:id = "UsdPreviewSurface"
  color3f inputs:diffuseColor.connect = </Mat/Base.outputs:rgb>
  float inputs:opacity.connect = </Mat/Mask.outputs:r>
  float inputs:roughness.connect = </Mat/Mask.outputs:b>
  float inputs:metallic.connect = </Mat/Mask.outputs:g>
 }
 def Shader "Base" {
  uniform token info:id = "UsdUVTexture"
  asset inputs:file = @rgb.png@
  float2 inputs:st.connect = </Mat/T.outputs:result>
 }
 def Shader "Mask" {
  uniform token info:id = "UsdUVTexture"
  asset inputs:file = @mask.png@
  float2 inputs:st.connect = </Mat/T.outputs:result>
 }
 def Shader "T" {
  uniform token info:id = "UsdTransform2d"
  float inputs:rotation = 30
  float2 inputs:scale = (2,3)
  float2 inputs:translation = (.25,.75)
 }
}`)
	resolver := func(_ context.Context, name string) ([]byte, error) {
		pix := []byte{12, 34, 56, 255}
		if name == "mask.png" {
			pix = []byte{123, 45, 67, 255}
		}
		im := image.NewNRGBA(image.Rect(0, 0, 1, 1))
		copy(im.Pix, pix)
		var b bytes.Buffer
		err := png.Encode(&b, im)
		return b.Bytes(), err
	}
	for _, format := range []string{"usda", "usdz"} {
		o, err := DecodeUSD(t.Context(), data, resolver)
		if err != nil {
			t.Fatal(err)
		}
		var m *Material
		o.Visit(func(n *Object) {
			if n.Geometry != nil {
				m = n.Material
			}
		})
		if m == nil || !m.Blend || m.BaseMap == nil || m.MetalRoughMap == nil || !bytes.Equal(m.BaseMap.Pix, []byte{12, 34, 56, 123}) || !bytes.Equal(m.MetalRoughMap.Pix, []byte{255, 67, 45, 255}) {
			t.Fatal(format, "texture channels lost")
		}
		tr := m.Transforms[MapBase]
		if tr == nil || tr.Scale != (Vec2{2, 3}) || math.Abs(float64(tr.Rotation)+math.Pi/6) > 1e-6 || tr.Offset.Sub(Vec2{-1.25, .25 - 3*float32(math.Sqrt(3))/2}).Len() > 1e-5 {
			t.Fatal(format, "transform", tr)
		}
		var b bytes.Buffer
		if err = o.WriteUSDZ(&b); err != nil {
			t.Fatal(err)
		}
		data = b.Bytes()
		resolver = nil
	}
}

func TestPointInstancerHierarchy(t *testing.T) {
	data := []byte(`#usda 1.0
(metersPerUnit=1)
def PointInstancer "Field" (
    prepend inactiveIds = [0]
) {
    rel prototypes = <Library/Compound>
    int[] protoIndices = [0,0,0]
    point3f[] positions = [(1,0,0),(2,0,0),(3,0,0)]
    quath[] orientations = [(1,0,0,0),(0,0,0,1),(1,0,0,0)]
    float3[] scales = [(1,1,1),(2,1,1),(1,1,1)]
    int64[] invisibleIds = [2]
    float[] primvars:displayOpacity = [.4]
    color3f[] primvars:displayColor = [(1,1,1),(.5,.1,.9),(0,1,0)] (interpolation="vertex")
    class "Library" {
        def Xform "Compound" {
            double3 xformOp:translate=(1,0,0)
            token[] xformOpOrder=["!resetXformStack!", "xformOp:translate"]
            def PointInstancer "Pair" {
                rel prototypes = </Field/Library/Compound/Pair/Template>
                int[] protoIndices = [0,0]
                point3f[] positions = [(0,0,0),(1,0,0)]
                def Cube "Template" {}
            }
        }
    }
    def Cube "Extra" {}
}`)
	root, err := DecodeUSD(t.Context(), data, nil)
	if err != nil {
		t.Fatal(err)
	}
	if root.Mixer != nil {
		t.Fatal("static instance created a timeline")
	}
	var items []drawItem
	root.walk(root.parentMatrix(), true, func(d drawItem) { items = append(items, d) })
	if len(items) != 2 || items[0].transform[12] != 0 || items[1].transform[12] != -2 {
		t.Fatalf("unexpected prototype transforms %v", items)
	}
	if items[0].geometry != items[1].geometry || items[0].mat != items[1].mat {
		t.Fatal("duplicate geometry or materials")
	}
	if m := items[0].mat; !m.Blend || m.Base != (Color{.5, .1, .9, .4}) {
		t.Fatal("lost tint or opacity", m.Base)
	}
}

func TestPointInstancerMasks(t *testing.T) {
	root, err := DecodeUSD(t.Context(), []byte(`#usda 1.0
(startTimeCode=10 endTimeCode=30 timeCodesPerSecond=10 metersPerUnit=1)
def PointInstancer "Field" {
    rel prototypes=</Field/Cube>
    int[] protoIndices=[0,0]
    int64[] ids.timeSamples={
        0:[-9223372036854775808,9223372036854775807],
        20:[9223372036854775807,-9223372036854775808]
    }
    int64[] invisibleIds=[9223372036854775807]
    point3f[] positions.timeSamples={0:[(1,0,0),(2,0,0)],40:[(5,0,0),(6,0,0)]}
    def Cube "Cube" {}
}`), nil)
	if err != nil {
		t.Fatal(err)
	}
	root.Mixer.Play(0)
	for _, sample := range []struct{ sec, x float32 }{{0, 2}, {.5, 2.5}, {1, 4}, {2, 5}, {0, 2}} {
		root.Mixer.Seek(sample.sec)
		var xs []float32
		root.walk(root.parentMatrix(), true, func(d drawItem) { xs = append(xs, d.transform[12]) })
		if len(xs) != 1 || xs[0] != sample.x {
			t.Fatalf("at %gs got %v", sample.sec, xs)
		}
	}
}

func TestPointInstancerInvalid(t *testing.T) {
	const base = `#usda 1.0
def PointInstancer "I" {
    rel prototypes=</I/P>
    int[] protoIndices=[0]
    point3f[] positions=[(1,2,3)]
    def Cube "P" {}
}`
	for _, test := range [][2]string{
		{"</I/P>", "</I>"}, {"</I/P>", "</missing>"}, {"</I/P>", "</>"},
		{"[0]", "[.5]"}, {"[0]", "[-1]"}, {"[0]", "[1]"}, {"[0]", "[0,0]"},
		{"protoIndices=[0]", "protoIndices.timeSamples={0:[0],1:[0,0]}"},
		{"[(1,2,3)]", "[]"}, {"[(1,2,3)]", "[(0,0)]"},
		{"def Cube", "int64[] ids=[9223372036854775808] def Cube"},
		{"def Cube", "int64[] invisibleIds=[-2.1] def Cube"},
		{"def Cube", "quatf[] orientationsf=[(0,0,0,0)] def Cube"},
		{"def Cube", "float3[] scales=[(1,2)] def Cube"},
		{"def Cube", "color3f[] primvars:displayColor=[(1,1,1)] int[] primvars:displayColor:indices=[2] def Cube"},
	} {
		input := strings.Replace(base, test[0], test[1], 1)
		if _, err := DecodeUSD(t.Context(), []byte(input), nil); err == nil {
			t.Errorf("accepted invalid %s", input)
		}
	}
}
