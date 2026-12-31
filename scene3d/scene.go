// Package scene3d builds interactive 3D scenes with a native Trogon renderer
// and a compact browser viewer. Scene edits belong on the frame thread.
package scene3d

import (
	"errors"
	"image"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/assets/bake/ibl"
	env "github.com/trogonengine/trogon/core/contracts/gfx/ibl"
)

type Vec3 = mgl32.Vec3
type Mat4 = mgl32.Mat4
type Color = mgl32.Vec4

// RGB converts a packed sRGB colour to linear RGBA.
func RGB(hex uint32) Color {
	linear := func(b byte) float32 {
		x := float64(b) / 255
		if x <= 0.04045 {
			return float32(x / 12.92)
		}
		return float32(math.Pow((x+.055)/1.055, 2.4))
	}
	return Color{linear(byte(hex >> 16)), linear(byte(hex >> 8)), linear(byte(hex)), 1}
}

// Material and its images are immutable once uploaded. Assign a new material
// to change a surface. Texture pixels are straight RGBA, in top-down order.
type Material struct {
	Base                                           Color
	Metallic, Roughness                            float32
	Emissive                                       Vec3
	BaseMap, MetalRoughMap, NormalMap, EmissiveMap *image.NRGBA
	DoubleSided, Blend                             bool
	AlphaCutoff                                    float32
	mappings                                       []mapping
	secondary                                      int
}

func Paint(hex uint32) *Material { return &Material{Base: RGB(hex), Roughness: .55} }

var white = Paint(0xffffff)

// Object is a group or a leaf mesh. Local transforms apply scale, rotation,
// translation, then the optional imported matrix, in that order.
type Object struct {
	Name            string
	Position, Scale Vec3
	Rotation        mgl32.Quat
	Geometry        *Geometry
	Material        *Material
	Hidden          bool
	CastShadow      bool
	parent          *Object
	children        []*Object
	matrix          Mat4
}

func Group(name string) *Object {
	return &Object{Name: name, Scale: Vec3{1, 1, 1}, Rotation: mgl32.QuatIdent(), matrix: mgl32.Ident4(), CastShadow: true}
}

func Mesh(g *Geometry, m *Material) *Object {
	o := Group("")
	o.Geometry, o.Material = g, m
	return o
}

// Add reparents child. It leaves both objects unchanged on a cycle.
func (o *Object) Add(child *Object) bool {
	if child == nil || o == nil {
		return false
	}
	for p := o; p != nil; p = p.parent {
		if child == p {
			return false
		}
	}
	child.Remove()
	child.parent = o
	o.children = append(o.children, child)
	return true
}

func (o *Object) Remove() {
	if o.parent == nil {
		return
	}
	p := o.parent
	for i, c := range p.children {
		if c == o {
			copy(p.children[i:], p.children[i+1:])
			p.children[len(p.children)-1] = nil
			p.children = p.children[:len(p.children)-1]
			break
		}
	}
	o.parent = nil
}

// Visit visits the whole subtree, including hidden nodes. Do not reparent during a visit.
func (o *Object) Visit(fn func(*Object)) {
	fn(o)
	for _, c := range o.children {
		c.Visit(fn)
	}
}

func (o *Object) RotateY(radians float32) {
	o.Rotation = mgl32.QuatRotate(radians, Vec3{0, 1, 0}).Mul(o.Rotation).Normalize()
}

func (o *Object) local() Mat4 {
	return o.matrix.Mul4(mgl32.Translate3D(o.Position[0], o.Position[1], o.Position[2])).Mul4(o.Rotation.Mat4()).Mul4(mgl32.Scale3D(o.Scale[0], o.Scale[1], o.Scale[2]))
}

func (o *Object) world() Mat4 {
	if o.parent == nil {
		return o.local()
	}
	return o.parent.world().Mul4(o.local())
}

func (o *Object) parentMatrix() Mat4 {
	if o.parent != nil {
		return o.parent.world()
	}
	return mgl32.Ident4()
}

type drawItem struct {
	object    *Object
	transform Mat4
	mat       *Material
	shadows   bool
}

