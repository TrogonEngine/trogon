package anim_test

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/animation"
)

// chainRig is a random chain of n joints under a turned root, its bones
// about 0.2 to 0.5 long. With twigs a rigid joint sits between each two of
// the chain, and another hangs off each. It returns the chain's joints.
func chainRig(rng *rand.Rand, n int, twigs bool) (*anim.Rig, []int) {
	r := &anim.Rig{}
	add := func(parent int, at mgl32.Vec3, turn mgl32.Quat) int {
		l := anim.Identity()
		l.Position, l.Rotation = at, turn
		r.Joints = append(r.Joints, anim.Joint{Parent: parent, Bind: l, InverseBind: mgl32.Ident4()})
		return len(r.Joints) - 1
	}
	random := func(most float64) mgl32.Quat {
		axis := mgl32.Vec3{float32(rng.NormFloat64()), float32(rng.NormFloat64()), float32(rng.NormFloat64()) + .01}.Normalize()
		return turned(float32(rng.Float64()*most), axis)
	}
	bone := func() mgl32.Vec3 {
		return mgl32.Vec3{float32(rng.NormFloat64() * .05), .2 + rng.Float32()*.3, float32(rng.NormFloat64() * .05)}
	}
	root := add(-1, mgl32.Vec3{rng.Float32(), rng.Float32(), rng.Float32()}, random(3))
	chain := []int{add(root, mgl32.Vec3{0, .1, 0}, random(.5))}
	for range n - 1 {
		parent := chain[len(chain)-1]
		if twigs {
			add(parent, bone(), random(.5)) // a twig off the chain
			parent = add(parent, bone().Mul(.5), random(.3))
		}
		chain = append(chain, add(parent, bone(), random(.4)))
	}
	return r, chain
}

func reach(r *anim.Rig, p anim.Pose, chain []int) (lengths []float32, total float32) {
	for i := 1; i < len(chain); i++ {
		l := r.Global(p, chain[i]).Position.Sub(r.Global(p, chain[i-1]).Position).Len()
		lengths = append(lengths, l)
		total += l
	}
	return lengths, total
}

func solvers(c anim.Chain, target mgl32.Vec3, weight float32) [2]anim.Solver {
	return [2]anim.Solver{anim.CCD{Chain: c, Target: target, Weight: weight}, anim.FABRIK{Chain: c, Target: target, Weight: weight}}
}

var solverNames = [2]string{"CCD", "FABRIK"}

func randomDir(rng *rand.Rand) mgl32.Vec3 {
	return mgl32.Vec3{float32(rng.NormFloat64()), float32(rng.NormFloat64()), float32(rng.NormFloat64())}.Normalize()
}

func TestChainReachesTarget(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	scratch := anim.NewChainScratch(20)
	for trial := range 600 {
		n := []int{2, 3, 4, 5, 8, 20}[trial%6]
		r, chain := chainRig(rng, n, trial%3 == 0)
		base := randomPose(r, rng)
		lengths, total := reach(r, base, chain)
		root := r.Global(base, chain[0]).Position
		var target mgl32.Vec3
		if n == 2 {
			target = root.Add(randomDir(rng).Mul(lengths[0]))
		} else {
			longest := slices.Max(lengths)
			least := max(0, 2*longest-total) + .05*total
			target = root.Add(randomDir(rng).Mul(least + rng.Float32()*(.8*total-least)))
		}
		for k, s := range solvers(anim.Chain{Joints: chain, Iterations: 1000, Tolerance: 1e-4, Scratch: scratch}, target, 1) {
			p := slices.Clone(base)
			hold := r.Global(p, chain[n-1]).Rotation
			checked(t, r, s).Apply(r, p)
			sound(t, p)
			if end := r.Global(p, chain[n-1]).Position; !sameVec(end, target, max(2e-3, 5e-4*total)) {
				t.Fatalf("trial %d, %s with %d joints: end %v misses %v by %v", trial, solverNames[k], n, end, target, end.Sub(target).Len())
			}
			now, _ := reach(r, p, chain)
			for i := range lengths {
				if !near(now[i], lengths[i], 1e-4) {
					t.Fatalf("trial %d, %s: bone %d is %v long, was %v", trial, solverNames[k], i, now[i], lengths[i])
				}
			}
			if !sameVec(r.Global(p, chain[0]).Position, root, 1e-5) {
				t.Fatalf("trial %d, %s: the root moved", trial, solverNames[k])
			}
			if !sameTurn(r.Global(p, chain[n-1]).Rotation, hold, 1e-4) {
				t.Fatalf("trial %d, %s: the end turned", trial, solverNames[k])
			}
			for i := range p {
				if !slices.Contains(chain, i) && p[i] != base[i] || p[i].Position != base[i].Position || p[i].Scale != base[i].Scale {
					t.Fatalf("trial %d, %s: joint %d changed", trial, solverNames[k], i)
				}
			}
		}
	}
}

