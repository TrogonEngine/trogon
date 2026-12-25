package effects

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Presets lists the kinds that Preset and [Generate] know.
func Presets() []string {
	return []string{
		"steam", "smoke", "fire", "sparks", "dust", "splash", "rain", "snow",
		"explosion", "fountain", "debris", "lightning", "magic", "portal", "heal", "charge",
	}
}

// Preset returns a ready-made effect to play as it is or to change first. It
// is [Generate] with only a kind.
//
// Sparks, dust, splash, explosion and debris play once and the others loop.
// Sparks, splash, explosion, fountain and debris land on a floor at height
// zero in world space; rain and snow cover a 10 m square and fall from 6 m
// above the pose. Give the renderer their shaders with [System.AddShaders].
func Preset(name string) (Effect, error) { return Generate(Recipe{Kind: name}) }

// Roles of a design's sources when a [Recipe] has Colors: an index into them,
// or natural for a source that keeps its own colour.
const (
	mainHue = iota
	accent
	natural = -1
)

// design returns a kind as authored, with the role of each source.
func design(kind string) (Effect, []int, bool) {
	down := mgl32.Vec3{0, -9.81, 0}
	up := mgl32.Vec3{0, 1, 0}
	white := func(at, alpha float32) ColorKey { return ColorKey{At: at, Color: mgl32.Vec4{1, 1, 1, alpha}} }
	fade := []ColorKey{{At: 0, Color: mgl32.Vec4{1, 1, 1, 0}, Smooth: true}, white(.2, 1), white(1, 0)}
	blink := []ColorKey{white(0, 0), white(.1, 1), white(.6, 1), white(1, 0)}
	out := []ColorKey{white(0, 1), white(1, 0)}
	cool := []ColorKey{white(0, 1), {At: .6, Color: mgl32.Vec4{.6, .3, .15, 1}}, {At: 1, Color: mgl32.Vec4{.2, .05, .02, 0}}}
	grow := func(from float32) []SizeKey { return []SizeKey{{At: 0, Scale: from}, {At: 1, Scale: 1}} }
	puff := Look{Shader: "trogon.smoke", Light: 1, Scatter: .5}
	streak := Look{Shader: "trogon.streak", Blend: Additive}
	star := Look{Shader: "trogon.star", Blend: Additive}
	drop := Look{Shader: "trogon.drop", Light: .8, Scatter: .4}
	once := func(n int) []Burst { return []Burst{{Count: n}} }

	e := Effect{Name: kind}
	var roles []int
	add := func(role int, s Source) {
		e.Sources, roles = append(e.Sources, s), append(roles, role)
	}
	switch kind {
	case "steam":
		add(mainHue, Source{
			Name: "steam", Count: 24, Duration: 60, Prewarm: 120, Lifetime: 90,
			Shape: Shape{Kind: Disc, Radius: .08}, Direction: up, Spread: .2, Speed: 1.8, Drag: .8,
			Wobble: Wobble{Amplitude: mgl32.Vec3{.05, 0, .05}, Frequency: .5},
			Size:   mgl32.Vec2{.4, .4}, SizeOver: grow(.15), Spin: Spin{Angle: math.Pi, Rate: .5},
			Color: mgl32.Vec4{1, 1, 1, .25}, ColorOver: fade,
			Vary: Vary{Lifetime: .2, Speed: .3, Size: .3}, Look: Look{Shader: "trogon.smoke", Light: 1, Scatter: .8},
		})
	case "smoke":
		add(mainHue, Source{
			Name: "smoke", Count: 12, Duration: 60, Prewarm: 240, Lifetime: 210,
			Shape: Shape{Kind: Disc, Radius: .2}, Direction: up, Spread: .25, Speed: 1.2,
			Drag: .5, Wind: mgl32.Vec3{.3, .4, 0},
			Wobble: Wobble{Amplitude: mgl32.Vec3{.12, .05, .12}, Frequency: .25},
			Size:   mgl32.Vec2{1, 1}, SizeOver: grow(.2), Spin: Spin{Angle: math.Pi, Rate: .3},
			Color: mgl32.Vec4{.3, .3, .32, .6}, ColorOver: fade,
			Vary: Vary{Lifetime: .25, Speed: .3, Size: .3, Brightness: .25}, Look: puff,
		})
	case "fire":
		add(mainHue, Source{
			Name: "flame", Count: 40, Duration: 60, Prewarm: 60, Lifetime: 42,
			Shape: Shape{Kind: Disc, Radius: .2}, Direction: up, Spread: .15, Speed: 1.6,
			Wobble: Wobble{Amplitude: mgl32.Vec3{.04, 0, .04}, Frequency: 1.5},
			Size:   mgl32.Vec2{.3, .5}, SizeOver: []SizeKey{{At: 0, Scale: .6, Smooth: true}, {At: .25, Scale: 1}, {At: 1, Scale: .3}},
			Color: mgl32.Vec4{2.6, 1.1, .3, .5}, ColorOver: []ColorKey{
				white(0, 0), white(.1, 1), {At: 1, Color: mgl32.Vec4{.5, .15, .07, 0}},
			},
			Vary: Vary{Lifetime: .3, Speed: .3, Size: .3, Brightness: .2}, Spin: Spin{Angle: .25},
			Look: Look{Shader: "trogon.flame", Blend: Additive},
		})
		add(mainHue, Source{
			Name: "embers", Count: 9, Duration: 60, Prewarm: 90, Lifetime: 80,
			Shape: Shape{Kind: Disc, Radius: .15}, Direction: up, Spread: .35, Speed: 1.8, Drag: .6, Acceleration: mgl32.Vec3{0, .8, 0},
			Wobble: Wobble{Amplitude: mgl32.Vec3{.1, .05, .1}, Frequency: .9},
			Size:   mgl32.Vec2{.012, .012}, Stretch: .012,
			Color: mgl32.Vec4{8, 3, .7, 1}, ColorOver: cool, Vary: Vary{Lifetime: .4, Speed: .4, Size: .4}, Look: streak,
		})
		add(natural, Source{
			Name: "smoke", Count: 8, Duration: 60, Prewarm: 120, Lifetime: 110,
			Offset: mgl32.Vec3{0, .8, 0}, Shape: Shape{Kind: Disc, Radius: .12},
			Direction: up, Spread: .25, Speed: 1.2, Drag: .4,
			Size: mgl32.Vec2{.55, .55}, SizeOver: grow(.3), Spin: Spin{Angle: math.Pi, Rate: .5},
			Color: mgl32.Vec4{.14, .13, .13, .35}, ColorOver: fade,
			Vary: Vary{Lifetime: .2, Speed: .3, Size: .3}, Look: puff,
		})
		e.Glows = []Glow{{Name: "glow", Offset: mgl32.Vec3{0, .5, 0}, Color: mgl32.Vec3{1, .5, .18}, Intensity: 3, Range: 6, Flicker: .4}}
	case "sparks":
		add(mainHue, Source{
			Name: "sparks", Bursts: once(48), Duration: 1, Loops: 1, Lifetime: 60,
			Direction: up, Spread: 1.2, Speed: 4, Acceleration: down,
			Floor: &Floor{Bounce: .4, Friction: .3},
			Size:  mgl32.Vec2{.018, .018}, Stretch: .015,
			Color: mgl32.Vec4{12, 6, 1.6, 1}, ColorOver: cool,
			Vary: Vary{Lifetime: .4, Speed: .5, Size: .3}, Look: streak,
		})
		e.Glows = []Glow{{Name: "flash", Offset: mgl32.Vec3{0, .1, 0}, Color: mgl32.Vec3{1, .6, .25}, Intensity: 2, Range: 4,
			Life: 20, Over: []SizeKey{{At: 0, Scale: 1}, {At: 1, Scale: 0}}}}
	case "dust":
		add(mainHue, Source{
			Name: "dust", Bursts: once(20), Duration: 1, Loops: 1, Lifetime: 70,
			Shape: Shape{Kind: Cone, Radius: .15, Hollow: .6, Angle: 1.45}, Speed: 1.6, Drag: 4,
			Size: mgl32.Vec2{.3, .3}, SizeOver: []SizeKey{{At: 0, Scale: .3}, {At: .3, Scale: .8}, {At: 1, Scale: 1}},
			Color: mgl32.Vec4{.45, .4, .33, .4}, ColorOver: fade, Spin: Spin{Angle: math.Pi, Rate: .6},
			Vary: Vary{Lifetime: .3, Speed: .4, Size: .3, Brightness: .1}, Look: puff,
		})
	case "splash":
		add(mainHue, Source{
			Name: "drops", Bursts: once(40), Duration: 1, Loops: 1, Lifetime: 60,
			Shape: Shape{Kind: Cone, Radius: .1, Hollow: .5, Angle: .6}, Speed: 3, Acceleration: down,
			Floor: &Floor{Kill: true}, Size: mgl32.Vec2{.025, .025}, Stretch: .006,
			Color: mgl32.Vec4{.65, .85, 1, .8}, Vary: Vary{Speed: .4, Size: .4}, Look: drop,
		})
		add(mainHue, Source{
			Name: "mist", Bursts: once(8), Duration: 1, Loops: 1, Lifetime: 40,
			Shape: Shape{Kind: Disc, Radius: .1}, Direction: up, Spread: .6, Speed: 1, Drag: 3,
			Size: mgl32.Vec2{.25, .25}, SizeOver: grow(.3), Spin: Spin{Angle: math.Pi},
			Color: mgl32.Vec4{.8, .9, 1, .2}, ColorOver: fade, Vary: Vary{Lifetime: .2, Speed: .3, Size: .2},
			Look: Look{Shader: "trogon.smoke", Light: 1, Scatter: .8},
		})
	case "rain":
		add(mainHue, Source{
			Name: "rain", Count: 600, Duration: 60, Prewarm: 60, Lifetime: 45,
			Offset: mgl32.Vec3{0, 6, 0}, Shape: Shape{Kind: Box, Half: mgl32.Vec3{5, 0, 5}},
			Direction: mgl32.Vec3{0, -1, 0}, Speed: 8,
			Size: mgl32.Vec2{.006, .006}, Stretch: .01, Color: mgl32.Vec4{.7, .8, 1, .35},
			Vary: Vary{Speed: .1, Size: .3}, Look: Look{Light: 1, Scatter: 1},
		})
	case "snow":
		add(mainHue, Source{
			Name: "snow", Count: 90, Duration: 60, Prewarm: 480, Lifetime: 400,
			Offset: mgl32.Vec3{0, 6, 0}, Shape: Shape{Kind: Box, Half: mgl32.Vec3{5, 0, 5}},
			Direction: mgl32.Vec3{0, -1, 0}, Spread: math.Pi / 12, Speed: .9,
			Wobble: Wobble{Amplitude: mgl32.Vec3{.12, 0, .12}, Frequency: .3},
			Size:   mgl32.Vec2{.02, .02}, Color: mgl32.Vec4{1, 1, 1, .8},
			ColorOver: []ColorKey{white(0, 0), white(.1, 1), white(.9, 1), white(1, 0)},
			Vary:      Vary{Speed: .3, Size: .4}, Look: Look{Light: 1, Scatter: .8, Round: 1},
		})
	case "explosion":
		add(mainHue, Source{
			Name: "fireball", Bursts: []Burst{{Count: 18}, {At: 4, Count: 12}}, Duration: 10, Loops: 1, Lifetime: 34,
			Offset: mgl32.Vec3{0, .4, 0}, Shape: Shape{Kind: Sphere, Radius: .15}, Speed: 4.5, Drag: 6, Acceleration: mgl32.Vec3{0, 3, 0},
			Size: mgl32.Vec2{.75, .75}, SizeOver: []SizeKey{{At: 0, Scale: .25}, {At: .25, Scale: .9}, {At: 1, Scale: 1}},
			Color: mgl32.Vec4{4, 1.5, .35, .8}, ColorOver: []ColorKey{
				white(0, 1), {At: .35, Color: mgl32.Vec4{.7, .45, .35, .9}}, {At: 1, Color: mgl32.Vec4{.1, .05, .04, 0}},
			},
			Vary: Vary{Lifetime: .3, Speed: .5, Size: .35, Brightness: .3}, Spin: Spin{Angle: math.Pi, Rate: 1},
			Look: Look{Shader: "trogon.smoke", Params: mgl32.Vec4{1, 1.6}, Blend: Additive},
		})
		add(natural, Source{
			Name: "smoke", Bursts: []Burst{{At: 6, Count: 22}}, Duration: 10, Loops: 1, Lifetime: 130, Layer: -1,
			Offset: mgl32.Vec3{0, .5, 0}, Shape: Shape{Kind: Sphere, Radius: .4}, Speed: 3, Drag: 3, Acceleration: mgl32.Vec3{0, 1.6, 0},
			Size: mgl32.Vec2{1, 1}, SizeOver: []SizeKey{{At: 0, Scale: .4}, {At: .3, Scale: .8}, {At: 1, Scale: 1}},
			Color: mgl32.Vec4{.16, .15, .15, .75}, ColorOver: fade, Spin: Spin{Angle: math.Pi, Rate: .5},
			Vary: Vary{Lifetime: .3, Speed: .5, Size: .3, Brightness: .3}, Look: puff,
		})
		add(accent, Source{
			Name: "sparks", Bursts: once(60), Duration: 1, Loops: 1, Lifetime: 55,
			Offset: mgl32.Vec3{0, .3, 0}, Direction: up, Spread: 1.4, Speed: 8, Acceleration: down,
			Floor: &Floor{Bounce: .35, Friction: .4}, Size: mgl32.Vec2{.022, .022}, Stretch: .018,
			Color: mgl32.Vec4{12, 6, 1.6, 1}, ColorOver: cool, Vary: Vary{Lifetime: .4, Speed: .6, Size: .4}, Look: streak,
		})
		add(natural, Source{
			Name: "chunks", Bursts: once(16), Duration: 1, Loops: 1, Lifetime: 110,
			Offset: mgl32.Vec3{0, .2, 0}, Direction: up, Spread: 1, Speed: 6, Acceleration: down,
			Floor: &Floor{Bounce: .3, Friction: .4}, Size: mgl32.Vec2{.07, .07}, SizeOver: []SizeKey{{At: .8, Scale: 1}, {At: 1, Scale: 0}},
			Color: mgl32.Vec4{.2, .17, .15, 1}, Spin: Spin{Angle: math.Pi, Rate: 12},
			Vary: Vary{Lifetime: .3, Speed: .5, Size: .5, Brightness: .3}, Look: Look{Shader: "trogon.shard", Light: 1},
		})
		add(mainHue, Source{
			Name: "wave", Bursts: once(1), Duration: 1, Loops: 1, Lifetime: 22, Offset: mgl32.Vec3{0, .03, 0}, Facing: FaceGround,
			Size: mgl32.Vec2{3.2, 3.2}, SizeOver: []SizeKey{{At: 0, Scale: .05}, {At: .4, Scale: .7}, {At: 1, Scale: 1}},
			Color: mgl32.Vec4{3, 1.6, .7, .6}, ColorOver: out, Look: Look{Shader: "trogon.ring", Blend: Additive},
		})
		e.Glows = []Glow{{Name: "flash", Offset: mgl32.Vec3{0, .8, 0}, Color: mgl32.Vec3{1, .55, .22}, Intensity: 30, Range: 14,
			Life: 40, Over: []SizeKey{{At: 0, Scale: 1}, {At: .3, Scale: .45}, {At: 1, Scale: 0}}, Shadows: true}}
	case "fountain":
		add(mainHue, Source{
			Name: "water", Count: 160, Duration: 60, Prewarm: 120, Lifetime: 110,
			Shape: Shape{Kind: Disc, Radius: .05}, Direction: up, Spread: .22, Speed: 6, Acceleration: down,
			Floor: &Floor{Kill: true}, Size: mgl32.Vec2{.035, .035}, Stretch: .012,
			Color: mgl32.Vec4{.55, .8, 1, .7}, Vary: Vary{Speed: .12, Size: .4}, Look: drop,
		})
		add(mainHue, Source{
			Name: "mist", Count: 10, Duration: 60, Prewarm: 90, Lifetime: 70,
			Offset: mgl32.Vec3{0, 1.2, 0}, Shape: Shape{Kind: Sphere, Radius: .3}, Speed: .4, Drag: 1,
			Size: mgl32.Vec2{.5, .5}, SizeOver: grow(.4), Spin: Spin{Angle: math.Pi, Rate: .4},
			Color: mgl32.Vec4{.8, .9, 1, .12}, ColorOver: fade, Vary: Vary{Lifetime: .3, Size: .3},
			Look: Look{Shader: "trogon.smoke", Light: 1, Scatter: .9},
		})
	case "debris":
		add(mainHue, Source{
			Name: "chunks", Bursts: once(26), Duration: 1, Loops: 1, Lifetime: 130,
			Shape: Shape{Kind: Disc, Radius: .2}, Direction: up, Spread: .9, Speed: 4, Acceleration: down,
			Floor: &Floor{Bounce: .35, Friction: .4}, Size: mgl32.Vec2{.08, .08}, SizeOver: []SizeKey{{At: .85, Scale: 1}, {At: 1, Scale: 0}},
			Color: mgl32.Vec4{.5, .42, .34, 1}, Spin: Spin{Angle: math.Pi, Rate: 9},
			Vary: Vary{Lifetime: .2, Speed: .5, Size: .6, Brightness: .3}, Look: Look{Shader: "trogon.shard", Light: 1},
		})
		add(natural, Source{
			Name: "dust", Bursts: once(14), Duration: 1, Loops: 1, Lifetime: 80,
			Shape: Shape{Kind: Cone, Radius: .2, Angle: 1.4}, Speed: 2, Drag: 4,
			Size: mgl32.Vec2{.5, .5}, SizeOver: grow(.3), Spin: Spin{Angle: math.Pi, Rate: .4},
			Color: mgl32.Vec4{.45, .4, .33, .35}, ColorOver: fade, Vary: Vary{Lifetime: .3, Speed: .4, Size: .3}, Look: puff,
		})
	case "lightning":
		add(mainHue, Source{
			Name: "bolt", Bursts: []Burst{{Count: 1}, {At: 9, Count: 1}, {At: 15, Count: 1}}, Duration: 70, Lifetime: 12,
			Offset: mgl32.Vec3{0, 2, 0}, Size: mgl32.Vec2{1, 2}, Color: mgl32.Vec4{2, 3.2, 8, 1},
			ColorOver: []ColorKey{white(0, 1), white(.5, .8), white(1, 0)}, Look: Look{Shader: "trogon.bolt", Blend: Additive},
		})
		add(accent, Source{
			Name: "sparks", Bursts: []Burst{{Count: 14}, {At: 9, Count: 14}, {At: 15, Count: 14}}, Duration: 70, Lifetime: 30,
			Direction: up, Spread: 1.4, Speed: 3.5, Acceleration: down, Size: mgl32.Vec2{.015, .015}, Stretch: .012,
			Floor: &Floor{Bounce: .3, Friction: .3},
			Color: mgl32.Vec4{3, 5, 10, 1}, ColorOver: out, Vary: Vary{Lifetime: .5, Speed: .6, Size: .3}, Look: streak,
		})
		e.Glows = []Glow{{Name: "flash", Offset: mgl32.Vec3{0, 1.2, 0}, Color: mgl32.Vec3{.45, .65, 1}, Intensity: 14, Range: 10,
			Life: 70, Loop: true, Shadows: true, Over: []SizeKey{
				{At: 0, Scale: 1}, {At: .1, Scale: .1}, {At: .13, Scale: .8}, {At: .2, Scale: .1}, {At: .22, Scale: 1}, {At: .4, Scale: 0},
			}}}
	case "magic":
		add(mainHue, Source{
			Name: "rune", Count: 1, Duration: 120, Prewarm: 120, Lifetime: 240, Offset: mgl32.Vec3{0, .03, 0}, Facing: FaceGround, Local: true,
			Size: mgl32.Vec2{1.1, 1.1}, Color: mgl32.Vec4{1.4, .5, 3.2, .55}, ColorOver: []ColorKey{white(0, 0), white(.5, 1), white(1, 0)},
			Look: Look{Shader: "trogon.rune", Blend: Additive},
		})
		add(accent, Source{
			Name: "stars", Count: 22, Duration: 60, Prewarm: 120, Lifetime: 100, Local: true,
			Shape: Shape{Kind: Disc, Radius: .9, Hollow: .8}, Direction: up, Speed: .9, Swirl: 2.2,
			Size: mgl32.Vec2{.09, .09}, SizeOver: []SizeKey{{At: 0, Scale: 0, Smooth: true}, {At: .3, Scale: 1, Smooth: true}, {At: 1, Scale: 0}},
			Color: mgl32.Vec4{1.2, 2.4, 4, 1}, Vary: Vary{Lifetime: .3, Speed: .4, Size: .5}, Spin: Spin{Angle: math.Pi, Rate: 1}, Look: star,
		})
		add(mainHue, Source{
			Name: "wisps", Count: 10, Duration: 60, Prewarm: 120, Lifetime: 90, Local: true,
			Shape: Shape{Kind: Disc, Radius: .7, Hollow: .5}, Direction: up, Speed: .7, Swirl: -1.2,
			Size: mgl32.Vec2{.4, .4}, SizeOver: grow(.5), Color: mgl32.Vec4{.5, .15, 1.2, .25}, ColorOver: fade,
			Spin: Spin{Angle: math.Pi, Rate: .7}, Vary: Vary{Lifetime: .3, Speed: .3, Size: .3},
			Look: Look{Shader: "trogon.smoke", Blend: Additive},
		})
		e.Glows = []Glow{{Name: "glow", Offset: mgl32.Vec3{0, .6, 0}, Color: mgl32.Vec3{.55, .25, 1}, Intensity: 3, Range: 5, Flicker: .2}}
	case "portal":
		at := mgl32.Vec3{0, 1.2, 0}
		add(mainHue, Source{
			Name: "ring", Count: 1, Duration: 60, Prewarm: 120, Lifetime: 120, Offset: at, Local: true,
			Size: mgl32.Vec2{1.15, 1.15}, Color: mgl32.Vec4{.4, 1.6, 4, .8}, ColorOver: []ColorKey{white(0, 0), white(.5, 1), white(1, 0)},
			Look: Look{Shader: "trogon.ring", Params: mgl32.Vec4{.35}, Blend: Additive},
		})
		add(mainHue, Source{
			Name: "haze", Count: 12, Duration: 60, Prewarm: 120, Lifetime: 80, Offset: at, Local: true,
			Shape: Shape{Kind: Sphere, Radius: .8}, Speed: -.5,
			Size: mgl32.Vec2{.55, .55}, Color: mgl32.Vec4{.08, .28, .9, .16}, ColorOver: fade,
			Spin: Spin{Angle: math.Pi, Rate: 1.5}, Vary: Vary{Lifetime: .3, Size: .3}, Look: Look{Shader: "trogon.smoke", Blend: Additive},
		})
		add(accent, Source{
			Name: "motes", Count: 40, Duration: 60, Prewarm: 120, Lifetime: 60, Offset: at, Local: true,
			Shape: Shape{Kind: Sphere, Radius: 1.5, Hollow: .85}, Speed: -1.4,
			Size: mgl32.Vec2{.016, .016}, Stretch: .03, Color: mgl32.Vec4{3, 5, 9, 1}, ColorOver: blink,
			Vary: Vary{Lifetime: .2, Speed: .3, Size: .4}, Look: streak,
		})
		e.Glows = []Glow{{Name: "glow", Offset: at, Color: mgl32.Vec3{.25, .6, 1}, Intensity: 4, Range: 7, Flicker: .15}}
	case "heal":
		add(mainHue, Source{
			Name: "ring", Count: 1, Duration: 50, Prewarm: 100, Lifetime: 80, Offset: mgl32.Vec3{0, .03, 0}, Facing: FaceGround, Local: true,
			Size: mgl32.Vec2{1, 1}, SizeOver: grow(.2), Color: mgl32.Vec4{.5, 2.6, .9, .5}, ColorOver: fade,
			Look: Look{Shader: "trogon.ring", Blend: Additive},
		})
		add(accent, Source{
			Name: "stars", Count: 18, Duration: 60, Prewarm: 120, Lifetime: 85, Local: true,
			Shape: Shape{Kind: Disc, Radius: .7}, Direction: up, Speed: 1.1, Drag: .4,
			Size: mgl32.Vec2{.1, .1}, SizeOver: []SizeKey{{At: 0, Scale: 0, Smooth: true}, {At: .25, Scale: 1, Smooth: true}, {At: 1, Scale: 0}},
			Color: mgl32.Vec4{1.6, 4, 1.4, 1}, Vary: Vary{Lifetime: .3, Speed: .4, Size: .5}, Look: star,
		})
		e.Glows = []Glow{{Name: "glow", Offset: mgl32.Vec3{0, .6, 0}, Color: mgl32.Vec3{.35, 1, .5}, Intensity: 2, Range: 4, Flicker: .15}}
	case "charge":
		at := mgl32.Vec3{0, 1, 0}
		add(accent, Source{
			Name: "pull", Count: 60, Duration: 60, Prewarm: 60, Lifetime: 34, Offset: at, Local: true,
			Shape: Shape{Kind: Sphere, Radius: 1.6, Hollow: .8}, Speed: -2.6,
			Size: mgl32.Vec2{.014, .014}, Stretch: .035, Color: mgl32.Vec4{8, 5, 1.6, 1}, ColorOver: blink,
			Vary: Vary{Lifetime: .1, Speed: .2, Size: .4}, Look: streak,
		})
		add(mainHue, Source{
			Name: "core", Count: 8, Duration: 60, Prewarm: 60, Lifetime: 30, Offset: at, Local: true,
			Shape: Shape{Kind: Sphere, Radius: .05}, Size: mgl32.Vec2{.4, .4},
			SizeOver: []SizeKey{{At: 0, Scale: 1.2, Smooth: true}, {At: 1, Scale: .5}},
			Color:    mgl32.Vec4{4, 2, .5, .5}, ColorOver: fade, Spin: Spin{Angle: math.Pi, Rate: 2}, Look: star,
		})
		e.Glows = []Glow{{Name: "glow", Offset: at, Color: mgl32.Vec3{1, .7, .3}, Intensity: 4, Range: 5, Flicker: .3}}
	default:
		return Effect{}, nil, false
	}
	return e, roles, true
}

// unknownKind is the error for a kind that is not in [Presets].
func unknownKind(kind string) error { return fmt.Errorf("effects: unknown preset %q", kind) }
