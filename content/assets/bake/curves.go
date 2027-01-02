package bake

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// keyTimes reads a sampler's key times, in seconds: at least one, in order and
// within a clip's 65535 ticks.
func (im *gltfImport) keyTimes(s *gltf.AnimationSampler) ([]float32, error) {
	t, err := im.accessor(s.Input, im.lim.MaxVertices-im.keys)
	if err != nil {
		return nil, err
	}
	if t.Count < 1 || t.ComponentType != gltf.ComponentFloat || t.Type != gltf.AccessorScalar {
		return nil, corrupt("expected float animation times")
	}
	data, err := modeler.ReadAccessor(im.doc, t, nil)
	if err != nil {
		return nil, corrupt("times: %v", err)
	}
	times := data.([]float32)
	for i, secs := range times {
		if !(secs >= 0 && secs*60 <= 65535) || i > 0 && secs <= times[i-1] {
			return nil, corrupt("invalid or unordered key time")
		}
	}
	return times, nil
}

func (im *gltfImport) channel(s *gltf.AnimationSampler, path gltf.TRSProperty, node uint32) (assets.Channel, error) {
	out := assets.Channel{Node: node, Step: s.Interpolation == gltf.InterpolationStep}
	scale := 1.
	switch path {
	case gltf.TRSTranslation:
		out.Path = assets.Translation
		scale = im.s.Scale
	case gltf.TRSScale:
		out.Path = assets.Scale
	case gltf.TRSRotation:
		out.Path = assets.Rotation
	default:
		return out, corrupt("invalid animation path %q", path)
	}
	times, err := im.keyTimes(s)
	if err != nil {
		return out, err
	}
	cubic := s.Interpolation == gltf.InterpolationCubicSpline
	count := len(times)
	if cubic {
		count *= 3
	}
	v, err := im.accessor(s.Output, count)
	if err != nil {
		return out, err
	}
	// Rotations alone may be normalised integers (glTF 2.0 §3.11).
	packed := out.Path == assets.Rotation && v.ComponentType != gltf.ComponentFloat && v.Normalized
	if v.Count != count || v.ComponentType != gltf.ComponentFloat && !packed || (out.Path == assets.Rotation && v.Type != gltf.AccessorVec4) || (out.Path != assets.Rotation && v.Type != gltf.AccessorVec3) {
		return out, corrupt("invalid animation output")
	}
	var data any
	if packed {
		data, err = im.dequantize(v, 4, "rotation keys")
	} else {
		data, err = modeler.ReadAccessor(im.doc, v, nil)
	}
	if err != nil {
		return out, corrupt("values: %v", err)
	}
	values := make([][4]float32, count)
	switch raw := data.(type) {
	case [][4]float32:
		values = raw
	case [][3]float32:
		for i, val := range raw {
			for j, x := range val {
				values[i][j] = float32(mul(float64(x), scale))
			}
		}
	}
	for _, vec := range values {
		if !finite(vec[:]...) {
			return out, corrupt("non-finite key or tangent")
		}
	}
	push := func(k assets.Keyframe) error {
		im.keys++
		if im.keys > im.lim.MaxVertices {
			return fmt.Errorf("%w: animation keys", assets.ErrLimit)
		}
		out.Keys = append(out.Keys, k)
		return nil
	}
	for i, secs := range times {
		key := assets.Keyframe{Tick: secs * 60, Value: values[i]}
		if cubic {
			key.Value = values[3*i+1]
		}
		if out.Path == assets.Rotation {
			if !normalizeKey(&key.Value) {
				return out, corrupt("invalid rotation")
			}
		}
		if i == 0 || !cubic {
			if err := push(key); err != nil {
				return out, err
			}
			continue
		}
		prev := out.Keys[len(out.Keys)-1]
		curve := spline{a: values[3*i-2], b: values[3*i+1], out: values[3*i-1], in: values[3*i], dt: float64(secs) - float64(times[i-1]), start: prev.Tick, end: key.Tick, rotation: out.Path == assets.Rotation}
		if err := curve.split(prev, key, 0, push); err != nil {
			return out, err
		}
	}
	return out, nil
}

func normalizeKey(v *[4]float32) bool {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	if !(sum > 1e-18) || math.IsInf(sum, 0) {
		return false
	}
	for i, x := range v {
		v[i] = float32(float64(x) / math.Sqrt(sum))
	}
	return true
}

type spline struct {
	a, b, out, in [4]float32
	dt            float64 // glTF tangents are per second
	start, end    float32
	rotation      bool
}

func (c spline) at(tick float32) ([4]float32, error) {
	t := float64(tick-c.start) / float64(c.end-c.start)
	u := 1 - t
	var v [4]float32
	for j := range v {
		v[j] = float32((1+2*t)*u*u*float64(c.a[j]) + t*u*u*c.dt*float64(c.out[j]) + t*t*(3-2*t)*float64(c.b[j]) - t*t*u*c.dt*float64(c.in[j]))
	}
	if !finite(v[:]...) || c.rotation && !normalizeKey(&v) {
		return v, corrupt("invalid spline value")
	}
	return v, nil
}
func rotationOf(v [4]float32) mgl32.Quat { return mgl32.Quat{V: mgl32.Vec3{v[0], v[1], v[2]}, W: v[3]} }

// Check quarter points as well as the midpoint: a symmetric S curve can
// agree with its chord at the midpoint and still deviate on both sides. Where
// ticks or values are too coarse to come nearer, the chord stands.
func (c spline) split(a, b assets.Keyframe, depth int, push func(assets.Keyframe) error) error {
	if !(a.Tick < b.Tick) {
		return corrupt("indistinguishable key times")
	}
	mid := assets.Keyframe{Tick: a.Tick + (b.Tick-a.Tick)*.5}
	if depth >= 20 || mid.Tick <= a.Tick || mid.Tick >= b.Tick {
		return push(b)
	}
	for _, f := range [...]float32{.25, .5, .75} {
		tick := a.Tick + f*(b.Tick-a.Tick)
		actual, err := c.at(tick)
		if err != nil {
			return err
		}
		f = (tick - a.Tick) / (b.Tick - a.Tick) // late ticks are coarse
		var approx [4]float64
		if c.rotation {
			q := mgl32.QuatSlerp(rotationOf(a.Value), rotationOf(b.Value), f)
			approx = [4]float64{float64(q.V[0]), float64(q.V[1]), float64(q.V[2]), float64(q.W)}
		} else {
			for i := range approx {
				from, to := float64(a.Value[i]), float64(b.Value[i])
				approx[i] = from + float64(float64(f)*(to-from))
			}
		}
		for i, x := range actual {
			// The keys and the curve are each half a float32 step off.
			size := max(math.Abs(float64(x)), math.Abs(float64(a.Value[i])), math.Abs(float64(b.Value[i])))
			if math.Abs(float64(x)-approx[i]) <= max(2e-5, size*0x1p-22) {
				continue
			}
			mid.Value, err = c.at(mid.Tick)
			if err != nil {
				return err
			}
			if err = c.split(a, mid, depth+1, push); err != nil {
				return err
			}
			return c.split(mid, b, depth+1, push)
		}
	}
	return push(b)
}
