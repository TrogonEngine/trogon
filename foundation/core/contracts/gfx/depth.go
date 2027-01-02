package gfx

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Reverse-Z (§6): depth is 1 at the near plane and falls towards 0 at an
// infinite far plane. The depth buffer is cleared to 0 and the test keeps
// the greater value. Float depth then spends its precision evenly over
// distance. S0 confirmed it on Vulkan, DX12, Metal and the software backend.
const (
	DepthClearReverseZ   float32         = 0
	DepthCompareReverseZ CompareFunction = CompareGreaterEqual
	DepthFormatDefault   TextureFormat   = FormatDepth32Float
)

// ReverseZDepth returns the default depth state: Depth32Float, reverse-Z
// compare, and depth writes as given.
func ReverseZDepth(write bool) DepthState {
	return DepthState{Format: DepthFormatDefault, Write: write, Compare: DepthCompareReverseZ}
}

// PerspectiveReverseZ returns a right-handed projection with reverse-Z and
// an infinite far plane, for a 0..1 clip-space depth range. fovY is in
// radians. There is no far clip plane: culling uses five planes, shadows an
// explicit distance (§6).
func PerspectiveReverseZ(fovY, aspect, near float32) mgl32.Mat4 {
	f := float32(1 / math.Tan(float64(fovY)/2))
	// Column-major, as mgl32 and WGSL store matrices.
	return mgl32.Mat4{
		f / aspect, 0, 0, 0,
		0, f, 0, 0,
		0, 0, 0, -1,
		0, 0, near, 0,
	}
}
