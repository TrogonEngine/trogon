package scene3d

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"
)

const subdivisionSheet = `#usda 1.0
(metersPerUnit=1)
def Mesh "Patch" {
    point3f[] points=[(0,0,0),(1,0,1),(2,0,0),(0,1,0),(1,1,1),(2,1,0)]
    int[] faceVertexCounts=[4,4]
    int[] faceVertexIndices=[0,1,4,3,1,2,5,4]
    texCoord2f[] primvars:st=[(0,0),(1,0),(1,1),(0,1)] (interpolation="faceVarying")
    int[] primvars:st:indices=[0,1,2,3,0,1,2,3]
    texCoord2f[] primvars:st1=[(0,0),(.5,0),(1,0),(0,1),(.5,1),(1,1)] (interpolation="varying")
    color3f[] primvars:displayColor=[(1,0,0),(0,1,0)] (interpolation="uniform")
    float[] primvars:displayOpacity=[1,.5] (interpolation="uniform")
    normal3f[] normals=[(0,1,0)] (interpolation="constant")
    def GeomSubset "Red" {
        int[] indices=[0]
        rel material:binding=</Red>
    }
}
def Material "Red" {
    def Shader "surface" {
        uniform token info:id="UsdPreviewSurface"
        color3f inputs:diffuseColor=(1,0,0)
    }
}`

func TestUSDSubdivisionSettings(t *testing.T) {
	var loader Loader
	first := loader.codec("usda", nil)
	loader.SetUSDOptions(USDOptions{SubdivisionLevel: 0})
	for _, tc := range []struct {
		level int
		codec Codec
	}{
		{2, first}, {0, loader.codec("usdz", nil)},
		{1, Codec{Decode: func(ctx context.Context, data []byte) (*Object, error) {
			return DecodeUSDWithOptions(ctx, data, nil, USDOptions{SubdivisionLevel: 1})
		}}},
	} {
		root, err := tc.codec.Decode(t.Context(), []byte(subdivisionSheet))
		if err != nil {
			t.Fatal(err)
		}
		var parts []*Object
		root.Visit(func(o *Object) {
			if o.Geometry != nil {
				parts = append(parts, o)
			}
		})
		if len(parts) != 2 {
			t.Fatal("material assignments lost")
		}
		for _, part := range parts {
			g := part.Geometry
			if g.Triangles() != 2<<(2*tc.level) || len(g.uv1) != len(g.vertices)/stride {
				t.Fatal(tc.level, g.Triangles())
			}
			left := part.Material.Base == (Color{1, 0, 0, 1})
			if left == part.Material.Blend {
				t.Fatal("opacity not inherited")
			}
			seam := 0
			for i, c := range g.colors {
				v := g.vertices[i*stride:]
				if (c[0] == 1) != left || (c[1] == 1) == left {
					t.Fatal("uniform attribute crossed a material boundary")
				}
				if v[0] > .99999 && v[0] < 1.00001 {
					seam++
					if (v[6] == 1) != left || g.uv1[i][0] != .5 {
						t.Fatal("UV seam did not survive", v[6], g.uv1[i])
					}
					if tc.level > 0 && (v[2] < .66665 || v[2] > .66668 || v[5] < .99999) {
						t.Fatalf("unexpected limit position or normal %v", v[:6])
					}
				}
			}
			if seam != 1+(1<<tc.level) {
				t.Fatal("incomplete seam", seam)
			}
		}
		s := New().Scene()
		s.Add(root)
		if hit, ok := s.RaycastRay(Vec3{1, .3, 2}, Vec3{0, 0, -1}); !ok || tc.level > 0 && hit.Point[2] > .667 {
			t.Fatal("ray missed refined surface", hit)
		}
	}
}

func TestUSDSubdivisionCreases(t *testing.T) {
	for _, sharp := range []string{
		"int[] creaseLengths=[2]\n int[] creaseIndices=[1,4]\n float[] creaseSharpnesses=[10]",
		"uniform token subdivisionScheme=\"bilinear\"",
	} {
		source := strings.Replace(subdivisionSheet, "def GeomSubset", sharp+"\n def GeomSubset", 1)
		root, err := DecodeUSD(t.Context(), []byte(source), nil)
		if err != nil {
			t.Fatal(err)
		}
		var side [2]int
		root.Visit(func(o *Object) {
			if o.Geometry == nil {
				return
			}
			for i := range len(o.Geometry.vertices) / stride {
				v := o.Geometry.vertices[i*stride:]
				if v[0] == 1 {
					if v[2] != 1 || v[5] < .7 || v[5] > .71 {
						t.Fatalf("crease smoothed %v", v[:6])
					}
					if v[3] < 0 {
						side[0]++
					} else {
						side[1]++
					}
				}
			}
		})
		if side != [2]int{5, 5} {
			t.Fatal(side)
		}
	}
}

func TestUSDSubdivisionHolesAndUVAnimation(t *testing.T) {
	src := strings.Replace(subdivisionSheet, "def GeomSubset", `int[] holeIndices=[1]
    texCoord2f[] primvars:st.timeSamples={0:[(0,0),(1,0),(1,1),(0,1)],24:[(1,0),(2,0),(2,1),(1,1)]}
    def GeomSubset`, 1)
	checkUSDCachedGLB(t, src, func(root *Object) {
		root.Mixer.Seek(.5)
		count := 0
		root.Visit(func(o *Object) {
			if o.Geometry == nil {
				return
			}
			g := o.posed()
			count += g.Triangles()
			if g.vertices[6] != .5 {
				t.Fatal("animated UV seam", g.vertices[:8])
			}
		})
		if count != 32 {
			t.Fatal("hole descendants became visible", count)
		}
	})
}

