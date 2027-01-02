package retarget_test

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/actors/animation/retarget"
)

// giant has longer legs than the source, split differently at the knee, so
// turning its joints alike drags the feet.
func giant() body {
	b := human()
	b.legs, b.arms, b.shin, b.roll, b.twists = 1.3, .8, .4, .5, true
	return b
}

// drift plays a baked walk and returns the largest horizontal movement of
// either ankle over the ground in the middle of its stance. travel is the
// target's motion per tick that the clip leaves out.
func drift(t *testing.T, d retarget.Skeleton, pose func(tick float32) []mgl32.Mat4, travel float32) (worst, height float32) {
	t.Helper()
	for i, side := range []string{"Left", "Right"} {
		foot := find(t, d, side+"Foot")
		rest := at(bindPose(d)[foot])[1]
		var first mgl32.Vec3
		started := false
		for tick := float32(0); tick <= cycle; tick += .5 {
			u := math.Mod(float64(tick/cycle+.5*float32(i)), 1)
			if u < .08 || u > .56 {
				started = false
				continue
			}
			p := at(pose(tick)[foot]).Add(mgl32.Vec3{0, 0, travel * tick})
			if !started {
				first, started = p, true
			}
			worst = max(worst, mgl32.Vec3{p[0] - first[0], 0, p[2] - first[2]}.Len())
			height = max(height, float32(math.Abs(float64(p[1]-rest))))
		}
	}
	return worst, height
}

func TestPlantedWalk(t *testing.T) {
	s, d := human().build(t), giant().build(t)
	r := mustNew(t, s, d, retarget.Options{})
	for name, moving := range map[string]bool{"root motion": true, "in place": false} {
		t.Run(name, func(t *testing.T) {
			src := animate(t, s, "walk", cycle, true, chestOf(3, walk(moving)))
			o := retarget.BakeOptions{}
			var travel float32
			if !moving {
				o.Travel = mgl32.Vec3{0, 0, stride / cycle}
				travel = r.Scale() * stride / cycle
			}
			bake := func(plant bool) (*anim.Rig, retarget.Baked) {
				o.Plant = plant
				out, reports, err := r.Bake(src, []retarget.BakeOptions{o})
				if err != nil {
					t.Fatal(err)
				}
				return out, reports[0]
			}
			plain, _ := bake(false)
			before, _ := drift(t, d, func(k float32) []mgl32.Mat4 { return play(plain, 0, k) }, travel)
			if before < .02 {
				t.Fatalf("the plain clip slides only %g: the test proves nothing", before)
			}
			out, report := bake(true)
			after, height := drift(t, d, func(k float32) []mgl32.Mat4 { return play(out, 0, k) }, travel)
			t.Logf("slide %.1f mm plain, %.2f mm planted, height error %.2f mm, report %+v", before*1000, after*1000, height*1000, report)
			if after > .01 || height > .01 {
				t.Errorf("planted feet slide %g and leave the floor by %g", after, height)
			}
			for side, f := range report.Feet {
				if f.Contacts != 1 || f.Ticks < .45*cycle || f.Ticks > .65*cycle || f.Max > .01 || f.Plain < before/2 || after > f.Max+.001 {
					t.Errorf("foot %d: %+v", side, f)
				}
			}
			// The seam: both ends are the same pose, one cycle apart.
			a, b := play(out, 0, 0), play(out, 0, cycle)
			gap := at(b[1]).Sub(at(a[1]))
			for i := 1; i < len(a); i++ {
				if x := at(b[i]).Sub(at(a[i])).Sub(gap).Len(); x > .003 {
					t.Errorf("seam moves %s by %g", d.Names[i], x)
				}
			}
			// Nothing pops: the correction adds little speed.
			foot := find(t, d, "LeftFoot")
			for k := float32(1); k <= cycle; k++ {
				x := at(play(out, 0, k)[foot]).Sub(at(play(out, 0, k-1)[foot])).Len()
				y := at(play(plain, 0, k)[foot]).Sub(at(play(plain, 0, k-1)[foot])).Len()
				if x > y+.02 {
					t.Errorf("foot jumps %g at tick %g, %g without planting", x, k, y)
				}
			}
			// Bones keep their length and knees bend forward.
			bind := bindPose(d)
			for k := float32(0); k <= cycle; k += 4 {
				m := play(out, 0, k)
				for i, j := range d.Joints {
					if j.Parent > 0 && i > 1 {
						if x := at(m[i]).Sub(at(m[j.Parent])).Len() - at(bind[i]).Sub(at(bind[j.Parent])).Len(); math.Abs(float64(x)) > 1e-5 {
							t.Fatalf("%s stretched by %g", d.Names[i], x)
						}
					}
				}
				hip, knee, ankle := at(m[find(t, d, "LeftUpLeg")]), at(m[find(t, d, "LeftLeg")]), at(m[foot])
				if mid := hip.Add(ankle).Mul(.5); knee[2] < mid[2]-.08 {
					t.Errorf("tick %g: knee bends backwards: %v %v %v", k, hip, knee, ankle)
				}
			}
		})
	}
}