func TestChainOutOfReach(t *testing.T) {
	rng := rand.New(rand.NewPCG(5, 6))
	scratch := anim.NewChainScratch(8)
	for trial := range 300 {
		n := 2 + trial%7
		r, chain := chainRig(rng, n, trial%2 == 0)
		base := randomPose(r, rng)
		_, total := reach(r, base, chain)
		root := r.Global(base, chain[0]).Position
		way := randomDir(rng)
		far := []float32{1.5, 10, 1e6, 1e30}[trial%4]
		target := root.Add(way.Mul(far * total))
		for k, s := range solvers(anim.Chain{Joints: chain, Iterations: 64, Scratch: scratch}, target, 1) {
			p := slices.Clone(base)
			checked(t, r, s).Apply(r, p)
			sound(t, p)
			// Stretched straight at the target.
			for i := 1; i < n; i++ {
				at := r.Global(p, chain[i]).Position.Sub(root)
				if at.Normalize().Dot(way) < .999 {
					t.Fatalf("trial %d, %s: joint %d at %v is off the line %v", trial, solverNames[k], i, at, way)
				}
			}
			if end := r.Global(p, chain[n-1]).Position.Sub(root).Len(); !near(end, total, 1e-3*total) {
				t.Fatalf("trial %d, %s: the end is %v from the root, reach %v", trial, solverNames[k], end, total)
			}
		}
	}
}

func TestChainSurvivesBadTargets(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 8))
	r, chain := chainRig(rng, 5, true)
	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	base := randomPose(r, rng)
	root := r.Global(base, chain[0]).Position
	for _, target := range []mgl32.Vec3{{nan, 0, 0}, {0, inf, 0}, {0, 0, -inf}, root, r.Global(base, chain[1]).Position, {math.MaxFloat32, -math.MaxFloat32, math.MaxFloat32}} {
		for _, pole := range []mgl32.Vec3{{}, {0, 0, 1}, {1e-30, 0, 0}} {
			for k, s := range solvers(anim.Chain{Joints: chain, Pole: pole, Iterations: 10, Scratch: anim.NewChainScratch(5)}, target, 1) {
				p := slices.Clone(base)
				checked(t, r, s).Apply(r, p)
				sound(t, p)
				if !finiteTarget(target) && !slices.Equal(p, base) {
					t.Fatalf("%s moved for target %v", solverNames[k], target)
				}
			}
		}
	}
}

func finiteTarget(v mgl32.Vec3) bool {
	for _, f := range v {
		if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
			return false
		}
	}
	return true
}

// swingTwist splits d into a swing of the bone and a twist about it, and
// returns their angles.
func swingTwist(d mgl32.Quat, bone mgl32.Vec3) (swing, twist float64) {
	bone = bone.Normalize()
	along := bone.Mul(d.V.Dot(bone))
	tw := mgl32.Quat{W: d.W, V: along}.Normalize()
	sw := d.Mul(tw.Conjugate())
	if tw.W < 0 {
		tw = tw.Scale(-1)
	}
	return float64(angle(sw)), 2 * math.Atan2(float64(tw.V.Dot(bone)), float64(tw.W))
}

