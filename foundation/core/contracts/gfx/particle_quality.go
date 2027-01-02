package gfx

// ParticleResolution controls the colour pass for translucent sprites.
// Unsupported passes keep full resolution. Adaptive chooses a scale per
// view from the combined projected area of sprites sharing the look.
type ParticleResolution uint8

const (
	ParticleFull ParticleResolution = iota
	ParticleHalf
	ParticleQuarter
	ParticleAdaptive
)

// ParticleLighting controls how a lit sprite samples the scene. It does
// not change the strength of the effect or the simulation.
type ParticleLighting uint8

const (
	ParticleAllLights   ParticleLighting = iota
	ParticleDirectional                  // environment, GI and directional lights
	ParticleAmbient                      // environment and GI
	ParticleAdaptiveLights
)
