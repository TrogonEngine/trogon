package weather

import "github.com/go-gl/mathgl/mgl32"

// Aurora is the northern or southern lights: curtains of light 100 to 300
// km up, along the magnetic field. They are behind the clouds and in front
// of the stars, and light the scene through the sky's capture.
type Aurora struct {
	// Strength is how bright it is. 0 is none, 1 a bright one beside a
	// moonlit scene. With an Air it fades out as the sun comes up.
	Strength float32
	// Pole is the direction in x and z of the nearer magnetic pole. The
	// curtains stretch across it. 0 is -z.
	Pole mgl32.Vec2
	// Distance is how many kilometres towards the pole the curtains hang.
	// At 0 they are overhead, as within the polar circles; at 600 they
	// stand low over the horizon, as seen from further off.
	Distance float32
	// Color is that of the curtains, Crown of their tops, and Fringe of the
	// lower edge where they are strongest. All 0 is green, red and pink.
	Color, Crown, Fringe mgl32.Vec3
	// Time in seconds moves it. The game advances it, faster for a storm.
	Time float32
}

// Resolved returns a with its defaults.
func (a Aurora) Resolved() Aurora {
	if l := a.Pole.Len(); l > 0 {
		a.Pole = a.Pole.Mul(1 / l)
	} else {
		a.Pole = mgl32.Vec2{0, -1}
	}
	if a.Color == (mgl32.Vec3{}) && a.Crown == (mgl32.Vec3{}) && a.Fringe == (mgl32.Vec3{}) {
		a.Color, a.Crown, a.Fringe = mgl32.Vec3{.16, 1, .38}, mgl32.Vec3{.75, .08, .18}, mgl32.Vec3{.95, .22, .75}
	}
	return a
}

// Valid reports whether a can be drawn.
func (a Aurora) Valid() bool {
	sum := a.Strength + a.Pole[0] + a.Pole[1] + a.Distance + a.Time
	low := a.Strength
	for _, c := range [3]mgl32.Vec3{a.Color, a.Crown, a.Fringe} {
		for _, v := range c {
			sum += v
			low = min(low, v)
		}
	}
	return sum-sum == 0 && low >= 0
}
