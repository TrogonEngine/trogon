package studio

import (
	"fmt"
	"image"
	"math"
	"path"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	env "github.com/trogonengine/trogon/foundation/core/contracts/gfx/ibl"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/graphics/render/scene/surfaces"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

type cameraLayer struct {
	owner    *render.Renderer
	document *previewDocument
	mesh     gfx.MeshID
	base     render.PostProcess
	volumes  []render.PostProcessVolume
}

func (g *cameraLayer) release() {
	if g.owner != nil {
		_ = g.owner.SetPostProcess(g.base, g.volumes...)
		_ = g.owner.DestroyMesh(g.mesh)
	}
	*g = cameraLayer{}
}
func (e *studio) openCamera() {
	d, err := e.previewFile("camera.json", "Cinematic camera")
	if err != nil {
		e.status = err.Error()
		return
	}
	file := render.CameraFile{Camera: render.StandardCamera()}
	if d.original != nil {
		file, err = render.LoadCamera(d.original)
		if err != nil {
			e.status = err.Error()
			return
		}
	}
	eye := vec{0, 0, 4}
	add := func() {
		file.Volumes = append(file.Volumes, render.PostProcessVolume{Center: eye, Radius: 1, Weight: 1, BlendRadius: 1, Priority: len(file.Volumes), Look: render.PostProcess{Warmth: .3}})
	}
	if len(file.Volumes) == 0 {
		add()
	}
	sel, channel, k := 0, 0, 8
	track := true
	looks := surfaces.LightingPresets()
	skies, err := panoramas(e.root)
	if err != nil {
		d.message = err.Error()
	}
	var sky *env.Map
	var look int
	loaded := -1
	d.encode = func() ([]byte, error) { return file.Save() }
	d.step = func(n int) { eye[0] += float32(n) * .25; d.redraw = true }
	d.draw = func(r *render.Renderer, p *gfx.FramePacket, panel image.Rectangle) error {
		g := &e.cameraLayer
		if g.owner == nil {
			id, err := r.CreateMesh(shapes.SphereMesh(32, 48))
			if err != nil {
				return err
			}
			g.owner, g.document, g.mesh = r, d, id
			g.base, g.volumes = r.PostProcessSettings()
		}
		v := gfx.View{Target: gfx.TargetPanel, X: uint32(panel.Min.X), Y: uint32(panel.Min.Y), Width: uint32(panel.Dx()), Height: uint32(panel.Dy()), View: mgl32.LookAtV(eye, vec{}, vec{0, 1, 0})}
		var focus *mgl32.Vec3
		if track {
			focus = &vec{}
		}
		if err := file.Camera.Apply(&v, 24, focus); err != nil {
			return err
		}
		if err := r.SetPostProcess(file.Base, file.Volumes...); err != nil {
			return err
		}
		p.Views = append(p.Views, v)
		for i, c := range []vec{{.8, .03, .01}, {.07, .46, .95}, {.9, .55, .06}} {
			pos := []vec{{}, {-1.45, .1, -3}, {1.1, 0, .8}}[i]
			p.Instances = append(p.Instances, gfx.Instance{Mesh: g.mesh, Color: c.Vec4(1), Transform: mgl32.Translate3D(pos[0], pos[1], pos[2]).Mul4(mgl32.Scale3D(.58, .58, .58))})
		}
		p.Sun = gfx.DirectionalLight{Direction: vec{.5, -.65, -1}.Normalize(), Color: vec{2, 1.9, 1.8}, Ambient: .1}
		p.Environment = gfx.Environment{Exposure: 1, NoAO: true}
		if look > 0 && look <= len(looks) {
			p.Sun, p.Environment = looks[look-1].Sun, looks[look-1].Environment
		} else if look > len(looks) {
			if loaded != look || sky == nil || sky.Size != r.EnvironmentSize() {
				var err error
				sky, err = bakeSky(e.root, skies[look-len(looks)-1], r.EnvironmentSize())
				if err != nil {
					return err
				}
				loaded = look
			}
			p.Sun = gfx.DirectionalLight{}
			p.Environment.IBL = sky
		}
		return nil
	}
	d.paint = func(p *previewPanel) {
		step := func(side bool, key, name string, x *float32, n, lo, hi float32) {
			p.number(side, key, fmt.Sprintf("%s %.2f", name, *x), true, func(i int) { *x = min(hi, max(lo, *x+float32(i)*n)) },
				number{name: name, label: name, now: float64(*x), lo: float64(lo), hi: float64(hi), set: storeNumber(x)})
		}
		label := "Studio"
		if look > 0 && look <= len(looks) {
			label = looks[look-1].Name
		} else if look > len(looks) {
			label = path.Base(skies[look-len(looks)-1])
		}
		p.stepper(false, "sky", "Preview · "+label, false, func(n int) {
			total := 1 + len(looks) + len(skies)
			look = (look + n + total) % total
			d.redraw = true
			d.message = ""
		})
		v := &file.Volumes[sel]
		p.stepper(false, "select", fmt.Sprintf("Volume %d / %d", sel+1, len(file.Volumes)), false, func(n int) { sel = (sel + n + len(file.Volumes)) % len(file.Volumes) })
		p.act(p.row(false), "add", "Add at camera", true, func() { add(); sel = len(file.Volumes) - 1 })
		if n := len(file.Volumes); n > 1 {
			p.act(p.row(false), "remove", "Delete volume", true, func() {
				if len(file.Volumes) != n {
					return // a second click before the next paint
				}
				file.Volumes = slices.Delete(file.Volumes, sel, sel+1)
				sel = min(sel, len(file.Volumes)-1)
			})
		}
		p.number(false, "priority", fmt.Sprintf("Priority %d", v.Priority), true, func(i int) { v.Priority += i },
			number{name: "Priority", label: "Priority", now: float64(v.Priority), lo: -endless, hi: endless, whole: true, set: func(x float64) error { v.Priority = int(x); return nil }})
		for j := range 3 {
			step(false, fmt.Sprint("center", j), []string{"X", "Y", "Z"}[j], &v.Center[j], .25, -1e5, 1e5)
		}
		p.act(p.row(false), "shape", map[bool]string{true: "Sphere", false: "Box"}[v.Radius > 0], true, func() {
			if v.Radius > 0 {
				v.HalfExtents = vec{v.Radius, v.Radius, v.Radius}
				v.Radius = 0
			} else {
				v.Radius = v.HalfExtents[0]
				v.HalfExtents = vec{}
			}
		})
		if v.Radius > 0 {
			step(false, "radius", "Radius", &v.Radius, .25, .25, 500)
		} else {
			for j := range 3 {
				step(false, fmt.Sprint("extent", j), []string{"Width / 2", "Height / 2", "Depth / 2"}[j], &v.HalfExtents[j], .25, .25, 500)
			}
		}
		step(false, "blend", "Blend", &v.BlendRadius, .25, 0, 500)
		step(false, "weight", "Weight", &v.Weight, .05, 0, 1)
		step(false, "warmth", "Warmth", &v.Look.Warmth, .1, -1, 1)
		step(false, "ev", "EV", &v.Look.ExposureEV, .25, -8, 8)
		f := &file.Camera
		step(true, "width", "Gate W", &f.Width, 1, 1, 150)
		step(true, "height", "Gate H", &f.Height, 1, 1, 150)
		step(true, "focal", "Lens mm", &f.Focal, 2, 4, 500)
		step(true, "stop", "Aperture", &f.Aperture, .2, .4, 32)
		p.number(true, "shutter", fmt.Sprintf("Shutter 1/%.0f", 1/f.Shutter), true, func(i int) { f.Shutter = 1 / max(1, 1/f.Shutter+float32(i)*4) },
			number{name: "Shutter 1/", label: "Shutter 1/", now: float64(1 / f.Shutter), lo: 1, hi: endless, set: func(x float64) error { f.Shutter = 1 / float32(x); return nil }})
		step(true, "iso", "ISO", &f.ISO, 50, 50, 51200)
		p.act(p.row(true), "focus", map[bool]string{true: "Tracking red sphere", false: "Manual focus"}[track], false, func() { track = !track })
		if !track {
			step(true, "distance", "Focus m", &f.Focus, .25, .1, 500)
		}
		p.act(p.row(true), "auto", map[bool]string{true: "Automatic exposure", false: "Manual exposure"}[f.Auto], true, func() { f.Auto = !f.Auto })
		if f.Auto {
			step(true, "meter", "Centre", &f.Meter, .1, 0, 1)
		}
		step(true, "distort", "Distortion", &f.Distortion, .05, -.5, .5)
		step(true, "glare", "Glare", &f.Glare, .1, 0, 2)
		p.act(p.row(true), "lut", fmt.Sprintf("Curve %s   ·   %t", []string{"red", "green", "blue"}[channel], f.UseLUT), true, func() {
			if f.UseLUT {
				channel = (channel + 1) % 3
				f.UseLUT = channel != 0
			} else {
				f.UseLUT = true
			}
		})
		if f.UseLUT {
			p.number(true, "sample", fmt.Sprintf("Input %.3f", float32(k)/16), false, func(i int) { k = max(0, min(16, k+i)) },
				number{name: "Input", label: "Input", now: float64(k) / 16, hi: 1, set: func(x float64) error { k = int(math.Round(x * 16)); return nil }})
			step(true, "output", "Output", &f.LUT[k][channel], .05, 0, 1)
		}
		// A top-down view of the cross-fade regions, centred on the camera.
		view := e.viewRect(p.size)
		box := image.Rect(view.Min.X+8, view.Max.Y-146, view.Min.X+146, view.Max.Y-8)
		p.fill(box, theme.Edge)
		mid := image.Pt(box.Min.X+69, box.Min.Y+69)
		dot := func(x, y float64, col uint32) {
			if math.Abs(x) < 65 && math.Abs(y) < 65 {
				a, b := mid.X+int(x), mid.Y+int(y)
				p.fill(image.Rect(a, b, a+2, b+2), col)
			}
		}
		scale := float64(54 / max(3, max(v.Radius, v.HalfExtents[0], v.HalfExtents[2])+v.BlendRadius))
		for j, b := range file.Volumes {
			for _, extra := range []float32{b.BlendRadius, 0} {
				color := uint32(theme.Body)
				if j == sel && extra == 0 {
					color = theme.Orange
				}
				for i := range 180 {
					a := float64(i) * math.Pi / 90
					x, z := math.Cos(a), math.Sin(a)
					if b.Radius == 0 {
						h := max(math.Abs(x), math.Abs(z))
						x = x/h*float64(b.HalfExtents[0]) + x*float64(extra)
						z = z/h*float64(b.HalfExtents[2]) + z*float64(extra)
					} else {
						x *= float64(b.Radius + extra)
						z *= float64(b.Radius + extra)
					}
					dot((x+float64(b.Center[0]-eye[0]))*scale, (z+float64(b.Center[2]-eye[2]))*scale, color)
				}
			}
		}
		p.fill(image.Rect(mid.X-2, mid.Y-2, mid.X+3, mid.Y+3), theme.Bright)
	}
	e.previewDoc = d
	e.buttons = nil
	e.painted = image.Point{}
}
