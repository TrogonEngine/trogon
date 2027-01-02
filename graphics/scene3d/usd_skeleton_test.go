package scene3d

import (
	"strings"
	"testing"
)

const skelIdentity = `((1,0,0,0),(0,1,0,0),(0,0,1,0),(0,0,0,1))`
const skelSheet = `#usda 1.0
(
    metersPerUnit=1
    startTimeCode=0
    endTimeCode=24
    timeCodesPerSecond=24
)
def SkelRoot "Rig" {
 def Xform "Parts" {
  rel skel:skeleton=</Rig/S>
  def Mesh "Sheet" {
 uniform token subdivisionScheme="none"
   point3f[] points=[(0,0,0),(1,0,0),(1,1,0),(0,1,0)]
   int[] faceVertexCounts=[3,3]
   int[] faceVertexIndices=[0,1,2,0,2,3]
   texCoord2f[] primvars:st=[(0,0),(1,0),(1,1),(.1,.1),(1,1),(0,1)] (interpolation="faceVarying")
   int[] primvars:skel:jointIndices=[0,1,1,0] (interpolation="vertex" elementSize=2)
   int[] primvars:skel:jointIndices:indices=[1,0,0,1]
   float[] primvars:skel:jointWeights=[3,1,1,1] (interpolation="vertex" elementSize=2)
   int[] primvars:skel:jointWeights:indices=[0,1,1,0]
  }
 }
 def Skeleton "S" {
  uniform token[] joints=["Root","Still"]
  uniform matrix4d[] bindTransforms=[` + skelIdentity + `,` + skelIdentity + `]
  rel skel:animationSource=</Rig/Anim>
 }
 def SkelAnimation "Anim" {
  uniform token[] joints=["Root"]
  float3[] translations.timeSamples={0:[(0,0,0)],24:[(0,1,0)]}
  quatf[] rotations=[(1,0,0,0)]
  half3[] scales=[(1,1,1)]
 }
}`

func usdSkelModel(t *testing.T, source string) (*Object, []*Object) {
	t.Helper()
	root, err := DecodeUSD(t.Context(), []byte(source), nil)
	if err != nil {
		t.Fatal(err)
	}
	if root.Mixer == nil || !root.Mixer.Play(0) {
		t.Fatal("missing clip")
	}
	var parts []*Object
	root.Visit(func(o *Object) {
		if o.Geometry != nil {
			parts = append(parts, o)
		}
	})
	return root, parts
}

func TestUSDSkelIndexedSeams(t *testing.T) {
	root, parts := usdSkelModel(t, skelSheet)
	root.Mixer.Seek(1)
	if len(parts) != 1 {
		t.Fatal(len(parts))
	}
	o := parts[0]
	g := o.posed()
	origin := 0
	for i := range len(g.vertices) / stride {
		p := o.Geometry.point(uint32(i))
		if p == (Vec3{}) {
			origin++
		}
		want := p
		want[1] += .25 + .25*p[0]
		if got := g.point(uint32(i)); got != want {
			t.Fatalf("point %v moved to %v, want %v", p, got, want)
		}
	}
	if origin != 2 {
		t.Fatal("UV seam did not duplicate the shared origin")
	}
}

func TestUSDSkelStrongestWeights(t *testing.T) {
	s := usdInfluences{
		indices: usdAttr{values: []float64{1, 2, 3, 4, 5, 0, 5}, width: 7},
		weights: usdAttr{values: []float64{2, 2, 2, 2, 1, 3, 2}, width: 7},
		remap:   []int{5, 4, 3, 2, 1, 0},
	}
	got, err := s.at(0)
	if err != nil || got.Joints != ([4]uint16{0, 5, 4, 3}) || got.Weights != ([4]float32{.3, .3, .2, .2}) {
		t.Fatalf("unexpected influence %v, %v", got, err)
	}
}

func TestUSDSkelIndependentReferences(t *testing.T) {
	source := `#usda 1.0
(metersPerUnit=1)
class "Library" {
 def SkelRoot "R" {
  def Cube "Body" {
   rel skel:skeleton=</Library/R/Skel>
   int[] primvars:skel:jointIndices=[0] (interpolation="constant")
   float[] primvars:skel:jointWeights=[1] (interpolation="constant")
  }
  def Skeleton "Skel" {
   uniform token[] joints=["Base"]
   uniform matrix4d[] bindTransforms=[` + skelIdentity + `]
  }
 }
}
def SkelRoot "A" (references=</Library/R>) {
 rel skel:animationSource=</Up>
}
def SkelRoot "B" (references=</Library/R>) {
 rel skel:animationSource=</Down>
 double3 xformOp:translate=(3,0,0)
 uniform token[] xformOpOrder=["xformOp:translate"]
}
def SkelAnimation "Up" {
 uniform token[] joints=["Base"]
 float3[] translations.timeSamples={0:[(0,0,0)],24:[(0,2,0)]}
 quatf[] rotations=[(1,0,0,0)]
 half3[] scales=[(1,1,1)]
}
def SkelAnimation "Down" {
 uniform token[] joints=["Base"]
 float3[] translations.timeSamples={0:[(0,0,0)],24:[(0,-2,0)]}
 quatf[] rotations=[(1,0,0,0)]
 half3[] scales=[(1,1,1)]
}`
	root, parts := usdSkelModel(t, source)
	if len(parts) != 2 || parts[0].Geometry != parts[1].Geometry || parts[0].skin.joints[0] == parts[1].skin.joints[0] {
		t.Fatal("expected shared geometry and independent skeletons")
	}
	root.Mixer.Seek(.5)
	for i, o := range parts {
		v := o.world().Mul4x1(o.posed().point(0).Vec4(1)).Vec3()
		delta := v.Sub(o.Geometry.point(0))
		if delta != (Vec3{float32(3 * i), float32(1 - 2*i), 0}) {
			t.Fatalf("instance %d moved by %v", i, delta)
		}
	}
}

