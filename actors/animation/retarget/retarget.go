package retarget

import (
	"fmt"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
)

// Options tunes a [Retargeter]. The zero value derives everything.
type Options struct {
	// Scale multiplies hips motion. Zero uses the ratio of the leg lengths.
	Scale float32
	// Align turns source model space into target model space. Zero derives it
	// from the legs and hips, and snaps to whole quarter turns, so a slightly
	// different stance does not tilt the character.
	Align mgl32.Quat
	// Contact tunes foot planting.
	Contact Contact
}

type kind uint8

const (
	follow kind = iota // keeps its bind transform relative to the parent
	paired
	bend // shares the whole turn between two torso pairs
	turn // shares only the twist between two limb pairs
)

// joint is one target joint, resolved at build time.
type joint struct {
	kind   kind
	moves  bool
	parent int
	pair   int     // own pair, or the one above when sharing
	below  int     // pair below when sharing
	share  float32 // of the way from pair to below
	axis   mgl32.Vec3
	local  mgl32.Mat4 // bind relative to the parent
	bind   mgl32.Quat // model space
	scale  mgl32.Vec3 // model space
	origin mgl32.Vec3 // model space
	home   mgl32.Vec3 // where hips and root are while the source is in its bind pose
	offset mgl32.Vec3 // bind position relative to the parent
}

// pair is one source joint. Its model-space turn away from the bind pose is
// align * rotation * post in target space, which already contains the turn from
// the target's bind pose to the source's.
type pair struct {
	source int
	post   mgl32.Quat
	rest   mgl32.Quat // the turn while the source is in its bind pose
	origin mgl32.Vec3
}

// Retargeter converts poses. It is immutable and safe for concurrent use.
type Retargeter struct {
	source, target Skeleton
	joints         []joint
	pairs          []pair
	align          mgl32.Quat
	scale          float32
	hips           int // source joint, or -1
	contact        Contact
	legs           []leg // left and right, or none
	reach          float32
}