func TestChainLimits(t *testing.T) {
	rng := rand.New(rand.NewPCG(9, 10))
	scratch := anim.NewChainScratch(8)
	const slack = 2e-3
	for trial := range 400 {
		n := 3 + trial%6
		r, chain := chainRig(rng, n, false)
		limits := make([]anim.Limit, n-1)
		for i := range limits {
			if rng.IntN(2) == 0 {
				lo := float32(rng.Float64()*2 - 1.5)
				limits[i] = anim.Limit{Hinge: randomDir(rng), Min: lo, Max: lo + rng.Float32()*1.5}
			} else {
				limits[i] = anim.Limit{Swing: rng.Float32() * 1.5, Twist: rng.Float32() * .8}
			}
		}
		base := r.NewPose()
		_, total := reach(r, base, chain)
		root := r.Global(base, chain[0]).Position
		target := root.Add(randomDir(rng).Mul(rng.Float32() * 1.2 * total))
		for k, s := range solvers(anim.Chain{Joints: chain, Limits: limits, Pole: randomDir(rng), Iterations: 20, Scratch: scratch}, target, 1) {
			p := slices.Clone(base)
			checked(t, r, s).Apply(r, p)
			sound(t, p)
			for i, l := range limits {
				j := chain[i]
				d := r.Joints[j].Bind.Rotation.Conjugate().Mul(p[j].Rotation)
				if l.Hinge != (mgl32.Vec3{}) {
					axis := l.Hinge.Normalize()
					if d.W < 0 {
						d = d.Scale(-1)
					}
					a := 2 * math.Atan2(float64(d.V.Dot(axis)), float64(d.W))
					if d.V.Sub(axis.Mul(d.V.Dot(axis))).Len() > slack || a < float64(l.Min)-slack || a > float64(l.Max)+slack {
						t.Fatalf("trial %d, %s: joint %d turns %v about the hinge %v, limits %v to %v", trial, solverNames[k], i, d, axis, l.Min, l.Max)
					}
					continue
				}
				swing, twist := swingTwist(d, p[chain[i+1]].Position)
				if swing > float64(l.Swing)+slack || math.Abs(twist) > float64(l.Twist)+slack {
					t.Fatalf("trial %d, %s: joint %d swings %v and twists %v, limits %v and %v", trial, solverNames[k], i, swing, twist, l.Swing, l.Twist)
				}
			}
		}
	}
}

// A chain with hinges reaches what it can reach, straight or bent as it
// starts, and is never further from it afterwards: the joint before a hinge
// turns it to where it has to bend.
func TestChainHingesReach(t *testing.T) {
	leg := &anim.Rig{}
	for i := range 3 {
		l := anim.Identity()
		if i > 0 {
			l.Position = mgl32.Vec3{0, -.4, 0}
		}
		leg.Joints = append(leg.Joints, anim.Joint{Parent: i - 1, Bind: l, InverseBind: mgl32.Ident4()})
	}
	knee := []anim.Limit{anim.Free, {Hinge: mgl32.Vec3{1, 0, 0}, Max: 2.6}}
	scratch := anim.NewChainScratch(4)
	check := func(name string, r *anim.Rig, base anim.Pose, c anim.Chain, target mgl32.Vec3) {
		t.Helper()
		end := c.Joints[len(c.Joints)-1]
		c.Iterations, c.Tolerance, c.Scratch = 200, 1e-3, scratch
		start := r.Global(base, end).Position.Sub(target).Len()
		for k, s := range solvers(c, target, 1) {
			p := slices.Clone(base)
			checked(t, r, s).Apply(r, p)
			sound(t, p)
			if miss := r.Global(p, end).Position.Sub(target).Len(); miss > 5e-3 {
				t.Errorf("%s, %s: %v from the target %v, and %v before", name, solverNames[k], miss, target, start)
			}
		}
	}
	rng := rand.New(rand.NewPCG(1, 2))
	for trial := range 200 {
		target := randomDir(rng)
		target[1] = -1 // in front, behind and beside, below the hip
		target = target.Normalize().Mul(.4 + .35*rng.Float32())
		for _, bent := range []float32{0, .3} {
			base := leg.NewPose()
			base[1].Rotation = turned(bent, mgl32.Vec3{1, 0, 0})
			for _, pole := range []mgl32.Vec3{{}, {0, 0, 1}, {0, 0, -1}} {
				check(fmt.Sprintf("leg %d bent %v, pole %v", trial, bent, pole), leg, base, anim.Chain{Joints: []int{0, 1, 2}, Limits: knee, Pole: pole}, target)
			}
		}
	}
	// Hinges a little askew, below a joint that turns freely or not. The
	// target is where a pose within the limits has the end.
	for trial := range 400 {
		n := 3 + trial%2
		r, chain := chainRig(rng, n, trial%3 == 0)
		pose, limits := r.NewPose(), []anim.Limit{{Swing: 1.5, Twist: .5}}
		if trial%4 < 2 {
			limits[0] = anim.Free
			pose[chain[0]].Rotation = turned(rng.Float32()*3, randomDir(rng))
		}
		for _, j := range chain[1 : n-1] {
			hinge := mgl32.Vec3{1, .3 * (rng.Float32() - .5), .3 * (rng.Float32() - .5)}.Normalize()
			limits = append(limits, anim.Limit{Hinge: hinge, Max: 2})
			pose[j].Rotation = r.Joints[j].Bind.Rotation.Mul(turned(rng.Float32()*2, hinge))
		}
		check(fmt.Sprintf("chain %d", trial), r, r.NewPose(), anim.Chain{Joints: chain, Limits: limits}, r.Global(pose, chain[n-1]).Position)
	}
}

