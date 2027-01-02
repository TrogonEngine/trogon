package inspector

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Degrees decomposes Rz * Ry * Rx. Pitch is in [-90,90]. At the
// singularity put the remaining rotation on X and keep Z at zero.
// Use homogeneous terms so rounding in a stored float32 unit quaternion
// doesn't get amplified by division by cos(pitch).
func Degrees(q mgl32.Quat) mgl32.Vec3 {
	x, y, z, w := float64(q.X()), float64(q.Y()), float64(q.Z()), float64(q.W)
	a, b := w*w+x*x-y*y-z*z, 2*(x*y+w*z)
	c := math.Hypot(a, b)
	pitch := math.Atan2(2*(w*y-x*z), c)
	roll, yaw := math.Atan2(2*(w*x+y*z), w*w-x*x-y*y+z*z), math.Atan2(b, a)
	if c < 1e-7 {
		roll = math.Atan2(2*(w*x-y*z), w*w-x*x+y*y-z*z)
		yaw = 0
	}
	const deg = 180 / math.Pi
	return mgl32.Vec3{float32(roll * deg), float32(pitch * deg), float32(yaw * deg)}
}

// Rotation converts degrees back to a local quaternion only on edits.
func Rotation(v mgl32.Vec3) mgl32.Quat {
	half := func(angle float32) (float64, float64) {
		return math.Sincos(math.Remainder(float64(angle), 360) * (math.Pi / 360))
	}
	x, a := half(v[0])
	y, b := half(v[1])
	z, c := half(v[2])
	return mgl32.Quat{W: float32(a*b*c + x*y*z), V: mgl32.Vec3{float32(x*b*c - a*y*z), float32(a*y*c + x*b*z), float32(a*b*z - x*y*c)}}.Normalize()
}
