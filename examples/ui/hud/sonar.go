package main

import (
	"math"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// sonar is a widget that files cannot describe: it draws a list of things, and
// moves. The files use it as any other, with its properties:
//
//	Sonar { contacts: dive.contacts; heading: dive.heading; period: 4 }
//
// With the properties shape and color, the player can change both in the HUD.
func sonar() screen.Type {
	return screen.Type{
		Name: "Sonar", Doc: "Shows what is near, around the diver.", Example: `Sonar { contacts: dive.contacts }`,
		Props: []screen.Prop{
			{Name: "contacts", Kind: screen.KindItems, Live: true, Doc: "Each has x and y, from -1 to 1, to the east and to the south."},
			{Name: "heading", Kind: screen.KindNumber, Live: true, Doc: "Where the diver looks, in degrees."},
			{Name: "period", Kind: screen.KindNumber, Doc: "Seconds for a turn of the beam. The default is 4."},
			{Name: "shape", Kind: screen.KindChoice, Choices: []string{"circle", "fan"}, Doc: "The default is circle. A fan shows only what is ahead."},
			{Name: "color", Kind: screen.KindColor, Live: true, Doc: "The default is the color primary."},
		},
		Size: func(a *screen.Args) geometry.Size {
			if a.Number("period", 4) <= 0 {
				a.Failf("period", "period must be more than 0")
			}
			return geometry.Sz(160, 160)
		},
		Draw: drawSonar,
	}
}

func drawSonar(p *screen.Painting) {
	color, ok := p.Color("color")
	if !ok {
		color = p.Look().Colors["primary"]
	}
	c, size := p.Canvas, p.Bounds.Size()
	middle, radius := p.Bounds.Center(), min(size.Width, size.Height)/2-2
	at := func(angle, distance float64) geometry.Point { // clockwise from the top
		sin, cos := math.Sincos(angle)
		return middle.Add(geometry.Pt(float32(sin*distance)*radius, float32(-cos*distance)*radius))
	}
	faint := func(alpha float64) widget.Color { return color.WithAlpha(float32(alpha)) }

	// The fan is the part between these angles.
	from, sweep := 0.0, 2*math.Pi
	if p.Choice("shape", 0) == 1 {
		from, sweep = -math.Pi/3, 2*math.Pi/3
	}
	c.DrawCircle(middle, radius, p.Look().Colors["halo"]) // the ground of the style, see-through
	for _, r := range []float32{1. / 3, 2. / 3, 1} {
		c.StrokeArc(middle, radius*r, from-math.Pi/2, sweep, faint(.45), 1.5)
	}
	for _, edge := range []float64{from, from + sweep} {
		c.DrawLine(middle, at(edge, 1), faint(.45), 1.5)
	}

	// The beam leaves a tail. Asking for the time makes it move.
	turn := time.Duration(float64(p.Number("period", 4)) * float64(time.Second))
	beam := float64(p.Time()%turn) / float64(turn)
	const tail = 24
	for i := range tail {
		angle := from + sweep*beam - float64(i)*.025
		if angle >= from {
			c.DrawLine(middle, at(angle, 1), faint(.5*math.Pow(1-float64(i)/tail, 2)), 2)
		}
	}

	// What it has found glows when the beam passes, and then fades.
	heading := float64(p.Number("heading", 0)) * math.Pi / 180
	for _, item := range p.LiveItems("contacts").Get() {
		x, _ := item["x"].(float64)
		y, _ := item["y"].(float64)
		distance := math.Hypot(x, y)
		angle := math.Mod(math.Atan2(x, -y)-heading-from+6*math.Pi, 2*math.Pi)
		if distance > 1 || angle > sweep {
			continue
		}
		age := math.Mod(beam-angle/sweep+1, 1)
		dot := at(from+angle, distance)
		c.DrawCircle(dot, 7, faint(.35*(1-age)))
		c.DrawCircle(dot, 3.5, faint(1-.75*age))
	}
}
