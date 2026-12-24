package character

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"
)

func xyzw(q mgl32.Quat) [4]float32 { return [4]float32{q.X(), q.Y(), q.Z(), q.W} }

// ClipRotation converts degrees to the same local Y, negative X, Z order
// used by JointOffset. SetClipKey validates the resulting quaternion.
func ClipRotation(yaw, pitch, roll float64) [4]float32 {
	axis := func(angle float64, i int) mgl64.Quat {
		var v mgl64.Vec3
		v[i] = 1
		return mgl64.QuatRotate(math.Remainder(angle, 360)*math.Pi/180, v)
	}
	q := axis(yaw, 1).Mul(axis(-pitch, 0)).Mul(axis(roll, 2)).Normalize()
	return [4]float32{float32(q.X()), float32(q.Y()), float32(q.Z()), float32(q.W)}
}

// RotationDegrees reports an equivalent yaw, pitch and roll. At a pole,
// yaw absorbs the redundant roll. The stored value stays a quaternion.
func (k ClipKey) RotationDegrees() (yaw, pitch, roll float64) {
	// Use double precision for the small matrix terms near vertical.
	v := k.Value
	q := mgl64.Quat{V: mgl64.Vec3{float64(v[0]), float64(v[1]), float64(v[2])}, W: float64(v[3])}
	at := q.Scale(1 / q.Len()).Mat4().At
	const deg = 180 / math.Pi
	cp := math.Hypot(at(0, 2), at(2, 2))
	pitch = math.Atan2(at(1, 2), cp) * deg
	if cp < 1e-6 {
		return math.Atan2(-at(2, 0), at(0, 0)) * deg, pitch, 0
	}
	return math.Atan2(at(0, 2), at(2, 2)) * deg, pitch, math.Atan2(at(1, 0), at(1, 1)) * deg
}

// Adjacent q and -q represent the same orientation. Keep them in a common
// hemisphere even when an edit inserts, removes or moves an intermediate key.
func alignRotations(keys []ClipKey) {
	for i := 1; i < len(keys); i++ {
		q := quaternion(keys[i].Value)
		if quaternion(keys[i-1].Value).Dot(q) < 0 {
			keys[i].Value = xyzw(q.Scale(-1))
		}
	}
}

// AddClipChannel creates a bind-relative track without changing playback.
// Every new channel starts with one rest key at tick zero.
func (e *Editor) AddClipChannel(line, joint, path string) error {
	return e.Edit("Add clip channel", func(p *Preset) error {
		l, ok := p.Line(line)
		if !ok || l.Clip == nil {
			return fmt.Errorf("line %q needs a motion clip", line)
		}
		if path != "rotation" && path != "translation" && path != "scale" {
			return fmt.Errorf("unsupported channel %q", path)
		}
		if l.clipChannel(joint, path) != nil {
			return fmt.Errorf("%s already has a %s channel", joint, path)
		}
		key := ClipKey{Value: l.ClipValue(joint, path, 0)}
		l.Clip.Channels = append(l.Clip.Channels, ClipChannel{Joint: joint, Path: path, Keys: []ClipKey{key}})
		return nil
	})
}
