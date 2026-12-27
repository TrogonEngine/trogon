package gfx

// TracedLight selects how much of a view's light is traced per pixel.
type TracedLight uint8

const (
	// TracedLightOff keeps the raster lighting.
	TracedLightOff TracedLight = iota
	// TracedDirect traces the sun and local lights that reach visible
	// opaque surfaces, choosing among all lights of the packet with
	// resampled reservoirs. Ambient light and reflections stay as they are.
	TracedDirect
	// TracedFull path traces the picture: direct and indirect light,
	// reflections, emissive surfaces, sky and glass.
	TracedFull
)

// LightTracing configures per-pixel traced lighting. The zero value is off
// and costs nothing. It needs [Environment.RayTracing], a desktop GPU
// backend and a view without multisampling: elsewhere the raster lighting
// stays, and the renderer reports the mode as inactive.
type LightTracing struct {
	Mode TracedLight
	// Bounces is how many surfaces a path visits after the visible one, 1
	// to 8. Zero means 3. Faces of glass do not count: a path may cross
	// eight of them besides.
	Bounces uint8
	// History is how many frames accumulate, up to 4096. Zero means 48.
	// A long history converges to the reference picture while the camera
	// and the scene rest, and follows changes more slowly.
	History uint16
	// NoReuse picks lights anew in every pixel and frame instead of
	// resampling the choices of the last frame and of nearby pixels.
	NoReuse bool
	// NoFilter shows the accumulated samples without spatial smoothing.
	NoFilter bool
	// Neural smooths with the small trained network instead of the
	// built-in filter.
	Neural bool
}

// Caustics configures light focused by glass and polished metal onto matte
// surfaces. The zero value is off. It needs [Environment.RayTracing].
type Caustics struct {
	// Emissive and Sky add rigid mesh emitters and environment radiance
	// to the sources that compete for the photon budget.
	Emissive, Sky bool
	// Photons is the budget per view and frame, up to 1<<20. Zero turns
	// caustics off.
	Photons uint32
	// Strength scales the focused light. Zero means 1.
	Strength float32
	// Dispersion splits white light by the glass's Abbe number.
	Dispersion bool
}