// New checks the skeletons and the mapping, and resolves everything a pose
// needs. Errors name the joint at fault.
func New(source, target Skeleton, m Mapping, o Options) (*Retargeter, error) {
	if err := source.Validate(); err != nil {
		return nil, fmt.Errorf("source: %w", err)
	}
	if err := target.Validate(); err != nil {
		return nil, fmt.Errorf("target: %w", err)
	}
	if err := m.validate(source, target); err != nil {
		return nil, err
	}
	sb, tb := source.bind(), target.bind()
	ss, ts := make([]int, len(m)), make([]int, len(m))
	for i, p := range m {
		ss[i], ts[i] = p.Source, p.Target
	}
	sr, err := rotations(source, sb, ss)
	if err != nil {
		return nil, fmt.Errorf("source: %w", err)
	}
	tr, err := rotations(target, tb, ts)
	if err != nil {
		return nil, fmt.Errorf("target: %w", err)
	}
	source.Names, source.Joints = slices.Clone(source.Names), slices.Clone(source.Joints)
	target.Names, target.Joints = slices.Clone(target.Names), slices.Clone(target.Joints)
	r := &Retargeter{source: source, target: target, hips: -1, scale: o.Scale, align: o.Align}
	if r.contact, err = o.Contact.defaults(); err != nil {
		return nil, err
	}
	byBone := [boneCount]int{}
	byTarget := make([]int, len(target.Joints)) // pair index + 1
	moves := false
	for i, p := range m {
		byTarget[p.Target] = i + 1
		byBone[p.Bone] = i + 1
		moves = moves || p.Bone.moves()
		if p.Bone == Hips {
			r.hips = p.Source
		}
	}
	if r.align == (mgl32.Quat{}) {
		r.align = alignment(m, &byBone, sb, tb)
	} else if l := r.align.Len(); !finite(l) || l < 1e-6 {
		return nil, fmt.Errorf("alignment has length %g", l)
	}
	r.align = r.align.Normalize()

	// Leg length, hips to ankle along the bones.
	length := func(side Bone) (s, t float32, ok bool) {
		a, b, c := byBone[LeftUpperLeg+side], byBone[LeftLowerLeg+side], byBone[LeftFoot+side]
		if a == 0 || b == 0 || c == 0 {
			return 0, 0, false
		}
		sum := func(ms []mgl32.Mat4, a, b, c int) float32 {
			return position(&ms[a]).Sub(position(&ms[b])).Len() + position(&ms[b]).Sub(position(&ms[c])).Len()
		}
		return sum(sb, ss[a-1], ss[b-1], ss[c-1]), sum(tb, ts[a-1], ts[b-1], ts[c-1]), true
	}
	ls, lt, lok := length(0)
	rs, rt, rok := length(sideBones)
	switch {
	case !finite(r.scale) || r.scale < 0:
		return nil, fmt.Errorf("scale is %g", r.scale)
	case r.scale > 0:
	case lok || rok:
		r.scale = (lt + rt) / (ls + rs)
		if !finite(r.scale) || r.scale <= 0 {
			return nil, fmt.Errorf("legs are %g long in the source and %g in the target", ls+rs, lt+rt)
		}
	case moves:
		return nil, fmt.Errorf("hips motion needs a fully paired leg or Options.Scale")
	default:
		r.scale = 1
	}

	// Limbs line up with the source's bind pose, so a T-pose and an A-pose
	// agree. The correction passes down the limb. Torso and feet keep their own
	// bind: their joint offsets differ between rigs without any pose meaning.
	inv := r.align.Conjugate()
	fix := make([]mgl32.Quat, len(m))
	for i := range target.Joints {
		k := byTarget[i]
		if k == 0 {
			continue
		}
		p, c := m[k-1], mgl32.QuatIdent()
		if l := p.Bone.left(); p.Bone == None || l == LeftLowerArm || l == LeftLowerLeg || l == LeftHand || l >= LeftThumb1 {
			for a := target.Joints[i].Parent; a >= 0; a = target.Joints[a].Parent {
				if byTarget[a] > 0 {
					c = fix[byTarget[a]-1]
					break
				}
			}
		}
		n := p.Bone.next()
		for n != None && byBone[n] == 0 {
			n = n.next()
		}
		if n != None {
			q := m[byBone[n]-1]
			ds := position(&sb[q.Source]).Sub(position(&sb[p.Source]))
			dt := position(&tb[q.Target]).Sub(position(&tb[p.Target]))
			if ds.Len() < 1e-9 {
				return nil, fmt.Errorf("source joints %s and %s are at the same place", source.label(p.Source), source.label(q.Source))
			}
			if dt.Len() < 1e-9 {
				return nil, fmt.Errorf("target joints %s and %s are at the same place", target.label(p.Target), target.label(q.Target))
			}
			c = between(c.Rotate(dt), r.align.Rotate(ds)).Mul(c).Normalize()
		}
		fix[k-1] = c
	}
	for i, p := range m {
		r.pairs = append(r.pairs, pair{source: p.Source, rest: fix[i], origin: position(&sb[p.Source]),
			post: sr[p.Source].Conjugate().Mul(inv).Mul(fix[i]).Normalize()})
	}
	r.resolve(m, byTarget, tb, tr)

	// Legs that line up with a wider, narrower or more bent stance reach to
	// another height. Moving the hips keeps the feet on the floor.
	lift, legs := float32(0), 0
	for side := range Bone(2) {
		a, b, c := byBone[LeftUpperLeg+side*sideBones], byBone[LeftLowerLeg+side*sideBones], byBone[LeftFoot+side*sideBones]
		if a == 0 || b == 0 || c == 0 {
			continue
		}
		hip, knee, foot := r.joints[ts[a-1]].origin, r.joints[ts[b-1]].origin, r.joints[ts[c-1]].origin
		lined := fix[a-1].Rotate(knee.Sub(hip)).Add(fix[b-1].Rotate(foot.Sub(knee)))
		lift += foot.Sub(hip).Sub(lined)[1]
		legs++
	}
	if k := byBone[Hips]; k > 0 && legs > 0 {
		r.joints[ts[k-1]].home[1] += lift / float32(legs)
	}
	if lok && rok {
		r.plantable(m, &byBone, sb, tb)
	}
	for _, v := range r.lengths() {
		r.reach = max(r.reach, v)
	}
	return r, nil
}