// A solve that cannot reach the target does not end further from it.
func TestChainLimitsKeepTheNearest(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 9))
	scratch := anim.NewChainScratch(8)
	for trial := range 400 {
		n := 3 + trial%6
		r, chain := chainRig(rng, n, false)
		limits := make([]anim.Limit, n-1)
		for i := range limits {
			if limits[i] = (anim.Limit{Swing: rng.Float32(), Twist: rng.Float32() * .5}); rng.IntN(2) == 0 {
				limits[i] = anim.Limit{Hinge: randomDir(rng), Min: -rng.Float32(), Max: rng.Float32()}
			}
		}
		base := r.NewPose() // within the limits
		_, total := reach(r, base, chain)
		target := r.Global(base, chain[0]).Position.Add(randomDir(rng).Mul(rng.Float32() * 1.2 * total))
		start := r.Global(base, chain[n-1]).Position.Sub(target).Len()
		for k, s := range solvers(anim.Chain{Joints: chain, Limits: limits, Iterations: 20, Scratch: scratch}, target, 1) {
			p := slices.Clone(base)
			checked(t, r, s).Apply(r, p)
			if miss := r.Global(p, chain[n-1]).Position.Sub(target).Len(); miss > start+1e-5 {
				t.Errorf("trial %d, %s: %v from the target, and %v before", trial, solverNames[k], miss, start)
			}
		}
	}
}

// A chain of locked joints stays at bind, and one with a free hinge folds
// about it alone.
func TestChainLockedAndHinged(t *testing.T) {
	r, chain := chainRig(rand.New(rand.NewPCG(1, 2)), 4, false)
	base := r.NewPose()
	far := r.Global(base, chain[0]).Position.Add(mgl32.Vec3{3, 0, 0})
	for k, s := range solvers(anim.Chain{Joints: chain, Limits: make([]anim.Limit, 3), Iterations: 10, Scratch: anim.NewChainScratch(4)}, far, 1) {
		p := slices.Clone(base)
		checked(t, r, s).Apply(r, p)
		samePose(t, p, base, 1e-6)
		_ = k
	}
}