// At runtime the character may walk a curve that the clip knows nothing about.
func TestPlantedLiveOnACurve(t *testing.T) {
	s, d := human().build(t), giant().build(t)
	r := mustNew(t, s, d, retarget.Options{})
	src := animate(t, s, "walk", cycle, true, chestOf(3, walk(false)))
	foot := find(t, d, "LeftFoot")
	const turn = .004
	speed := r.Scale() * stride / cycle
	measure := func(planted bool) (worst float32, slide retarget.Slide) {
		var p retarget.Plant
		var first mgl32.Vec3
		var started bool
		world, yaw := mgl32.Vec3{}, float32(0)
		model := make([]mgl32.Mat4, len(d.Joints))
		for k := range 4 * cycle {
			step := retarget.Step{}
			if k > 0 {
				step = retarget.Step{Ticks: 1, Move: mgl32.Vec3{0, 0, speed}, Turn: turn}
				world = world.Add(mgl32.QuatRotate(yaw, mgl32.Vec3{0, 1, 0}).Rotate(step.Move))
				yaw += turn
			}
			pose := play(src, 0, float32(k%cycle))
			if planted {
				r.PosePlanted(&p, step, pose, model, nil)
			} else {
				r.Pose(pose, model, nil)
			}
			if u := float64(k%cycle) / cycle; u < .08 || u > .56 {
				started = false
				continue
			}
			at := world.Add(mgl32.QuatRotate(yaw, mgl32.Vec3{0, 1, 0}).Rotate(at(model[foot])))
			if !started {
				first, started = at, true
			}
			worst = max(worst, mgl32.Vec3{at[0] - first[0], 0, at[2] - first[2]}.Len())
		}
		return worst, p.Slide(0)
	}
	before, _ := measure(false)
	after, slide := measure(true)
	t.Logf("slide %.1f mm plain, %.2f mm planted, %+v", before*1000, after*1000, slide)
	if before < .02 || after > .01 || slide.Contacts != 4 || slide.Max > .01 || slide.Plain < .03 {
		t.Fatal(before, after, slide)
	}
}

// A foot that cannot reach its mark reports the slide that remains.
func TestUnreachablePlantIsReported(t *testing.T) {
	s := human().build(t)
	r := mustNew(t, s, s, retarget.Options{})
	foot := find(t, s, "LeftFoot")
	// The character glides forward while the source stands still with straight
	// legs, slower than the contact limit.
	var p retarget.Plant
	src, dst := bindPose(s), make([]mgl32.Mat4, len(s.Joints))
	for k := range 40 {
		r.PosePlanted(&p, retarget.Step{Ticks: 1, Move: mgl32.Vec3{0, 0, .004}}, src, dst, nil)
		if x := at(dst[foot]).Sub(at(dst[find(t, s, "LeftUpLeg")])).Len(); x > .9 {
			t.Fatalf("leg stretched to %g at tick %d", x, k)
		}
	}
	if f := p.Slide(0); f.Contacts != 1 || f.Plain < .13 || f.Max < 1e-4 || f.Max > f.Plain {
		t.Fatalf("%+v", f)
	}
	// Moving on far enough lets go instead of dragging the leg behind.
	for range 60 {
		r.PosePlanted(&p, retarget.Step{Ticks: 1, Move: mgl32.Vec3{0, 0, .004}}, src, dst, nil)
	}
	if f := p.Slide(0); f.Contacts < 2 || f.Plain > .35 {
		t.Fatalf("%+v", f)
	}
}

// Rendering faster than 60 Hz must not read small steps as stillness.
func TestPlantAtHighFrameRates(t *testing.T) {
	s := human().build(t)
	src := animate(t, s, "walk", cycle, true, chestOf(3, walk(true)))
	r := mustNew(t, s, giant().build(t), retarget.Options{})
	dst := make([]mgl32.Mat4, len(giant().build(t).Joints))
	for _, step := range []float32{.125, .25, 1, 2} {
		var p retarget.Plant
		for k := float32(0); k <= cycle; k += step {
			r.PosePlanted(&p, retarget.Step{Ticks: step}, play(src, 0, k), dst, nil)
		}
		for side := range 2 {
			if f := p.Slide(side); f.Contacts < 1 || f.Contacts > 2 || f.Max > .01 || f.Ticks < .4*cycle || f.Ticks > .7*cycle {
				t.Errorf("step %g foot %d: %+v", step, side, f)
			}
		}
	}
}
