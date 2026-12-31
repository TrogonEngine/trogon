package scene3d

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

const cacheSheet = `#usda 1.0
(
 metersPerUnit=1
 startTimeCode=6
 endTimeCode=30
 timeCodesPerSecond=24
)
def Mesh "Patch" {
 uniform token subdivisionScheme="none"
 point3f[] points=[(0,0,-5),(1,0,-5),(1,1,-5),(0,1,-5)]
 point3f[] points.timeSamples={
  0:[(0,0,0),(1,0,0),(1,1,0),(0,1,0)],
  24:[(0,0,2),(1,0,2),(1,1,2),(0,1,2)],
  36:[(0,0,0),(1,0,0),(1,1,0),(0,1,0)]
 }
 int[] faceVertexCounts=[3,3]
 int[] faceVertexIndices=[0,1,2,0,2,3]
 texCoord2f[] primvars:st=[(0,0),(1,0),(1,1),(.2,.2),(1,1),(0,1)] (interpolation="faceVarying")
 normal3f[] primvars:normals (interpolation="faceVarying")
 normal3f[] primvars:normals.timeSamples={
  6:[(0,0,1),(0,0,1)],
  18:[(0,1,0),(0,-1,0)],
  30:[(0,0,1),(0,0,1)]
 }
 int[] primvars:normals:indices=[0,0,0,1,1,1]
}`

func TestUSDCacheSeams(t *testing.T) {
	root, parts := usdSkelModel(t, cacheSheet)
	if len(parts) != 1 || root.Mixer.Clips()[0].Duration != 1 {
		t.Fatal("bad cache clip")
	}
	s := New().Scene()
	s.Add(root)
	s.Camera.Position = Vec3{.6, .3, 4}
	s.Camera.Target = Vec3{.6, .3, 0}
	for _, tc := range []struct{ sec, z float32 }{{0, .5}, {.25, 1}, {.5, 1.5}, {.75, 2}, {.875, 1.5}, {1, 1}} {
		root.Mixer.Seek(tc.sec)
		g := parts[0].posed()
		if len(g.vertices) != 6*stride || len(parts[0].Weights) != 3 {
			t.Fatal("normal seams, UVs or union of keys lost")
		}
		for i := range 6 {
			p := g.point(uint32(i))
			if math.Abs(float64(p[2]-tc.z)) > 1e-5 {
				t.Fatalf("time %g at %v want z=%g", tc.sec, p, tc.z)
			}
			if tc.sec == .5 {
				sign := float32(1)
				if i >= 3 {
					sign = -1
				}
				if g.vertices[i*stride+4] != sign {
					t.Fatal("face-varying normals crossed a seam")
				}
			}
		}
		lo, hi, ok := root.Bounds()
		if !ok || lo[2] != tc.z || hi[2] != tc.z {
			t.Fatalf("pose bounds %v %v", lo, hi)
		}
		hit, ok := s.Raycast(0, 0, 1)
		if !ok || math.Abs(float64(hit.Distance+tc.z-4)) > 1e-5 {
			t.Fatalf("raycast at %g: %v", tc.sec, hit)
		}
	}
	if parts[0].Geometry.point(0)[2] != .5 {
		t.Fatal("cache modified the starting pose")
	}
}