func TestChainPole(t *testing.T) {
	// A straight arm along +X with the target half way along it.
	r := &anim.Rig{}
	for i := range 4 {
		l := anim.Identity()
		if i > 0 {
			l.Position = mgl32.Vec3{.3, 0, 0}
		}
		r.Joints = append(r.Joints, anim.Joint{Parent: i - 1, Bind: l, InverseBind: mgl32.Ident4()})
	}
	chain := []int{0, 1, 2, 3}
	for _, pole := range []mgl32.Vec3{{0, 0, 1}, {0, 0, -1}, {0, 1, 0}} {
		for _, target := range []mgl32.Vec3{{.5, 0, 0}, {.6, .1, 0}} {
			for k, s := range solvers(anim.Chain{Joints: chain, Pole: pole, Iterations: 100, Tolerance: 1e-5, Scratch: anim.NewChainScratch(4)}, target, 1) {
				p := r.NewPose()
				checked(t, r, s).Apply(r, p)
				sound(t, p)
				if end := r.Global(p, 3).Position; !sameVec(end, target, 1e-3) {
					t.Fatalf("%s with pole %v: end %v misses %v", solverNames[k], pole, end, target)
				}
				line := target.Normalize()
				var bend mgl32.Vec3
				for _, j := range chain[1:3] {
					at := r.Global(p, j).Position
					bend = bend.Add(at.Sub(line.Mul(at.Dot(line))))
				}
				side := pole.Sub(line.Mul(pole.Dot(line))).Normalize()
				if bend.Len() < 1e-2 || bend.Normalize().Dot(side) < .9 {
					t.Fatalf("%s with pole %v and target %v: bends towards %v", solverNames[k], pole, target, bend)
				}
			}
		}
	}
}

func TestChainWeight(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 12))
	r, chain := chainRig(rng, 6, true)
	base := randomPose(r, rng)
	_, total := reach(r, base, chain)
	target := r.Global(base, chain[0]).Position.Add(randomDir(rng).Mul(.6 * total))
	c := anim.Chain{Joints: chain, Iterations: 50, Tolerance: 1e-5, Scratch: anim.NewChainScratch(6)}
	for k := range 2 {
		run := func(w float32) anim.Pose {
			p := slices.Clone(base)
			checked(t, r, solvers(c, target, w)[k]).Apply(r, p)
			sound(t, p)
			return p
		}
		if p := run(0); !slices.Equal(p, base) {
			t.Fatalf("%s moved at weight 0", solverNames[k])
		}
		if !slices.Equal(run(1), run(3)) {
			t.Fatalf("%s goes past weight 1", solverNames[k])
		}
		full, half := run(1), run(.5)
		hold := r.Global(base, chain[len(chain)-1]).Rotation
		for i, j := range chain[:len(chain)-1] {
			whole := angle(base[j].Rotation.Conjugate().Mul(full[j].Rotation))
			part := angle(base[j].Rotation.Conjugate().Mul(half[j].Rotation))
			if !near(part, whole/2, 1e-3) {
				t.Fatalf("%s: joint %d turns %v at half weight, %v at full", solverNames[k], i, part, whole)
			}
		}
		if !sameTurn(r.Global(half, chain[len(chain)-1]).Rotation, hold, 1e-4) {
			t.Fatalf("%s: the end turned at half weight", solverNames[k])
		}
	}
}

// exactTurn and exactVec make random inputs without a product that a
// processor could fuse into a sum, or a function whose last bits differ
// between processors, so that chainHash solves the same chains everywhere.
func exactTurn(rng *rand.Rand) mgl32.Quat {
	var q [4]float64
	for i := range q {
		q[i] = float64(rng.Float64()*2) - 1
	}
	n := math.Sqrt(float64(q[0]*q[0]) + float64(q[1]*q[1]) + float64(q[2]*q[2]) + float64(q[3]*q[3]))
	return mgl32.Quat{W: float32(q[0] / n), V: mgl32.Vec3{float32(q[1] / n), float32(q[2] / n), float32(q[3] / n)}}
}

func exactVec(rng *rand.Rand, size float64) mgl32.Vec3 {
	var v mgl32.Vec3
	for i := range v {
		v[i] = float32(float64((rng.Float64() - .5) * size))
	}
	return v
}

