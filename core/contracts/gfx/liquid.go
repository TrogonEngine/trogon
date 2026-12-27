package gfx

import "github.com/go-gl/mathgl/mgl32"

// LiquidID names a liquid of particles that a renderer simulates.
type LiquidID uint64

// MaxLiquids is the most [Liquid]s a frame draws. Those past it are left out
// and counted in [LiquidStats].
const MaxLiquids = 4

// AdaptiveReflectionSamples selects one, four or eight liquid reflection
// samples per pixel according to the reflected footprint and scene contrast.
const AdaptiveReflectionSamples = -1

// Liquid draws a liquid where its simulation put it, as one smooth surface
// that bends, dims and mirrors the light. Zero fields are those of water.
type Liquid struct {
	Liquid LiquidID
	// Absorption is the share of red, green and blue light that a metre of
	// the liquid takes, as extinction coefficients. The zero vector is a
	// blue green, slightly milky, and stronger than that of clean water,
	// which a small pool would not show.
	Absorption mgl32.Vec3
	// Scatter is how milky a metre is, and Color the light it sends back:
	// 40 and a brown make mud, 200 and a white make milk.
	Scatter float32
	Color   mgl32.Vec3
	// Roughness blurs what the surface mirrors. 0 is .06.
	Roughness float32
	// ReflectionSamples selects 1, 4, 8 or [AdaptiveReflectionSamples].
	// Zero uses one. Higher counts resolve thin features in reflections.
	ReflectionSamples int
}

// LiquidStats count the liquids of the last frame.
type LiquidStats struct {
	Drawn     int    // summed over views
	Overflow  int    // left out because the packet had more than [MaxLiquids]
	Particles int    // the most that the drawn ones may hold
	Bytes     uint64 // of GPU memory that all liquids hold
}
