package scene2d

import (
	"cmp"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
)

// Clip is the motion of a cutout figure: how its bones move over time. It
// changes nothing itself, so many figures can share one.
type Clip struct {
	Seconds float32 // of one round
	Loop    bool
	Tracks  []BoneTrack
}

// BoneTrack moves one bone. Its keys are in the order of their times.
type BoneTrack struct {
	Bone int
	Keys []BoneKey
}

// BoneKey is what a bone adds to the figure's own pose at a time.
type BoneKey struct {
	At     float32 // seconds
	Offset mgl32.Vec2
	Angle  float32 // clockwise in radians
	// Hold keeps the pose until the next key. Otherwise it moves there
	// gently, from rest to rest, or evenly with Even set.
	Hold, Even bool
}

// Pose writes the figure's bones at a time of the clip to dst and returns it:
// those of rest, moved by the clip. Hand the result to [Scene.Pose]. The same
// time gives the same pose, whatever was shown before.
func (c *Clip) Pose(dst, rest []Bone, seconds float32) []Bone {
	dst = append(dst[:0], rest...)
	if c.Seconds > 0 {
		if c.Loop {
			seconds = float32(math.Mod(float64(seconds), float64(c.Seconds)))
			if seconds < 0 {
				seconds += c.Seconds
			}
		} else {
			seconds = mgl32.Clamp(seconds, 0, c.Seconds)
		}
	}
	for _, t := range c.Tracks {
		if t.Bone < 0 || t.Bone >= len(dst) || len(t.Keys) == 0 {
			continue
		}
		k := c.sample(t.Keys, seconds)
		b := &dst[t.Bone]
		b.Offset = b.Offset.Add(k.Offset)
		b.Angle += k.Angle
	}
	return dst
}

func (c *Clip) sample(keys []BoneKey, at float32) BoneKey {
	next, _ := slices.BinarySearchFunc(keys, at, func(k BoneKey, at float32) int {
		if k.At <= at {
			return -1
		}
		return cmp.Compare(k.At, at)
	})
	a, b := next-1, next
	wrap := c.Loop && c.Seconds > 0
	switch {
	case a < 0 && !wrap:
		return keys[0]
	case b == len(keys) && !wrap:
		return keys[b-1]
	}
	from, to := keys[(a+len(keys))%len(keys)], keys[b%len(keys)]
	if a < 0 {
		from.At -= c.Seconds
	}
	if b == len(keys) {
		to.At += c.Seconds
	}
	if from.Hold || to.At <= from.At {
		return from
	}
	t := (at - from.At) / (to.At - from.At)
	if !from.Even {
		t = t * t * (3 - 2*t)
	}
	return BoneKey{Offset: from.Offset.Mul(1 - t).Add(to.Offset.Mul(t)), Angle: from.Angle + (to.Angle-from.Angle)*t}
}

// MixBones blends the pose b into the pose a, from a at 0 to b at 1, to go
// from one clip to another. Both are of the same figure.
func MixBones(a, b []Bone, t float32) {
	t = mgl32.Clamp(t, 0, 1)
	for i := range min(len(a), len(b)) {
		a[i].Offset = a[i].Offset.Mul(1 - t).Add(b[i].Offset.Mul(t))
		// The short way round.
		a[i].Angle += float32(math.Remainder(float64(b[i].Angle-a[i].Angle), 2*math.Pi)) * t
	}
}

// ReachBones bends a limb of two bones so that its end is at a point, as a
// foot on the ground or a hand on a ladder. upper and lower are the limb's
// bones, lower attached to upper, and tip the end from the lower bone's joint.
// root is that of [Scene.Pose]. bend picks the side that the joint goes to. A
// point out of reach stretches the limb towards it.
func ReachBones(bones []Bone, root mgl32.Vec2, upper, lower int, tip, point mgl32.Vec2, bend bool) {
	if upper < 0 || lower <= upper || lower >= len(bones) || bones[lower].Parent != upper {
		return
	}
	// Where the upper bone's joint is, and its parent's angle.
	at, angle := root, float32(0)
	var chain []int
	for i := bones[upper].Parent; i >= 0 && i < len(bones); i = bones[i].Parent {
		chain = append(chain, i)
		if len(chain) > len(bones) {
			return
		}
	}
	for _, i := range slices.Backward(chain) {
		at = at.Add(turn2(bones[i].Offset, angle))
		angle += bones[i].Angle
	}
	at = at.Add(turn2(bones[upper].Offset, angle))

	first, second := bones[lower].Offset, tip
	a, b := first.Len(), second.Len()
	d := point.Sub(at)
	far := mgl32.Clamp(d.Len(), max(a-b, b-a)+1e-4, a+b-1e-4)
	if a < 1e-5 || b < 1e-5 || a+b < 2e-4 {
		return
	}
	acos := func(v float32) float32 { return float32(math.Acos(float64(mgl32.Clamp(v, -1, 1)))) }
	atan := func(v mgl32.Vec2) float32 { return float32(math.Atan2(float64(v[1]), float64(v[0]))) }
	in := acos((a*a + far*far - b*b) / (2 * a * far)) // at the upper joint
	mid := acos((a*a + b*b - far*far) / (2 * a * b))  // between the bones
	side := float32(1)
	if bend {
		side = -1
	}
	aim := atan(d) + side*in
	bones[upper].Angle = aim - atan(first) - angle
	bones[lower].Angle = aim + side*(mid-math.Pi) - atan(second) - (angle + bones[upper].Angle)
}

func turn2(v mgl32.Vec2, a float32) mgl32.Vec2 {
	s, c := sin(a), cos(a)
	return mgl32.Vec2{c*v[0] - s*v[1], s*v[0] + c*v[1]}
}