func TestUSDSubdivisionAfterSkin(t *testing.T) {
	for _, method := range []string{"classicLinear", "dualQuaternion"} {
		t.Run(method, func(t *testing.T) {
			src := strings.Replace(skelSheet, `uniform token subdivisionScheme="none"`, `uniform token primvars:skel:skinningMethod="`+method+`"`, 1)
			root, parts := usdSkelModel(t, src)
			root.Mixer.Seek(1)
			o := parts[0]
			posed := o.posed()
			// The control points on x=0 move up by .25 and those on x=1
			// move up by .5. At x=.5 the interpolated shift is .375.
			for i := range len(posed.vertices) / stride {
				before := o.Geometry.point(uint32(i))
				want := before.Add(Vec3{0, .25 + .25*before[0], 0})
				if got := posed.point(uint32(i)); got.Sub(want).Len() > 1e-5 {
					t.Fatal(i, got, want)
				}
			}
			scene := New().Scene()
			scene.Add(root)
			draws := 0
			scene.renderItems(func(d drawItem, cpu *Geometry) {
				if cpu == nil || !slices.Equal(cpu.vertices, posed.vertices) {
					t.Fatal("rendering did not use the refined skin")
				}
				draws++
			})
			if draws != 1 || posed.Triangles() != 48 {
				t.Fatal("incorrect tessellation", draws, posed.Triangles())
			}
			var buf bytes.Buffer
			if err := root.WriteSceneGLB(&buf); err != nil {
				t.Fatal(err)
			}
			back, err := DecodeGLB(buf.Bytes())
			if err != nil {
				t.Fatal(err)
			}
			if back.Mixer == nil || !back.Mixer.Play(0) {
				t.Fatal("missing surface motion")
			}
			back.Mixer.Seek(1)
			back.Visit(func(obj *Object) {
				if obj.Geometry == nil {
					return
				}
				final := obj.posed()
				if len(final.vertices) != len(posed.vertices) || obj.skin != nil {
					t.Fatal("wrong surface layout")
				}
				for i := range len(final.vertices) / stride {
					if final.point(uint32(i)).Sub(posed.point(uint32(i))).Len() > 1e-5 {
						t.Fatal("baked pose mismatch")
					}
				}
			})
		})
	}
}

func TestUSDSubdivisionShapeAndCache(t *testing.T) {
	// The in-between shape crosses a sampled cage translation. At the
	// sharp corner its exact offset survives both refinement steps.
	src := strings.Replace(skelBlend, `uniform token subdivisionScheme="none"`, `point3f[] points.timeSamples={
     0:[(0,0,0),(1,0,0),(0,1,0)],
     48:[(2,0,0),(3,0,0),(2,1,0)]
    }`, 1)
	checkUSDCachedGLB(t, src, func(root *Object) {
		for _, tc := range []struct {
			time float32
			want Vec3
		}{{0, Vec3{1, 0, 0}}, {.5, Vec3{1.5, 2, 0}}, {1, Vec3{2, 0, 4}}, {1.5, Vec3{2.5, 2, 0}}, {2, Vec3{3, 0, 0}}} {
			root.Mixer.Seek(tc.time)
			found := false
			root.Visit(func(o *Object) {
				if o.Geometry == nil {
					return
				}
				g := o.posed()
				for i := range len(g.vertices) / stride {
					if g.point(uint32(i)).Sub(tc.want).Len() < 1e-4 {
						found = true
					}
				}
			})
			if !found {
				t.Fatalf("lost subdivided blend shape at %g, want %v", tc.time, tc.want)
			}
		}
	})
}

func TestUSDSubdivisionInvalid(t *testing.T) {
	for _, field := range []string{
		`uniform token subdivisionScheme="loop"`,
		`uniform token subdivisionScheme="unknown"`,
		`token interpolateBoundary="unknown"`,
		`token faceVaryingLinearInterpolation="bogus"`,
		`int[] creaseIndices=[1,4]`,
		"int[] creaseLengths=[3]\n int[] creaseIndices=[1,4]\n float[] creaseSharpnesses=[2]",
		"int[] creaseLengths=[2]\n int[] creaseIndices=[0,5]\n float[] creaseSharpnesses=[1]",
		"int[] cornerIndices=[0]\n float[] cornerSharpnesses=[-1]",
		`int[] cornerIndices=[2]`,
	} {
		if _, err := DecodeUSD(t.Context(), []byte(strings.Replace(subdivisionSheet, "def GeomSubset", field+"\n def GeomSubset", 1)), nil); err == nil {
			t.Error("expected rejection", field)
		}
	}
	for _, levels := range []int{-1, 6} {
		if _, err := DecodeUSDWithOptions(t.Context(), []byte(subdivisionSheet), nil, USDOptions{SubdivisionLevel: levels}); err == nil {
			t.Fatal("bad subdivision level accepted")
		}
	}
}
