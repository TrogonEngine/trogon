package weather

import "github.com/go-gl/mathgl/mgl32"

// Air is a physically based atmosphere: molecules, haze and ozone around a
// round planet. It draws the sky in place of [gfx.Environment.Sky], colours the
// sun and the moon by the air their light crosses, lights the scene, and
// veils what is far away, from the ground up to space. The zero value is
// off, which leaves the authored sky.
//
// While it is on:
//   - Sun.Color and Moon.Color are the light above the air. White of about
//     2.5 is a clear day at an Exposure of 1.
//   - [gfx.Environment.Sky] and [Daylight].Haze are not used. Daylight still sets
//     the size of the sun's disc and the stars.
//   - The Color of [Fog] and [VolumetricFog] is the share of the light the fog
//     scatters, 0 to 1, and not the light itself, so fog follows the sky.
//
// The other zero fields are those of the Earth. Lengths are in kilometres
// and strengths per kilometre at sea level, as in the literature.
type Air struct {
	// Density scales everything the air does. 1 is the Earth, 0 is off.
	Density float32
	// Haze is how much dust and mist there is: 0 is a clear day like 1, 5
	// a hazy one, 0.1 mountain air.
	Haze float32
	// SeaLevel is the packet's Y of the planet's surface, which curves away
	// from below the camera.
	SeaLevel float32
	// Round places the planet's centre at Center instead, for a game that
	// goes around it. Up is then away from there, in every view.
	Round  bool
	Center mgl32.Vec3
	// Scale is how many metres of air a metre of the packet stands for, so
	// that a small world can have a deep view. 0 is 1. It leaves the look of
	// the sky alone.
	Scale float32

	Rayleigh, Ozone     mgl32.Vec3
	HazeScatter         mgl32.Vec3 // times Haze
	HazeAbsorb          mgl32.Vec3 // times Haze
	Anisotropy          float32    // how much the haze glows around the sun
	Radius, Thickness   float32    // of the planet, and of the air on it
	AirHeight, HazeDeep float32    // height over which each thins by a factor of e
	Ground              mgl32.Vec3 // what the planet reflects, 0 to 1
}

// Resolved returns a with the values of the Earth in place of zeros.
func (a Air) Resolved() Air {
	one := func(v *float32, d float32) {
		if *v == 0 {
			*v = d
		}
	}
	three := func(v *mgl32.Vec3, x, y, z float32) {
		if *v == (mgl32.Vec3{}) {
			*v = mgl32.Vec3{x, y, z}
		}
	}
	one(&a.Haze, 1)
	one(&a.Scale, 1)
	three(&a.Rayleigh, .005802, .013558, .0331)
	three(&a.Ozone, .00065, .001881, .000085)
	three(&a.HazeScatter, .003996, .003996, .003996)
	three(&a.HazeAbsorb, .000444, .000444, .000444)
	one(&a.Anisotropy, .8)
	one(&a.Radius, 6360)
	one(&a.Thickness, 100)
	one(&a.AirHeight, 8)
	one(&a.HazeDeep, 1.2)
	three(&a.Ground, .3, .3, .3)
	return a
}

// Valid reports whether a can be drawn: finite, not negative, and a planet
// that is much larger than its air.
func (a Air) Valid() bool {
	a = a.Resolved()
	for _, v := range [...]float32{a.Density, a.Haze, a.Scale, a.Radius, a.Thickness, a.AirHeight, a.HazeDeep,
		a.Rayleigh[0], a.Rayleigh[1], a.Rayleigh[2], a.Ozone[0], a.Ozone[1], a.Ozone[2],
		a.HazeScatter[0], a.HazeScatter[1], a.HazeScatter[2], a.HazeAbsorb[0], a.HazeAbsorb[1], a.HazeAbsorb[2],
		a.Ground[0], a.Ground[1], a.Ground[2]} {
		if !(v >= 0 && v < 1e6) {
			return false
		}
	}
	if d := a.Center.Dot(a.Center); d-d != 0 {
		return false
	}
	return a.Anisotropy > -1 && a.Anisotropy < 1 && a.SeaLevel-a.SeaLevel == 0 && a.Radius >= 2*a.Thickness &&
		max(a.Ground[0], a.Ground[1], a.Ground[2]) <= 1
}
