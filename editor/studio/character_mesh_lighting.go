package studio

import "math"

// Degrees around the character. Zero faces the camera. Positive yaw moves
// the key right, positive pitch moves it up. Ambient ranges from 0 to 1.
type meshLighting struct {
	yaw, pitch, ambient float64
}

func defaultMeshLighting() meshLighting {
	// The original key direction in image coordinates is (-.48, -.64, .60).
	return meshLighting{
		yaw:     math.Atan2(-.48, .60) * 180 / math.Pi,
		pitch:   math.Asin(.64) * 180 / math.Pi,
		ambient: .45,
	}
}

// Snapshot values rather than the controls' address. Studio edits the
// same settings in place while the pose and the assembly can stay fixed.
func (l *meshLighting) settings() meshLighting {
	if l == nil || math.IsNaN(l.yaw) || math.IsInf(l.yaw, 0) || math.IsNaN(l.pitch) || math.IsNaN(l.ambient) {
		return defaultMeshLighting()
	}
	return meshLighting{
		yaw:     math.Remainder(l.yaw, 360),
		pitch:   max(-90, min(90, l.pitch)),
		ambient: max(0, min(1, l.ambient)),
	}
}

type meshLight struct {
	key     vec
	ambient float32
}

func (l meshLighting) light() meshLight {
	sy, cy := math.Sincos(l.yaw * math.Pi / 180)
	sp, cp := math.Sincos(l.pitch * math.Pi / 180)
	return meshLight{vec{float32(sy * cp), float32(-sp), float32(cy * cp)}, float32(l.ambient)}
}

// Leave the rim fixed on the silhouette as the key moves.
func (l meshLight) intensity(n vec) float64 {
	key := max(0, n.Dot(l.key))
	rim := max(0, n.Dot(vec{.88, -.4, -.25}))
	return float64(l.ambient + .66*key + .28*rim)
}
