// Command viewer shows the same scenes on desktop, WebGL 2 and Trogon WebGPU.
package main

import (
	"fmt"
	"math"
	"os"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/scene3d"
)

type v = scene3d.Vec3
type object = scene3d.Object
type material = scene3d.Material

func part(parent *object, name string, g *scene3d.Geometry, m *material, pos v) *object {
	o := scene3d.Mesh(g, m)
	o.Name, o.Position = name, pos
	parent.Add(o)
	return o
}

func finish(hex uint32, metal, rough float32) *material {
	m := scene3d.Paint(hex)
	m.Metallic, m.Roughness = metal, rough
	return m
}

func turn(o *object, axis v, degrees float32) *object {
	o.Rotation = mgl32.QuatRotate(mgl32.DegToRad(degrees), axis)
	return o
}

// A tabletop radio with a die-cut speaker grille, a tuning scale and a handle.
func radio() *object {
	root := scene3d.Group("Radio")
	orange := finish(0xed5325, .18, .31)
	black := finish(0x222630, .28, .43)
	trim := finish(0xdbb276, .7, .25)
	cream := finish(0xffefce, .08, .36)
	face := func(name string, r, h, x, y, z float32, m *material) *object {
		return turn(part(root, name, scene3d.Cylinder(r, h, 64), m, v{x, y, z}), v{1, 0, 0}, 90)
	}
	part(root, "Enclosure", scene3d.Box(3.15, 1.86, .83), orange, v{0, 0, 0})
	part(root, "Front panel", scene3d.Box(3.07, 1.78, .025), orange, v{0, 0, .422})
	part(root, "Rear", scene3d.Box(3.07, 1.78, .03), black, v{0, 0, -.43})
	for _, x := range []float32{-1.16, 1.16} {
		part(root, "Foot", scene3d.Cylinder(.18, .12, 32), black, v{x, -.99, 0})
		part(root, "Bracket", scene3d.Box(.095, .6, .18), trim, v{x, 1.18, 0})
		part(root, "Mount", scene3d.Box(.24, .075, .29), black, v{x, .96, 0})
	}
	part(root, "Carry handle", scene3d.Box(2.42, .175, .25), black, v{0, 1.49, 0})
	face("Speaker bezel", .794, .058, -.65, 0, .465, trim)
	face("Speaker", .762, .07, -.65, 0, .488, black)
	grille := scene3d.Cylinder(.012, 1, 8)
	for i := -15; i <= 15; i++ {
		x := float32(i) * .046
		y := float32(math.Sqrt(.72*.72 - float64(x*x)))
		o := part(root, "Speaker grille", grille, cream, v{x - .65, 0, .534})
		o.Scale[1] = y * 2
	}
	part(root, "Frequency window", scene3d.Box(1.04, .38, .07), black, v{.87, .481, .46})
	tick := scene3d.Box(.013, .09, .008)
	for i := range 25 {
		o := part(root, "Dial mark", tick, cream, v{.44 + .036*float32(i), .5, .50})
		if i%4 == 0 {
			o.Scale[1] = 1.8
		}
	}
	part(root, "Tuning needle", scene3d.Box(.025, .269, .01), orange, v{.688, .481, .51})
	for _, x := range []float32{.59, 1.155} {
		face("Knob base", .239, .05, x, -.165, .465, black)
		face("Knob", .209, .145, x, -.165, .55, cream)
		face("Dial", .176, .015, x, -.165, .625, trim)
		part(root, "Indicator", scene3d.Box(.022, .111, .009), black, v{x, -.058, .636})
	}
	for i := range 5 {
		part(root, "Preset", scene3d.Box(.167, .13, .109), cream, v{.495 + float32(i)*.19, -.644, .491})
	}
	return root
}

func vessels() *object {
	root := scene3d.Group("Ceramics")
	for i, m := range []*material{finish(0x297a79, .12, .21), finish(0xf9c874, .18, .27), finish(0xd25331, .11, .21)} {
		profile := []scene3d.Vec2{{0, 0}, {.36, 0}, {.38, .04}, {.48, .34}, {.50, .59}, {.47, .8}, {.25, 1.08}, {.205, 1.18}, {.205, 1.46}, {.23, 1.51}, {.22, 1.54}, {.175, 1.54}, {.17, 1.49}, {.17, 1.19}, {.14, 1.09}, {0, 1.06}}
		o := part(root, "Glaze", scene3d.Lathe(profile, 72), m, v{float32(i-1) * 1.06, -1, 0})
		o.Scale[1] = []float32{1.32, 1.8, .89}[i]
	}
	return root
}

func knot() *object {
	root := scene3d.Group("Trefoil")
	path := make([]v, 361)
	for i := range path {
		t := 2 * math.Pi * float64(i) / 360
		path[i] = v{float32(math.Sin(t) + 2*math.Sin(2*t)), float32(math.Cos(t) - 2*math.Cos(2*t)), float32(-math.Sin(3 * t))}.Mul(.54)
	}
	tube, err := scene3d.Tube(path, .195, 32)
	if err != nil {
		panic(err)
	}
	part(root, "Knot", tube, finish(0x357bea, .63, .24), v{})
	return root
}

func grid() *object {
	root := scene3d.Group("Finishes")
	g := scene3d.Sphere(.29, 48)
	for y := range 5 {
		for x := range 7 {
			part(root, "Sample", g, finish(0xd78543, float32(y)/4, .09+.14*float32(x)), v{.66 * float32(x-3), .66 * float32(y-2), 0})
		}
	}
	return root
}

// All 2,304 columns share one geometry and one material.
func columns() *object {
	root := scene3d.Group("Wave field")
	box := scene3d.Box(.086, 1, .086)
	paint := finish(0x1a9195, .35, .36)
	for i := range 48 {
		for j := range 48 {
			x, z := float32(i)*.10-2.35, float32(j)*.10-2.35
			r := math.Sqrt(float64(x*x + z*z))
			h := float32(.68 + .47*math.Cos(r*6.4)*math.Exp(-r*.27))
			col := part(root, "Column", box, paint, v{x, h*.5 - .6, z})
			col.Scale[1] = h
		}
	}
	return root
}

type viewer struct {
	app             *scene3d.App
	model, selected *object
	spin            bool
	aspect          float32
}

func (v *viewer) reset() {
	c := &v.app.Scene().Camera
	c.Position, c.Target = scene3d.Vec3{1.6, 1.1, 4}, scene3d.Vec3{}
	if v.model.Name == "Wave field" {
		c.Position = scene3d.Vec3{2, 3, 3}
	}
	c.Fit(v.model, v.aspect)
}
func (v *viewer) show(o *object) {
	if v.model != nil {
		v.model.Remove()
	}
	v.model, v.selected = o, nil
	v.app.Scene().Add(o)
	v.reset()
}

func run() error {
	app := scene3d.New()
	app.Title = "Trogon · 3D viewer"
	s := app.Scene()
	s.Background = scene3d.RGB(0xe1e5e9)
	s.PerspectiveCamera(36)
	s.Sun.Direction = v{-.44, -.78, -.8}
	app.OrbitControls(&s.Camera)
	view := &viewer{app: app, aspect: float32(app.Width) / float32(app.Height)}
	view.show(radio())
	return view.start()
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