func TestUSDCacheCombined(t *testing.T) {
	// Blend shape crossings must not restart the point animation or replace
	// the skeletal channel. Skinning moves the final blended position.
	sheet := strings.Replace(skelSheet, `point3f[] points=[(0,0,0),(1,0,0),(1,1,0),(0,1,0)]`,
		`point3f[] points.timeSamples={0:[(0,0,0),(1,0,0),(1,1,0),(0,1,0)],24:[(0,0,2),(1,0,2),(1,1,2),(0,1,2)]}
 uniform token[] skel:blendShapes=["Lift"]
 rel skel:blendShapeTargets=</Rig/Parts/Sheet/Lift>
 def BlendShape "Lift" {
  int[] pointIndices=[0]
  vector3f[] offsets=[(1,0,0)]
  uniform vector3f[] inbetweens:Half=[(.25,0,0)] (weight=.5)
 }`, 1)
	sheet = strings.Replace(sheet, `def SkelAnimation "Anim" {`, `def SkelAnimation "Anim" {
 uniform token[] blendShapes=["Lift"]
 float[] blendShapeWeights.timeSamples={0:[0],24:[1]}`, 1)
	root, parts := usdSkelModel(t, sheet)
	verify := func(o *Object) {
		if !o.Mixer.Play(0) {
			t.Fatal("missing clip")
		}
		o.Mixer.Seek(.75)
		n := 0
		o.Visit(func(p *Object) {
			if p.Geometry == nil {
				return
			}
			if got := p.posed().point(0); !got.ApproxEqual(Vec3{.625, .1875, 1.5}) {
				t.Fatalf("wrong combined pose: %v", got)
			}
			n++
		})
		if n != 1 {
			t.Fatal("missing shape")
		}
	}
	if len(parts[0].Weights) != 3 {
		t.Fatal(parts[0].Weights)
	}
	verify(root)
	var buf bytes.Buffer
	if err := root.WriteSceneGLB(&buf); err != nil {
		t.Fatal(err)
	}
	saved, err := DecodeGLB(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	verify(saved)
}

func TestUSDCachePrimitives(t *testing.T) {
	root, parts := usdSkelModel(t, `#usda 1.0
(metersPerUnit=1)
def BasisCurves "Path" {
 token type="linear"
 int[] curveVertexCounts=[3]
 point3f[] points.timeSamples={0:[(0,0,0),(1,0,0),(2,0,0)],24:[(0,0,0),(1,1,0),(2,0,0)]}
}
def Points "Spray" {
 point3f[] points.timeSamples={0:[(0,0,0)],24:[(1,2,3)]}
}`)
	root.Mixer.Seek(.5)
	if len(parts) != 2 || parts[0].posed().point(1) != (Vec3{1, .5, 0}) || parts[1].posed().point(0) != (Vec3{.5, 1, 1.5}) {
		t.Fatal("point or curve interpolation failed")
	}
	if !parts[0].Geometry.expandTargets() || !parts[1].Geometry.expandTargets() {
		t.Fatal("expected GPU expansion")
	}
}

func TestWideMorphCubicAndDenseFallback(t *testing.T) {
	const n = 40
	src := sample(t, func(doc *gltf.Document) {
		prim := doc.Meshes[0].Primitives[0]
		data := make([]float32, 6*n)
		for i := range n {
			prim.Targets = append(prim.Targets, gltf.PrimitiveAttributes{"POSITION": modeler.WritePosition(doc, [][3]float32{{1, 0, 0}, {}, {}})})
			data[4*n+i] = 1
		}
		doc.Animations = []*gltf.Animation{{
			Channels: []*gltf.AnimationChannel{{Target: gltf.AnimationChannelTarget{Node: gltf.Index(0), Path: gltf.TRSWeights}}},
			Samplers: []*gltf.AnimationSampler{{Input: modeler.WriteAccessor(doc, gltf.TargetNone, []float32{0, 1}), Output: modeler.WriteAccessor(doc, gltf.TargetNone, data), Interpolation: gltf.InterpolationCubicSpline}},
		}}
	})
	root, err := DecodeGLB(src)
	if err != nil {
		t.Fatal(err)
	}
	root.Mixer.Play(0)
	root.Mixer.Seek(.5)
	var o *Object
	root.Visit(func(p *Object) {
		if p.Geometry != nil {
			o = p
		}
	})
	if o == nil || o.Weights[n-1] != .5 {
		t.Fatal("truncated cubic spline")
	}
	s := New().Scene()
	s.Add(root)
	ref := o.Geometry
	other := Mesh(ref, o.Material)
	other.Weights = make([]float32, n)
	other.Weights[n-1] = 1
	s.Add(other)
	for _, x := range []float32{.5, 1, 0} {
		o.Weights[n-1] = x
		count := 0
		s.renderItems(func(d drawItem, pose *Geometry) {
			count++
			if d.object == o {
				if pose == nil || pose.point(0)[0] != 19.5+x || d.geometry == ref {
					t.Fatal("dense CPU pose lost weights or reused the shared GPU base")
				}
			} else if pose != nil || d.geometry != ref {
				t.Fatal("sparse instance missed the GPU path")
			}
		})
		if count != 2 {
			t.Fatal(count)
		}
	}
	clear(o.Weights)
	o.Weights[n-1] = 1
	s.renderItems(func(d drawItem, pose *Geometry) {
		if pose != nil || d.geometry != ref {
			t.Fatal("did not return to sparse GPU path")
		}
	})
}

func checkUSDCachedGLB(t *testing.T, src string, check func(*Object)) {
	t.Helper()
	root, _ := usdSkelModel(t, src)
	check(root)
	var b bytes.Buffer
	if err := root.WriteSceneGLB(&b); err != nil {
		t.Fatal(err)
	}
	saved, err := DecodeGLB(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if saved.Mixer == nil || !saved.Mixer.Play(0) {
		t.Fatal("lost cache animation")
	}
	check(saved)
}

func TestUSDCacheTopology(t *testing.T) {
	const src = `#usda 1.0
 (metersPerUnit=1)
 def Mesh "Patch" {
 uniform token subdivisionScheme="none"
 point3f[] points.timeSamples={
  0:[(0,0,0),(1,0,0),(1,1,0)],
  12:[(0,0,1),(1,0,1),(1,1,1)],
  24:[(0,0,2),(1,0,2),(1,1,2),(0,1,2)],
  48:[(0,0,4),(1,0,4),(1,1,4),(0,1,4)]
 }
 int[] faceVertexCounts.timeSamples={0:[3],24:[3,3],36:[3]}
 int[] faceVertexIndices.timeSamples={0:[0,1,2],24:[0,1,2,0,2,3],36:[0,1,3],48:[0,2,3]}
 }`
	checkUSDCachedGLB(t, src, func(root *Object) {
		for _, tc := range []struct {
			t, z float32
			n    int
		}{{0, 0, 1}, {.25, .5, 1}, {.5, 1, 1}, {.75, 1, 1}, {1, 2, 2}, {1.25, 2.5, 2}, {1.5, 3, 1}, {1.75, 3.5, 1}, {2, 4, 1}, {.125, .25, 1}} {
			root.Mixer.Seek(tc.t)
			total := 0
			root.walk(root.parentMatrix(), true, func(d drawItem) {
				g := d.object.posed()
				if g.Triangles() != tc.n || g.point(0)[2] != tc.z {
					t.Fatalf("at %g got %d triangles, z=%g", tc.t, g.Triangles(), g.point(0)[2])
				}
				if tc.t == 2 && g.point(g.indices[1])[1] != 1 {
					t.Fatal("missed final topology key")
				}
				total++
			})
			if total != 1 {
				t.Fatalf("time %g has %d visible meshes", tc.t, total)
			}
		}
	})
}

func TestUSDCacheEmptyPointIntervals(t *testing.T) {
	checkUSDCachedGLB(t, `#usda 1.0
 (metersPerUnit=1)
 def Points "Droplets" {
 point3f[] points.timeSamples={0:[],6:[(0,0,0)],12:[(1,0,0)],18:[],24:[(1,1,1),(2,2,2)]}
 }`, func(root *Object) {
		for sec, n := range map[float32]int{0: 0, .125: 0, .25: 1, .375: 1, .5: 1, .75: 0, .875: 0, 1: 2} {
			root.Mixer.Seek(sec)
			got := 0
			root.walk(root.parentMatrix(), true, func(d drawItem) { got += d.geometry.Points() })
			if got != n {
				t.Fatalf("%d points at %g, want %d", got, sec, n)
			}
		}
	})
}

func TestUSDCacheUVAndColor(t *testing.T) {
	checkUSDCachedGLB(t, `#usda 1.0
 (metersPerUnit=1)
 def Mesh "Patch" {
 uniform token subdivisionScheme="none"
 point3f[] points=[(0,0,0),(1,0,0),(0,1,0)]
 int[] faceVertexCounts=[3]
 int[] faceVertexIndices=[0,1,2]
 texCoord2f[] primvars:st.timeSamples={0:[(0,0),(1,0),(0,1)],24:[(.5,0),(1.5,0),(.5,1)]}
 texCoord2f[] primvars:st1.timeSamples={0:[(0,.25)],24:[(0,.75)]}
 color3f[] primvars:displayColor.timeSamples={0:[(1,0,0)],24:[(0,0,1)]}
 float[] primvars:displayOpacity.timeSamples={0:[1],24:[.5]}
 }`, func(root *Object) {
		root.Mixer.Seek(.5)
		root.walk(root.parentMatrix(), true, func(d drawItem) {
			g := d.object.posed()
			if g.vertices[6] != .25 || g.uv1[0][1] != .5 || g.colors[0] != ([4]float32{.5, 0, .5, .75}) || !d.mat.Blend {
				t.Fatalf("wrong animated attributes: %v %v %v blend=%v", g.vertices[6], g.uv1, g.colors, d.mat.Blend)
			}
		})
	})
}

func TestUSDCacheLongClip(t *testing.T) {
	var src strings.Builder
	src.WriteString(`#usda 1.0
 (metersPerUnit=1 timeCodesPerSecond=16)
 def Points "Marker" {
 point3f[] points.timeSamples={`)
	for i := 0; i <= 600; i++ {
		fmt.Fprintf(&src, "%d:[(%d,0,0)],\n", i, i)
	}
	src.WriteString("}\n}")
	checkUSDCachedGLB(t, src.String(), func(root *Object) {
		for _, frame := range []float32{0, 63.5, 64, 64.5, 127, 128, 511, 512, 512.5, 599.5, 600, 4.25} {
			root.Mixer.Seek(frame / 16)
			count := 0
			root.walk(root.parentMatrix(), true, func(d drawItem) {
				if x := d.object.posed().point(0)[0]; x != frame {
					t.Fatalf("frame %g gave x=%g", frame, x)
				}
				count++
			})
			if count != 1 {
				t.Fatalf("frame %g visible copies %d", frame, count)
			}
		}
	})
}