func (o *Object) walk(parent Mat4, shadows bool, fn func(drawItem)) {
	if o.Hidden {
		return
	}
	transform := parent.Mul4(o.local())
	shadows = shadows && o.CastShadow
	if o.Geometry != nil {
		mat := o.Material
		if mat == nil {
			mat = white
		}
		fn(drawItem{o, transform, mat, shadows})
	}
	for _, c := range o.children {
		c.walk(transform, shadows, fn)
	}
}

// Bounds returns a world-space bounding box over visible descendants.
func (o *Object) Bounds() (lo, hi Vec3, ok bool) {
	o.walk(o.parentMatrix(), true, func(d drawItem) {
		a, b := d.object.Geometry.box(d.transform)
		if !ok {
			lo, hi, ok = a, b, true
			return
		}
		for j := range 3 {
			lo[j] = min(lo[j], a[j])
			hi[j] = max(hi[j], b[j])
		}
	})
	return
}

type Sun struct {
	Direction, Color Vec3
	Ambient          float32
	Shadows          bool
}

type Scene struct {
	*Object
	Camera     Camera
	Sun        Sun
	Background Color
	lighting   *env.Map
}

// Environment loads and prefilters a 2:1 Radiance HDR panorama for lighting.
// Pass an empty path to restore the default lighting. Bake before Run.
func (s *Scene) Environment(path string) error {
	if path == "" {
		s.lighting = nil
		return nil
	}
	data, err := readFile(path)
	if err != nil {
		return err
	}
	return s.EnvironmentHDR(data)
}

// EnvironmentHDR replaces the lighting only after successful prefiltering.
func (s *Scene) EnvironmentHDR(data []byte) error {
	m, err := ibl.Bake(data, 64)
	if err == nil {
		s.lighting = m
	}
	return err
}

func (s *Scene) PerspectiveCamera(degrees float32) *Camera {
	s.Camera.FOV = degrees
	return &s.Camera
}

// DirectionalLight sets the scene's sun. Direction points from source to surface.
func (s *Scene) DirectionalLight(hex uint32, intensity float32) *Sun {
	s.Sun.Color = RGB(hex).Vec3().Mul(intensity)
	return &s.Sun
}

// App owns one scene. Set Width, Height and Title before Run. In a browser
// Canvas is a CSS selector and the viewer follows its element's display size.
type App struct {
	Width, Height int
	Title, Canvas string
	OnPick        func(*Object)
	scene         Scene
	orbit         *Camera
	closed        bool
}

func New() *App {
	a := &App{Width: 960, Height: 600, Title: "Trogon", Canvas: "canvas"}
	a.scene = Scene{Object: Group("Scene"), Camera: Camera{Position: Vec3{0, 1, 4}, FOV: 45, Near: .01},
		Background: RGB(0x192331), Sun: Sun{Direction: Vec3{-.6, -1, -.7}.Normalize(), Color: Vec3{3, 3, 3}, Ambient: .16, Shadows: true}}
	return a
}

func (a *App) Scene() *Scene                { return &a.scene }
func (a *App) OrbitControls(camera *Camera) { a.orbit = camera }
func (a *App) Close()                       { a.closed = true }

// Run calls update before drawing each frame. The argument is seconds.
func (a *App) Run(update func(float32)) error {
	if a.Width <= 0 || a.Height <= 0 {
		return errors.New("scene3d: invalid window size")
	}
	a.closed = false
	return a.run(update)
}

func (a *App) click(x, y, w, h float32) {
	if a.OnPick != nil && w > 0 && h > 0 {
		hit, _ := a.scene.Pick(2*x/w-1, 1-2*y/h, w/h)
		a.OnPick(hit)
	}
}

// Hex returns the base colour as a packed sRGB value without alpha.
func (m *Material) Hex() uint32 {
	var hex uint32
	for _, ch := range m.Base.Vec3() {
		v := float64(min(1, max(0, ch)))
		if v <= .0031308 {
			v *= 12.92
		} else {
			v = 1.055*math.Pow(v, 1/2.4) - .055
		}
		hex = hex<<8 | uint32(math.Round(v*255))
	}
	return hex
}
