package entity

import (
	"errors"
	"math"
	"sort"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
)

func rotationCheck(q [4]float32) error {
	if math.Abs(float64(mgl32.Vec4(q).Len())-1) > 1e-4 {
		return errors.New("rotation must be a unit quaternion")
	}
	return nil
}

func (ch channel) at(frame float64) core.Value {
	keys := ch.keys
	i := sort.Search(len(keys), func(i int) bool { return float64(keys[i].frame) >= frame })
	if i == 0 {
		return keys[0].value
	}
	if i == len(keys) {
		return keys[i-1].value
	}
	a, b := keys[i-1], keys[i]
	if float64(b.frame) == frame {
		return b.value
	}
	if a.ease == "hold" {
		return a.value
	}
	t := (frame - float64(a.frame)) / float64(b.frame-a.frame)
	if a.curve != nil {
		t = a.curve.At(t)
	} else if a.ease == "smooth" {
		t = t * t * (3 - 2*t)
	}
	mix := func(x, y float32) float32 { return float32(float64(x)*(1-t) + float64(y)*t) }
	x, y := a.value, b.value
	switch x.Kind() {
	case core.KindFloat32:
		return core.Float32Value(mix(x.Float32(), y.Float32()))
	case core.KindFloat64:
		return core.Float64Value(x.Float64()*(1-t) + y.Float64()*t)
	case core.KindVec2:
		v, w := x.Vec2(), y.Vec2()
		for i := range v {
			v[i] = mix(v[i], w[i])
		}
		return core.Vec2Value(v)
	case core.KindVec3:
		v, w := x.Vec3(), y.Vec3()
		for i := range v {
			v[i] = mix(v[i], w[i])
		}
		return core.Vec3Value(v)
	case core.KindVec4:
		v, w := x.Vec4(), y.Vec4()
		for i := range v {
			v[i] = mix(v[i], w[i])
		}
		return core.Vec4Value(v)
	case core.KindQuat:
		q := func(v [4]float32) mgl32.Quat { return mgl32.Quat{V: mgl32.Vec3{v[0], v[1], v[2]}, W: v[3]}.Normalize() }
		v := mgl32.QuatSlerp(q(x.Quat()), q(y.Quat()), float32(t)).Normalize()
		return core.QuatValue(v.V.Vec4(v.W))
	default:
		return x // switches, indices, references, text and lists are discrete
	}
}
