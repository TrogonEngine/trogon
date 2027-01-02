package retarget

import (
	"fmt"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// BakeOptions controls the conversion of one clip.
type BakeOptions struct {
	// Distance and Angle bound what key reduction may change: at every whole
	// tick and every source key, each joint's model-space position stays within
	// Distance target units and its model-space rotation within Angle radians
	// of the unreduced pose. Zero means a thousandth of the longest joint chain
	// and 0.005.
	Distance, Angle float32
	// Plant corrects the feet as [Retargeter.PosePlanted] does.
	Plant bool
	// Travel is how far the source character moves per tick, in source model
	// space, when the clip walks in place.
	Travel mgl32.Vec3
}

// Baked reports how one clip converted.
type Baked struct {
	Clip            string
	Samples, Keys   int     // rotation and position keys before and after reduction
	Distance, Angle float32 // largest change that reduction made
	Feet            [2]Slide
}

// Most rotation samples held for one clip: 256 MiB.
const maxSamples = 1 << 24

// Bake converts every clip of src, a rig with the source skeleton, and returns
// a rig of the target skeleton that plays them. Options are per clip, or nil for
// the defaults. Clip names, lengths, fades, loops and markers carry over.
func (r *Retargeter) Bake(src *anim.Rig, options []BakeOptions) (*anim.Rig, []Baked, error) {
	if options != nil && len(options) != len(src.Clips) {
		return nil, nil, fmt.Errorf("%d bake options for %d clips", len(options), len(src.Clips))
	}
	out := &anim.Rig{Joints: slices.Clone(r.target.Joints)}
	var reports []Baked
	for i, c := range src.Clips {
		var o BakeOptions
		if options != nil {
			o = options[i]
		}
		tracks, report, err := r.BakeClip(src, i, o)
		if err != nil {
			return nil, nil, err
		}
		c.Events = slices.Clone(c.Events)
		out.Clips = append(out.Clips, c)
		out.Tracks = append(out.Tracks, tracks)
		reports = append(reports, report)
	}
	return out, reports, out.Validate()
}

// sampling is the working set of one clip.
type sampling struct {
	times  []uint64  // 16.16 ticks, as in [anim.Clock]
	ticks  []float32 // the same as key times
	turns  [][]mgl32.Quat
	shifts [][]mgl32.Vec3
	marks  [2][]mark
}

// mark is where a planted foot belongs at one sample.
type mark struct {
	planted bool
	at      mgl32.Vec3
}

// BakeClip converts one clip of src into tracks for the target's joints. A loop
// with planted feet is run twice so that its seam matches.
func (r *Retargeter) BakeClip(src *anim.Rig, clip int, o BakeOptions) ([]anim.Track, Baked, error) {
	fail := func(err error) ([]anim.Track, Baked, error) { return nil, Baked{}, err }
	if err := src.Validate(); err != nil {
		return fail(err)
	}
	if clip < 0 || clip >= len(src.Clips) {
		return fail(fmt.Errorf("no clip %d", clip))
	}
	c := src.Clips[clip]
	if len(src.Joints) != len(r.source.Joints) {
		return fail(fmt.Errorf("clip %s has %d joints, the source skeleton %d", c.Name, len(src.Joints), len(r.source.Joints)))
	}
	for i, j := range src.Joints {
		if j.Parent != r.source.Joints[i].Parent {
			return fail(fmt.Errorf("clip %s has joint %s under %d, the source skeleton under %d", c.Name, r.source.label(i), j.Parent, r.source.Joints[i].Parent))
		}
	}
	if o.Distance == 0 {
		o.Distance = .001 * r.reach
	}
	if o.Angle == 0 {
		o.Angle = .005
	}
	if !finite(o.Distance, o.Angle) || o.Distance < 0 || o.Angle < 0 {
		return fail(fmt.Errorf("clip %s has reduction bounds %g and %g", c.Name, o.Distance, o.Angle))
	}
	if !finite(o.Travel[:]...) {
		return fail(fmt.Errorf("clip %s has travel %v", c.Name, o.Travel))
	}
	if o.Plant && (!r.CanPlant() || r.hips < 0) {
		return fail(fmt.Errorf("clip %s cannot plant feet: hips and both legs must be paired", c.Name))
	}
	w := &sampling{}
	w.schedule(src.Tracks[clip], c.Duration)
	driven := 0
	for i := range r.joints {
		if r.joints[i].kind != follow {
			driven++
		}
	}
	if driven*len(w.times) > maxSamples {
		return fail(fmt.Errorf("clip %s needs %d samples of %d joints", c.Name, len(w.times), driven))
	}
	report := Baked{Clip: c.Name}
	if err := r.sample(w, src, clip, o, &report); err != nil {
		return fail(err)
	}
	tracks := r.reduce(w, o, &report)
	return tracks, report, nil
}

// schedule lists whole ticks and source keys, plus the last moment before every
// stepped key so that jumps stay jumps.
func (w *sampling) schedule(tracks []anim.Track, duration uint16) {
	for t := range uint64(duration) + 1 {
		w.times = append(w.times, t*anim.One)
	}
	for i := range tracks {
		w.times = keyTimes(w.times, tracks[i].Position)
		w.times = keyTimes(w.times, tracks[i].Rotation)
		w.times = keyTimes(w.times, tracks[i].Scale)
	}
	slices.Sort(w.times)
	n := 0
	for _, t := range w.times {
		f := float32(t) / float32(anim.One)
		if n > 0 && f <= w.ticks[n-1] || f > float32(duration) {
			continue
		}
		w.ticks = append(w.ticks, f)
		w.times[n] = t
		n++
	}
	w.times = w.times[:n]
}

func keyTimes[T any](dst []uint64, keys []anim.Key[T]) []uint64 {
	for i, k := range keys {
		t := uint64(math.Ceil(float64(k.Tick) * float64(anim.One)))
		dst = append(dst, t)
		if i > 0 && keys[i-1].Step {
			f := float32(t) / float32(anim.One)
			f = min(math.Nextafter32(f, 0), f-1/float32(anim.One))
			dst = append(dst, uint64(max(0, f)*float32(anim.One)))
		}
	}
	return dst
}

func clockAt(clip anim.Clip, index int, t uint64) anim.Clock {
	return anim.Clock{Current: uint16(index), Previous: uint16(index), Time: t, Blended: clip.Fade, Started: true}
}

// sample poses the clip at every time and keeps the target's local transforms.
func (r *Retargeter) sample(w *sampling, src *anim.Rig, clip int, o BakeOptions, report *Baked) error {
	n, c := len(w.times), src.Clips[clip]
	pose, model := make([]mgl32.Mat4, len(src.Joints)), make([]mgl32.Mat4, len(r.joints))
	w.turns, w.shifts = make([][]mgl32.Quat, len(r.joints)), make([][]mgl32.Vec3, len(r.joints))
	for i, j := range r.joints {
		if j.kind != follow {
			w.turns[i] = make([]mgl32.Quat, n)
		}
		if j.moves {
			w.shifts[i] = make([]mgl32.Vec3, n)
		}
	}
	passes := 1
	if o.Plant {
		w.marks = [2][]mark{make([]mark, n), make([]mark, n)}
		if c.Loop {
			passes = 2
		}
	}
	var plant Plant
	var first, last mgl32.Vec3 // source hips
	travel := r.align.Rotate(o.Travel).Mul(r.scale)
	for pass := range passes {
		for k, t := range w.times {
			src.Pose(clockAt(c, clip, t), pose, nil)
			for i := range pose {
				if !finite(pose[i][:]...) {
					return fmt.Errorf("clip %s moves joint %s to a transform that is not finite at tick %g", c.Name, r.source.label(i), w.ticks[k])
				}
			}
			if !o.Plant {
				r.Pose(pose, model, nil)
				w.store(r, k, model)
				continue
			}
			var s Step
			switch {
			case k > 0:
				s.Ticks = float32(t-w.times[k-1]) / float32(anim.One)
				s.Move = travel.Mul(s.Ticks)
			case pass == 0:
				first = position(&pose[r.hips])
			default: // a loop with root motion jumps back by one cycle
				s.Move = r.align.Rotate(last.Sub(first)).Mul(r.scale)
				for side := range plant.feet {
					plant.feet[side].slide = Slide{}
				}
			}
			last = position(&pose[r.hips])
			r.PosePlanted(&plant, s, pose, model, nil)
			w.store(r, k, model)
			for side := range plant.feet {
				f := &plant.feet[side]
				w.marks[side][k] = mark{f.planted, f.lock}
				report.Feet[side] = f.slide
			}
		}
	}
	for i := range w.turns {
		for k := 1; k < len(w.turns[i]); k++ {
			if w.turns[i][k].Dot(w.turns[i][k-1]) < 0 {
				w.turns[i][k] = w.turns[i][k].Scale(-1)
			}
		}
	}
	return nil
}

func (w *sampling) store(r *Retargeter, k int, model []mgl32.Mat4) {
	for i := range r.joints {
		j := &r.joints[i]
		if j.kind == follow {
			continue
		}
		q, _ := rotation(&model[i])
		p, scale := mgl32.QuatIdent(), float32(1)
		var origin mgl32.Vec3
		if j.parent >= 0 {
			p, _ = rotation(&model[j.parent])
			p = p.Conjugate()
			origin, scale = position(&model[j.parent]), r.joints[j.parent].scale[0]
		}
		w.turns[i][k] = p.Mul(q).Normalize()
		if j.moves {
			w.shifts[i][k] = p.Rotate(position(&model[i]).Sub(origin)).Mul(1 / scale)
		}
	}
}

// reduce drops keys until the next step would break a bound. Joint errors add
// up along a chain, so it starts from each joint's own share of the bound and
// tightens it until the whole pose complies.
func (r *Retargeter) reduce(w *sampling, o BakeOptions, report *Baked) []anim.Track {
	lengths := r.lengths()
	tracks := make([]anim.Track, len(r.joints))
	for part := float32(1); ; part /= 2 {
		exact := part < 1./1024 // the bounds are below float32 rounding
		for i := range r.joints {
			j := &r.joints[i]
			if j.kind == follow {
				continue
			}
			bind := r.target.Joints[i].Bind
			tol := part * o.Angle
			if lengths[i] > 0 {
				tol = min(tol, part*o.Distance/lengths[i])
			}
			tracks[i].Rotation = thin(w.ticks, w.turns[i], bind.Rotation.Normalize(), exact, mgl32.QuatSlerp, func(a, b mgl32.Quat) bool { return angle(a, b) <= tol })
			if j.moves {
				tol := part * o.Distance
				if j.parent >= 0 {
					tol /= r.joints[j.parent].scale[0]
				}
				tracks[i].Position = thin(w.ticks, w.shifts[i], bind.Position, exact, mix, func(a, b mgl32.Vec3) bool { return a.Sub(b).Len() <= tol })
			}
		}
		if r.measure(w, tracks, o, report, exact) {
			break
		}
	}
	for i := range tracks {
		report.Samples += len(w.turns[i]) + len(w.shifts[i])
		report.Keys += len(tracks[i].Rotation) + len(tracks[i].Position)
	}
	return tracks
}

func mix(a, b mgl32.Vec3, t float32) mgl32.Vec3 { return a.Add(b.Sub(a).Mul(t)) }

// thin keeps the fewest keys it can find whose interpolation stays near every
// sample. A track that never leaves the bind pose needs none.
func thin[T any](ticks []float32, v []T, bind T, all bool, mix func(T, T, float32) T, near func(T, T) bool) []anim.Key[T] {
	key := func(i int) anim.Key[T] { return anim.Key[T]{Tick: ticks[i], Value: v[i]} }
	still := func(base T) bool { return !all && !slices.ContainsFunc(v, func(x T) bool { return !near(base, x) }) }
	if still(bind) {
		return nil
	}
	keys := []anim.Key[T]{key(0)}
	if still(v[0]) {
		return keys
	}
	fits := func(a, b int) bool {
		for i := a + 1; i < b; i++ {
			if all || !near(mix(v[a], v[b], (ticks[i]-ticks[a])/(ticks[b]-ticks[a])), v[i]) {
				return false
			}
		}
		return true
	}
	for at, end := 0, len(v)-1; at < end; {
		good, bad := at+1, end+1
		for step := 2; good < end; step *= 2 {
			next := min(at+step, end)
			if !fits(at, next) {
				bad = next
				break
			}
			good = next
		}
		for good+1 < bad {
			if mid := (good + bad) / 2; fits(at, mid) {
				good = mid
			} else {
				bad = mid
			}
		}
		keys = append(keys, key(good))
		at = good
	}
	return keys
}

// measure plays the reduced tracks against the samples and reports whether the
// bounds hold. It stops at the first breach unless it must accept the result.
func (r *Retargeter) measure(w *sampling, tracks []anim.Track, o BakeOptions, report *Baked, accept bool) bool {
	clip := anim.Clip{Name: report.Clip, Duration: 1}
	rig := anim.Rig{Joints: r.target.Joints, Clips: []anim.Clip{clip}, Tracks: [][]anim.Track{tracks}}
	want, got := make([]mgl32.Mat4, len(r.joints)), make([]mgl32.Mat4, len(r.joints))
	report.Distance, report.Angle = 0, 0
	for side := range report.Feet {
		report.Feet[side].Max = 0
	}
	for k, t := range w.times {
		for i := range r.joints {
			j := &r.joints[i]
			l := r.target.Joints[i].Bind
			if j.kind != follow {
				l.Rotation = w.turns[i][k]
			}
			if j.moves {
				l.Position = w.shifts[i][k]
			}
			want[i] = l.Matrix()
			if j.parent >= 0 {
				want[i] = want[j.parent].Mul4(want[i])
			}
		}
		rig.Pose(clockAt(clip, 0, t), got, nil)
		for i := range got {
			report.Distance = max(report.Distance, position(&got[i]).Sub(position(&want[i])).Len())
			if r.joints[i].kind != follow {
				a, _ := rotation(&got[i])
				b, _ := rotation(&want[i])
				report.Angle = max(report.Angle, angle(a, b))
			}
		}
		for side := range w.marks {
			if w.marks[side] != nil && w.marks[side][k].planted {
				d := flat(position(&got[r.legs[side].ankle]).Sub(w.marks[side][k].at)).Len()
				report.Feet[side].Max = max(report.Feet[side].Max, d)
			}
		}
		if !accept && (report.Distance > o.Distance || report.Angle > o.Angle) {
			return false
		}
	}
	return true
}

// Channels stores baked tracks in the form of a model's animation, whose name,
// duration and bounds are the caller's. A channel is stepped as a whole, so
// tracks that mix stepped and smooth keys are an error.
func Channels(tracks []anim.Track) ([]assets.Channel, error) {
	var out []assets.Channel
	for i, t := range tracks {
		for _, path := range []assets.Property{assets.Translation, assets.Rotation, assets.Scale} {
			ch := assets.Channel{Node: uint32(i), Path: path}
			ok := true
			switch path {
			case assets.Translation:
				ok = channel(&ch, t.Position, func(v mgl32.Vec3) [4]float32 { return [4]float32{v[0], v[1], v[2]} })
			case assets.Rotation:
				ok = channel(&ch, t.Rotation, func(q mgl32.Quat) [4]float32 { return [4]float32{q.V[0], q.V[1], q.V[2], q.W} })
			case assets.Scale:
				ok = channel(&ch, t.Scale, func(v mgl32.Vec3) [4]float32 { return [4]float32{v[0], v[1], v[2]} })
			}
			if !ok {
				return nil, fmt.Errorf("track of joint %d mixes stepped and smooth keys", i)
			}
			if len(ch.Keys) > 0 {
				out = append(out, ch)
			}
		}
	}
	return out, nil
}

func channel[T any](ch *assets.Channel, keys []anim.Key[T], value func(T) [4]float32) bool {
	for i, k := range keys {
		if i > 0 && k.Step != ch.Step {
			return false
		}
		ch.Step = k.Step
		ch.Keys = append(ch.Keys, assets.Keyframe{Tick: k.Tick, Value: value(k.Value)})
	}
	return true
}