const skelBlend = `#usda 1.0
(metersPerUnit=1)
def SkelRoot "Faces" {
 rel skel:animationSource=</Faces/Act>
 def Mesh "Patch" {
 uniform token subdivisionScheme="none"
  point3f[] points=[(0,0,0),(1,0,0),(0,1,0)]
  int[] faceVertexIndices=[0,1,2]
  int[] faceVertexCounts=[3]
  uniform token[] skel:blendShapes=["A"]
  rel skel:blendShapeTargets=</Faces/Patch/A>
  def BlendShape "A" {
   int[] pointIndices=[1]
   vector3f[] offsets=[(0,0,4)]
   vector3f[] normalOffsets=[(1,0,0)]
   uniform vector3f[] inbetweens:Half=[(0,2,0)] (weight=.5)
   uniform vector3f[] inbetweens:Half:normalOffsets=[(0,1,0)]
  }
 }
 def SkelAnimation "Act" {
  uniform token[] blendShapes=["B","A"]
  float[] blendShapeWeights.timeSamples={0:[1,0],24:[0,1],48:[1,0]}
 }
}`

func TestUSDSkelBlendOnly(t *testing.T) {
	root, parts := usdSkelModel(t, skelBlend)
	o := parts[0]
	if o.skin != nil || len(o.Geometry.morphs) != 2 || o.Geometry.morphs[0].Normal[1] != ([3]float32{0, 1, 0}) || o.Geometry.morphs[1].Normal[1] != ([3]float32{1, 0, 0}) {
		t.Fatal("missing blend shape normals")
	}
	for sec, want := range map[float32]Vec3{0: {1, 0, 0}, .25: {1, 1, 0}, .5: {1, 2, 0}, .75: {1, 1, 2}, 1: {1, 0, 4}, 1.5: {1, 2, 0}, 2: {1, 0, 0}} {
		root.Mixer.Seek(sec)
		g := o.posed()
		if g.point(1) != want || g.point(0) != (Vec3{}) || g.point(2) != (Vec3{0, 1, 0}) {
			t.Fatalf("pose %g at %g, expected %g", g.point(1), sec, want)
		}
	}
}

func TestUSDSkelInvalid(t *testing.T) {
	for _, tc := range []struct{ input, from, to string }{
		{skelSheet, "</Rig/S>", "</Rig/Anim>"},
		{skelSheet, "</Rig/Anim>", "</Missing>"},
		{skelSheet, "primvars:skel:jointWeights=", "ignored="},
		{skelSheet, "[0,1,1,0] (", "[2,1,1,0] ("},
		{skelSheet, "[3,1,1,1]", "[-3,1,1,1]"},
		{skelSheet, "[3,1,1,1]", "[0,0,1,1]"},
		{skelSheet, "elementSize=2", "elementSize=0"},
		{skelSheet, "elementSize=2", "elementSize=1"},
		{skelSheet, "[1,0,0,1]", "[1,2,0,1]"},
		{skelSheet, "[1,0,0,1]", "[1,0,0]"},
		{skelSheet, `"Root","Still"`, `"Root","Root"`},
		{skelSheet, `"Root","Still"`, `"Root/Tip","Root"`},
		{skelSheet, "(1,0,0,0)", "(0,0,0,0)"},
		{skelSheet, "24:[(0,1,0)]", "24:[]"},
		{skelSheet, "def Mesh", "token primvars:skel:skinningMethod=\"unknownMethod\"\n def Mesh"},
		{skelBlend, "pointIndices=[1]", "pointIndices=[3]"},
		{skelBlend, "offsets=[(0,0,4)]", "offsets=[]"},
		{skelBlend, "weight=.5", "weight=1"},
		{skelBlend, "24:[0,1]", "24:[0]"},
		{skelBlend, "</Faces/Patch/A>", "</Faces/Patch>"},
	} {
		data := strings.Replace(tc.input, tc.from, tc.to, 1)
		if _, err := DecodeUSD(t.Context(), []byte(data), nil); err == nil || data == tc.input {
			t.Errorf("expected rejection for %s -> %s", tc.from, tc.to)
		}
	}
}
