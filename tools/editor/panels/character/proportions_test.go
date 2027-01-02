package character

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestBoneLengthSharedAxis(t *testing.T) {
	bone := func(x, y float32) *Skeleton {
		return &Skeleton{
			index: map[string]int{"elbow": 1},
			Nodes: []RigNode{{Parent: -1}, {Joint: true, Name: "elbow", Bind: mgl32.Translate3D(x, y, 0)}},
		}
	}
	a := &Assembly{
		Skeletons: map[string]*Skeleton{"shirt": bone(3, 4), "body": bone(3, 4)},
		// An axial delta of (0.6,0.8,0) plus a perpendicular (0.4,-0.3,1).
		Offsets: map[string]JointOffset{"elbow": {Translation: [3]float32{1, .5, 1}}},
	}
	if got, ok := a.BoneLength("elbow"); !ok || math.Abs(got-120) > 1e-5 {
		t.Fatal(got, ok)
	}
	ambiguous := bone(3, 4)
	ambiguous.index["elbow"] = -1
	for _, s := range []*Skeleton{bone(0, 0), bone(4, 3), ambiguous} {
		a.Skeletons["shirt"] = s
		if _, ok := a.BoneLength("elbow"); ok {
			t.Fatal("accepted conflicting rest axes")
		}
	}
}

func TestBoneLengthUnavailable(t *testing.T) {
	e := open(t, project(t))
	n := e.Records()
	for _, name := range []string{"head", "missing"} {
		if _, ok := e.Assembly().BoneLength(name); ok || e.SetBoneLength(name, 125) == nil || n != e.Records() {
			t.Fatal("changed zero-length or missing bone", name)
		}
	}
}
