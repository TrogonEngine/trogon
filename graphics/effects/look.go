package effects

import (
	"embed"
	"fmt"
	"slices"
	"strings"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Look is how a source's particles are shaded. The zero Look is a soft disc
// that glows with its own colour.
type Look struct {
	// Resolution and Lighting select independent 3D sprite quality budgets.
	Resolution string `json:"resolution,omitzero"` // full, half, quarter, adaptive
	Lighting   string `json:"lighting,omitzero"`   // full, directional, ambient, adaptive
	// Shader names one of the effect's Shaders or of [StockShaders]. Any other
	// name must be added to the renderer by the program.
	Shader string `json:"shader,omitzero"`
	// Params are the shader's own settings.
	Params mgl32.Vec4 `json:"params,omitzero"`
	// Blend is how the colour is laid over what is behind: empty covers it
	// by the alpha, [Additive] adds it, for fire and magic, and
	// [Premultiplied] takes a colour already multiplied by its alpha.
	// [Unseen] shows nothing but the Heat.
	Blend string `json:"blend,omitzero"`
	// Light, Scatter and Round are in [0, 1]: how much of the colour takes
	// the scene's light, how much light passes through, and how the surface
	// bends from a flat card to a ball.
	Light   float32 `json:"light,omitzero"`
	Scatter float32 `json:"scatter,omitzero"`
	Round   float32 `json:"round,omitzero"`
	// Texture names an image drawn over each particle, tinted by its colour.
	// The program turns the name into the renderer's texture with
	// [Play.Textures]; without one the look draws as if it had none. The
	// same texture and atlas work in the 2D scene.
	Texture string `json:"texture,omitzero"`
	// Atlas cuts the texture into columns by rows of frames, numbered left
	// to right from the top row. Zero is one.
	Atlas [2]uint16 `json:"atlas,omitzero"`
	// Flipbook picks the frame each particle shows.
	Flipbook Flipbook `json:"flipbook,omitzero"`
	// Soft fades particles out over this many metres in front of the scene
	// behind them, so they meet the ground without a hard line.
	Soft float32 `json:"soft,omitzero"`
	// Heat makes the air around the particles shimmer, times the alpha of
	// their colour: 1 for the air over a fire. It takes a 3D scene.
	Heat float32 `json:"heat,omitzero"`
}

// Blends of a [Look].
const (
	Additive      = "additive"
	Premultiplied = "premultiplied"
	Unseen        = "unseen"
)

// Flipbook plays the frames of a look's atlas. See [gfx.Flipbook].
type Flipbook struct {
	// Frames is how many frames play, from the first; zero is all of them.
	Frames uint16 `json:"frames,omitzero"`
	// Rate is frames per second; zero spreads the frames over each
	// particle's life.
	Rate float32 `json:"rate,omitzero"`
	// Loop starts again after the last frame; otherwise it stays.
	Loop bool `json:"loop,omitzero"`
	// Blend cross-fades each frame into the next.
	Blend bool `json:"blend,omitzero"`
	// Random starts each particle at a frame of its own.
	Random bool `json:"random,omitzero"`
}

// maxAtlas bounds a look's atlas columns and rows.
const maxAtlas = 256

func (l *Look) resolution() (gfx.ParticleResolution, bool) {
	switch l.Resolution {
	case "", "full":
		return gfx.ParticleFull, true
	case "half":
		return gfx.ParticleHalf, true
	case "quarter":
		return gfx.ParticleQuarter, true
	case "adaptive":
		return gfx.ParticleAdaptive, true
	}
	return gfx.ParticleFull, false
}

func (l *Look) lighting() (gfx.ParticleLighting, bool) {
	switch l.Lighting {
	case "", "full":
		return gfx.ParticleAllLights, true
	case "directional":
		return gfx.ParticleDirectional, true
	case "ambient":
		return gfx.ParticleAmbient, true
	case "adaptive":
		return gfx.ParticleAdaptiveLights, true
	}
	return gfx.ParticleAllLights, false
}

func (l *Look) validate() error {
	if _, ok := l.resolution(); !ok {
		return fmt.Errorf("resolution: unknown %q", l.Resolution)
	}
	if _, ok := l.lighting(); !ok {
		return fmt.Errorf("lighting: unknown %q", l.Lighting)
	}
	switch {
	case l.Blend != "" && l.Blend != Additive && l.Blend != Premultiplied && l.Blend != Unseen:
		return fmt.Errorf("blend: unknown %q", l.Blend)
	case l.Atlas[0] > maxAtlas || l.Atlas[1] > maxAtlas:
		return fmt.Errorf("atlas: %v is outside 0 to %d", l.Atlas, maxAtlas)
	case l.Texture == "" && (l.Atlas != [2]uint16{} || l.Flipbook != Flipbook{}):
		return fmt.Errorf("atlas and flipbook: need a texture")
	}
	return nil
}

func (l *Look) blend() gfx.ParticleBlend {
	switch l.Blend {
	case Additive:
		return gfx.ParticleAdditive
	case Premultiplied:
		return gfx.ParticlePremultiplied
	case Unseen:
		return gfx.ParticleUnseen
	}
	return gfx.ParticleAlpha
}

// Shader is a particle shader that travels with its effect. See
// [gfx.ParticleShaders] for what the WGSL defines.
type Shader struct {
	Name string `json:"name"`
	WGSL string `json:"wgsl"`
}

//go:embed shaders/*.wgsl
var stockShaders embed.FS

// StockShaders lists the particle shaders that come with the module:
//
//	trogon.smoke   torn puff; params: raggedness, noise scale
//	trogon.flame   rising tongue; params: raggedness, noise scale
//	trogon.streak  hot line along a stretched particle
//	trogon.ring    circle; params: width
//	trogon.star    sparkle; params: points, sharpness
//	trogon.bolt    lightning along the particle; params: jaggedness, width
//	trogon.drop    water drop with a highlight
//	trogon.shard   solid chunk; params: sides, roughness
//	trogon.rune    turning magic circle; params: spokes, turns per second
func StockShaders() []string {
	files, _ := stockShaders.ReadDir("shaders") // embedded: cannot fail
	var names []string
	for _, f := range files {
		names = append(names, "trogon."+strings.TrimSuffix(f.Name(), ".wgsl"))
	}
	return names
}

// StockShader returns the text of one of [StockShaders], to use as the start
// of a shader of your own.
func StockShader(name string) (Shader, error) {
	file, ok := strings.CutPrefix(name, "trogon.")
	text, err := stockShaders.ReadFile("shaders/" + file + ".wgsl")
	if !ok || err != nil {
		return Shader{}, fmt.Errorf("effects: unknown stock shader %q", name)
	}
	return Shader{Name: name, WGSL: string(text)}, nil
}

// AddShaders gives the renderer, the 2D scene or both every shader the effect
// needs: its own and the stock ones its sources name. Call it between frames,
// before the effect is first drawn, and again after a shader changes.
func (sys *System) AddShaders(to ...gfx.ParticleShaders) error {
	need := slices.Clone(sys.effect.Shaders)
	for i := range sys.effect.Sources {
		name := sys.effect.Sources[i].Look.Shader
		if slices.ContainsFunc(need, func(s Shader) bool { return s.Name == name }) {
			continue
		}
		if s, err := StockShader(name); err == nil {
			need = append(need, s)
		}
	}
	for _, t := range to {
		for _, s := range need {
			if err := t.AddParticleShader(s.Name, s.WGSL); err != nil {
				return fmt.Errorf("effects: effect %q: shader %q: %w", sys.effect.Name, s.Name, err)
			}
		}
	}
	return nil
}

// index returns the look's number in the packet, adding it if it is new.
// textures resolves its texture, when it has one.
func (l *Look) index(p *gfx.FramePacket, textures func(string) gfx.TextureID) uint32 {
	g := gfx.ParticleLook{Shader: gfx.ParticleShaderOf(l.Shader), Params: l.Params, Blend: l.blend(), Light: l.Light, Scatter: l.Scatter, Round: l.Round,
		Atlas: l.Atlas, Soft: l.Soft, Heat: l.Heat, Flipbook: gfx.Flipbook(l.Flipbook)}
	g.Resolution, _ = l.resolution()
	g.Lighting, _ = l.lighting()
	if l.Texture != "" && textures != nil {
		g.Texture = textures(l.Texture)
	}
	if g == (gfx.ParticleLook{}) {
		return 0
	}
	i := slices.Index(p.Looks, g)
	if i < 0 {
		i = len(p.Looks)
		p.Looks = append(p.Looks, g)
	}
	return uint32(i) + 1
}
