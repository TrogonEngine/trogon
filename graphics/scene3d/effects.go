package scene3d

import (
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
)

// Effects combines Trogon's lens and fog settings with screen-space effects.
// The compact renderer takes a subset of the native lens and fog fields.
type Effects struct {
	Lens             gfx.Lens
	Fog              weather.VolumetricFog
	Bloom, Occlusion float32
	// Reflections is the WebGL screen-space reflection strength.
	Reflections float32
	// EnvironmentBackground shows the environment behind WebGL geometry.
	EnvironmentBackground bool
	// Filters are optional WebGL GLSL ES 3.0 function bodies. Each receives
	// vec3 rgb and vec2 uv and returns the display RGB for the next filter.
	Filters []string
}