// rotations checks that a model-space rotation exists for every joint in use
// and everything above it, and returns them.
func rotations(s Skeleton, bind []mgl32.Mat4, use []int) ([]mgl32.Quat, error) {
	out := make([]mgl32.Quat, len(s.Joints))
	state := make([]uint8, len(s.Joints)) // 1 in use, 2 also has children in use
	for _, i := range use {
		state[i] = max(state[i], 1)
		for a := s.Joints[i].Parent; a >= 0 && state[a] < 2; a = s.Joints[a].Parent {
			state[a] = 2
		}
	}
	for i := range out {
		if state[i] == 0 {
			continue
		}
		v := s.Joints[i].Bind.Scale
		if !(min(v[0], v[1], v[2]) > 0) {
			return nil, fmt.Errorf("joint %s has bind scale %v; it must be positive", s.label(i), v)
		}
		if state[i] == 2 && max(v[0], v[1], v[2]) > 1.001*min(v[0], v[1], v[2]) {
			return nil, fmt.Errorf("joint %s has uneven bind scale %v above a paired joint", s.label(i), v)
		}
		if !finite(bind[i][:]...) {
			return nil, fmt.Errorf("joint %s has a model-space bind transform that is not finite", s.label(i))
		}
		ok := false
		if out[i], ok = rotation(&bind[i]); !ok {
			return nil, fmt.Errorf("joint %s has no usable bind rotation", s.label(i))
		}
	}
	return out, nil
}

// frame is the character's own axes in the bind pose: left, up, front.
func frame(bind []mgl32.Mat4, thighs, feet [2]int) (mgl32.Mat3, bool) {
	l, r := position(&bind[thighs[0]]), position(&bind[thighs[1]])
	y := l.Add(r).Sub(position(&bind[feet[0]])).Sub(position(&bind[feet[1]]))
	x := l.Sub(r)
	if !(y.Len() > 1e-9 && x.Len() > 1e-9) {
		return mgl32.Mat3{}, false
	}
	y = y.Normalize()
	x = x.Normalize()
	if x = x.Sub(y.Mul(x.Dot(y))); x.Len() < .1 {
		return mgl32.Mat3{}, false
	}
	x = x.Normalize()
	return mgl32.Mat3FromCols(x, y, x.Cross(y)), true
}

func alignment(m Mapping, by *[boneCount]int, sb, tb []mgl32.Mat4) mgl32.Quat {
	var s, t [2][2]int
	for side := range 2 {
		for i, b := range []Bone{LeftUpperLeg, LeftFoot} {
			k := by[b+Bone(side)*sideBones]
			if k == 0 {
				return mgl32.QuatIdent()
			}
			s[i][side], t[i][side] = m[k-1].Source, m[k-1].Target
		}
	}
	fs, ok := frame(sb, s[0], s[1])
	ft, ok2 := frame(tb, t[0], t[1])
	if !ok || !ok2 {
		return mgl32.QuatIdent()
	}
	a := ft.Mul3(fs.Transpose())
	q := mgl32.Mat4ToQuat(a.Mat4()).Normalize()
	// Keep the largest entry of each column: the nearest axis swap.
	var snap mgl32.Mat3
	for c := range 3 {
		best := 0
		for i := 1; i < 3; i++ {
			if math.Abs(float64(a[3*c+i])) > math.Abs(float64(a[3*c+best])) {
				best = i
			}
		}
		snap[3*c+best] = float32(math.Copysign(1, float64(a[3*c+best])))
	}
	if snap.Det() == 1 {
		if n := mgl32.Mat4ToQuat(snap.Mat4()).Normalize(); angle(n, q) < mgl32.DegToRad(20) {
			return n
		}
	}
	return q
}