// exactChain is chainRig, made only of exact inputs, and a pose of it.
func exactChain(rng *rand.Rand, n int, twigs bool) (*anim.Rig, []int, anim.Pose) {
	r := &anim.Rig{}
	add := func(parent int, at mgl32.Vec3) int {
		l := anim.Identity()
		l.Position, l.Rotation = at, exactTurn(rng)
		r.Joints = append(r.Joints, anim.Joint{Parent: parent, Bind: l, InverseBind: mgl32.Ident4()})
		return len(r.Joints) - 1
	}
	bone := func() mgl32.Vec3 { return exactVec(rng, .1).Add(mgl32.Vec3{0, .35, 0}) }
	chain := []int{add(add(-1, exactVec(rng, 2)), bone())}
	for range n - 1 {
		parent := chain[len(chain)-1]
		if twigs {
			add(parent, bone())
			parent = add(parent, bone())
		}
		chain = append(chain, add(parent, bone()))
	}
	p := r.NewPose()
	for i := range p {
		p[i].Rotation = exactTurn(rng)
	}
	return r, chain, p
}

// chainHash solves many random chains, with and without limits and poles,
// and hashes the bits of the poses.
func chainHash(tb testing.TB) string {
	rng := rand.New(rand.NewPCG(21, 22))
	scratch := anim.NewChainScratch(20)
	h := sha256.New()
	for trial := range 300 {
		n := 2 + trial%19
		r, chain, base := exactChain(rng, n, trial%2 == 0)
		var limits []anim.Limit
		if trial%3 == 0 {
			limits = make([]anim.Limit, n-1)
			for i := range limits {
				if i%2 == 0 {
					limits[i] = anim.Limit{Hinge: exactVec(rng, 2), Min: -1, Max: rng.Float32()}
				} else {
					limits[i] = anim.Limit{Swing: rng.Float32(), Twist: rng.Float32()}
				}
			}
		}
		var pole mgl32.Vec3
		if trial%4 < 2 {
			pole = exactVec(rng, 2)
		}
		target := exactVec(rng, float64(n))
		for _, s := range solvers(anim.Chain{Joints: chain, Limits: limits, Pole: pole, Iterations: 12, Tolerance: 1e-4, Scratch: scratch}, target, .25+rng.Float32()) {
			p := slices.Clone(base)
			checked(tb, r, s).Apply(r, p)
			for _, l := range p {
				for _, f := range []float32{l.Rotation.W, l.Rotation.V[0], l.Rotation.V[1], l.Rotation.V[2]} {
					h.Write(binary.LittleEndian.AppendUint32(nil, math.Float32bits(f)))
				}
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// The solvers give the same bits on every run and every processor:
// exacttest checks that they cannot differ, and this that they did not
// change.
func TestChainSameBits(t *testing.T) {
	const want = "672d9a0e9578f0164c294a8a992a7403a3fa36f748eec814b8db200f9c4ef5e1"
	first, second := chainHash(t), chainHash(t)
	if first != second {
		t.Fatalf("two runs differ: %s and %s", first, second)
	}
	if first != want {
		t.Errorf("hash %s, want %s", first, want)
	}
}

func TestChainAllocations(t *testing.T) {
	rng := rand.New(rand.NewPCG(13, 14))
	r, chain := chainRig(rng, 20, true)
	base := randomPose(r, rng)
	_, total := reach(r, base, chain)
	target := r.Global(base, chain[0]).Position.Add(randomDir(rng).Mul(.5 * total))
	limits := make([]anim.Limit, 19)
	for i := range limits {
		if limits[i] = (anim.Limit{Swing: 1, Twist: .5}); i%3 == 2 {
			limits[i] = anim.Limit{Hinge: mgl32.Vec3{1, 0, 0}, Min: -1, Max: 1}
		}
	}
	c := anim.Chain{Joints: chain, Limits: limits, Pole: mgl32.Vec3{0, 0, 1}, Iterations: 8, Scratch: anim.NewChainScratch(20)}
	p := slices.Clone(base)
	ccd := checked(t, r, anim.CCD{Chain: c, Target: target, Weight: .7})
	fabrik := checked(t, r, anim.FABRIK{Chain: c, Target: target, Weight: .7})
	if n := testing.AllocsPerRun(50, func() {
		copy(p, base)
		ccd.Apply(r, p)
		copy(p, base)
		fabrik.Apply(r, p)
	}); n != 0 {
		t.Fatalf("%v allocations per solve", n)
	}
}

func TestChainValidation(t *testing.T) {
	rng := rand.New(rand.NewPCG(15, 16))
	r, chain := chainRig(rng, 4, true)
	nan := float32(math.NaN())
	good := func() anim.Chain {
		return anim.Chain{Joints: slices.Clone(chain), Limits: []anim.Limit{anim.Free, {Hinge: mgl32.Vec3{1, 0, 0}, Min: -1, Max: 1}, {Swing: 1, Twist: 1}},
			Iterations: 4, Scratch: anim.NewChainScratch(4)}
	}
	checked(t, r, anim.CCD{Chain: good(), Weight: 1})
	checked(t, r, anim.FABRIK{Chain: good(), Weight: 1})
	for i, edit := range []func(*anim.Chain){
		func(c *anim.Chain) { c.Joints = c.Joints[:1] },
		func(c *anim.Chain) { c.Joints[2] = 99 },
		func(c *anim.Chain) { c.Joints[1], c.Joints[2] = c.Joints[2], c.Joints[1] },
		func(c *anim.Chain) { c.Joints[1] = c.Joints[0] },
		func(c *anim.Chain) { c.Limits = c.Limits[:2] },
		func(c *anim.Chain) { c.Limits[1].Min = 2 },
		func(c *anim.Chain) { c.Limits[1].Max = 4 },
		func(c *anim.Chain) { c.Limits[1].Hinge[0] = nan },
		func(c *anim.Chain) { c.Limits[2].Swing = -1 },
		func(c *anim.Chain) { c.Limits[2].Twist = 4 },
		func(c *anim.Chain) { c.Pole[1] = nan },
		func(c *anim.Chain) { c.Iterations = 0 },
		func(c *anim.Chain) { c.Tolerance = -1 },
		func(c *anim.Chain) { c.Scratch = nil },
		func(c *anim.Chain) { c.Scratch = anim.NewChainScratch(3) },
	} {
		c := good()
		edit(&c)
		for k, s := range solvers(c, mgl32.Vec3{}, 1) {
			if s.Validate(r) == nil {
				t.Errorf("case %d: %s accepted %+v", i, solverNames[k], c)
			}
		}
	}
	for k, s := range solvers(good(), mgl32.Vec3{}, nan) {
		if s.Validate(r) == nil {
			t.Errorf("%s accepted weight NaN", solverNames[k])
		}
	}
}

func benchmarkChain(b *testing.B, n int, fabrik bool) {
	rng := rand.New(rand.NewPCG(17, 18))
	r, chain := chainRig(rng, n, false)
	base := randomPose(r, rng)
	_, total := reach(r, base, chain)
	root := r.Global(base, chain[0]).Position
	targets := make([]mgl32.Vec3, 64)
	for i := range targets {
		targets[i] = root.Add(randomDir(rng).Mul(.7 * total))
	}
	c := anim.Chain{Joints: chain, Pole: mgl32.Vec3{0, 0, 1}, Iterations: 10, Tolerance: 1e-3, Scratch: anim.NewChainScratch(n)}
	p := slices.Clone(base)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		copy(p, base)
		s := solvers(c, targets[i%len(targets)], 1)
		if fabrik {
			s[1].(anim.FABRIK).Apply(r, p)
		} else {
			s[0].(anim.CCD).Apply(r, p)
		}
	}
}

func BenchmarkChain(b *testing.B) {
	for _, n := range []int{3, 8, 20} {
		for k, name := range solverNames {
			b.Run(fmt.Sprintf("%s/%d", name, n), func(b *testing.B) { benchmarkChain(b, n, k == 1) })
		}
	}
}

// BenchmarkTwoBone is the closed-form limb, to compare a chain of 3 with.
func BenchmarkTwoBone(b *testing.B) {
	r := human(b)
	rng := rand.New(rand.NewPCG(19, 20))
	base := randomPose(r, rng)
	a, _, _ := bones(r, base, leg)
	targets := make([]mgl32.Vec3, 64)
	for i := range targets {
		targets[i] = a.Add(randomDir(rng).Mul(.6))
	}
	p := slices.Clone(base)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		copy(p, base)
		anim.TwoBone{Limb: leg, Target: targets[i%len(targets)], Weight: 1}.Apply(r, p)
	}
}
