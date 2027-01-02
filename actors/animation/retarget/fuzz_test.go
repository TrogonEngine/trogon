package retarget_test

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/actors/animation/retarget"
)

// FuzzMapping: any mapping is refused or gives finite poses that keep the
// target's bones rigid.
func FuzzMapping(f *testing.F) {
	s, d := human().build(f), giant().build(f)
	var good []byte
	for _, p := range auto(f, s, d) {
		good = append(good, byte(p.Bone), byte(p.Source), byte(p.Target))
	}
	f.Add(good, float32(0))
	f.Add(good[3:], float32(2))
	f.Add([]byte{0, 1, 1, 0, 1, 2, 2, 5, 5}, float32(1))
	f.Add([]byte{255, 255, 255}, float32(-1))
	pose := play(animate(f, s, "dance", 8, false, chestOf(3, dance)), 0, 5)
	bind := bindPose(d)
	f.Fuzz(func(t *testing.T, b []byte, scale float32) {
		var m retarget.Mapping
		for i := 0; i+2 < len(b); i += 3 {
			m = append(m, retarget.Pair{Bone: retarget.Bone(b[i]), Source: int(int8(b[i+1])), Target: int(int8(b[i+2]))})
		}
		r, err := retarget.New(s, d, m, retarget.Options{Scale: scale})
		if err != nil {
			return
		}
		if scale > 1e3 || r.Scale() <= 0 {
			return
		}
		var p retarget.Plant
		out := make([]mgl32.Mat4, len(d.Joints))
		r.PosePlanted(&p, retarget.Step{Ticks: 1}, pose, out, nil)
		moved := map[int]bool{}
		for _, p := range m {
			moved[p.Target] = p.Bone == retarget.Root || p.Bone == retarget.Hips
		}
		for i, j := range d.Joints {
			for _, x := range out[i] {
				if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
					t.Fatalf("%s: %v", d.Names[i], out[i])
				}
			}
			if j.Parent < 0 || moved[i] {
				continue
			}
			want, got := at(bind[i]).Sub(at(bind[j.Parent])).Len(), at(out[i]).Sub(at(out[j.Parent])).Len()
			if math.Abs(float64(want-got)) > 1e-4*float64(1+at(out[i]).Len()) {
				t.Fatalf("%s is %g from its parent, want %g", d.Names[i], got, want)
			}
		}
	})
}

// FuzzIdentify: names are arbitrary text. No joint plays two bones and none is
// lost.
func FuzzIdentify(f *testing.F) {
	f.Add("mixamorig:Hips", "Left_Hand", "DEF-spine.001")
	f.Add("spine", "J_Bip_L_", "\xff\x00")
	f.Fuzz(func(t *testing.T, a, b, c string) {
		s := retarget.Skeleton{Names: []string{a, b, c, a}}
		for i := range s.Names {
			s.Joints = append(s.Joints, anim.Joint{Parent: i - 1, Bind: anim.Identity()})
		}
		m := retarget.Identify(s)
		seen := make([]int, len(s.Names))
		for x := range 256 {
			for _, j := range m.Joints(retarget.Bone(x)) {
				seen[j]++
			}
		}
		for _, j := range m.Unused {
			seen[j]++
		}
		for j, n := range seen {
			if n != 1 {
				t.Fatalf("%q counted %d times", s.Names[j], n)
			}
		}
	})
}