func (r *Retargeter) resolve(m Mapping, byTarget []int, tb []mgl32.Mat4, tr []mgl32.Quat) {
	r.joints = make([]joint, len(r.target.Joints))
	for i, j := range r.target.Joints {
		v := &r.joints[i]
		b := j.Bind
		b.Rotation = b.Rotation.Normalize()
		*v = joint{parent: j.Parent, local: b.Matrix(), bind: tr[i], origin: position(&tb[i]), home: position(&tb[i]), offset: b.Position}
		for c := range 3 {
			v.scale[c] = mgl32.Vec3{tb[i][4*c], tb[i][4*c+1], tb[i][4*c+2]}.Len()
		}
		if k := byTarget[i]; k > 0 {
			v.kind, v.pair, v.moves = paired, k-1, m[k-1].Bone.moves()
		}
	}
	for i, p := range m {
		var path []int
		a := r.joints[p.Target].parent
		for ; a >= 0 && byTarget[a] == 0; a = r.joints[a].parent {
			path = append(path, a)
		}
		if a < 0 || len(path) == 0 {
			continue
		}
		top := m[byTarget[a]-1].Bone
		k := turn
		switch {
		case top.torso() && p.Bone.torso():
			k = bend
		case top.limb() && p.Bone != None && (p.Bone == top.next() || p.Bone == top.next().next()):
		default:
			continue
		}
		axis := position(&tb[p.Target]).Sub(position(&tb[a]))
		if axis.Len() < 1e-9 {
			continue
		}
		total, at := float32(0), make([]float32, len(path))
		prev := p.Target
		for n := range path {
			total += position(&tb[prev]).Sub(position(&tb[path[n]])).Len()
			at[n] = total
			prev = path[n]
		}
		total += position(&tb[prev]).Sub(position(&tb[a])).Len()
		for n, j := range path {
			if v := &r.joints[j]; v.kind == follow {
				v.kind, v.pair, v.below = k, byTarget[a]-1, i
				v.share, v.axis = 1-at[n]/total, axis.Normalize()
			}
		}
	}
}

// Scale is the factor applied to hips motion.
func (r *Retargeter) Scale() float32 { return r.scale }

// Align is the rotation from source to target model space.
func (r *Retargeter) Align() mgl32.Quat { return r.align }

// turned is how far pair i has turned the target away from its bind pose.
func (r *Retargeter) turned(i int, src []mgl32.Mat4) mgl32.Quat {
	p := &r.pairs[i]
	q, ok := rotation(&src[p.source])
	if !ok {
		return p.rest
	}
	return mul(mul(r.align, q), p.post)
}

// Pose turns the source's model-space matrices, as [anim.Rig.Pose] writes
// them, into the target's, with an optional skin palette. It does not allocate.
// A source joint with no usable rotation counts as being in its bind pose.
func (r *Retargeter) Pose(src, model, skin []mgl32.Mat4) {
	for i := range r.joints {
		j := &r.joints[i]
		if j.kind == follow {
			model[i] = j.local
			if j.parent >= 0 {
				model[i] = model[j.parent].Mul4(j.local)
			}
			continue
		}
		q := r.turned(j.pair, src)
		switch j.kind {
		case bend:
			q = mgl32.QuatSlerp(q, r.turned(j.below, src), j.share)
		case turn:
			rest := r.pairs[j.pair].rest
			axis := rest.Rotate(j.axis) // the limb in the source's bind pose
			d := q.Mul(rest.Conjugate())
			e := r.turned(j.below, src).Mul(r.pairs[j.below].rest.Conjugate())
			t := mgl32.QuatSlerp(mgl32.QuatIdent(), twist(d.Conjugate().Mul(e), axis), j.share)
			q = d.Mul(t).Mul(rest)
		}
		pos := j.offset
		if j.parent >= 0 {
			pos = apply(&model[j.parent], pos)
		}
		if j.moves {
			p := &r.pairs[j.pair]
			d := r.align.Rotate(position(&src[p.source]).Sub(p.origin)).Mul(r.scale)
			if !finite(d[:]...) {
				d = mgl32.Vec3{}
			}
			pos = j.home.Add(d)
		}
		model[i] = compose(mul(q, j.bind).Normalize(), j.scale, pos)
	}
	r.skin(model, skin)
}

func (r *Retargeter) skin(model, skin []mgl32.Mat4) {
	if skin == nil {
		return
	}
	for i := range r.joints {
		skin[i] = model[i].Mul4(r.target.Joints[i].InverseBind)
	}
}

// lengths bounds, for each joint, how far any joint below it can be.
func (r *Retargeter) lengths() []float32 {
	out := make([]float32, len(r.joints))
	for i := len(out) - 1; i > 0; i-- {
		if p := r.joints[i].parent; p >= 0 {
			out[p] = max(out[p], out[i]+r.joints[i].origin.Sub(r.joints[p].origin).Len())
		}
	}
	return out
}
