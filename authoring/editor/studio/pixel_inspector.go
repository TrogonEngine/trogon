package studio

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"math"
	"slices"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

var displays = []string{"Lighting", "Albedo", "Roughness", "Normals", "Depth", "Motion", "Overdraw", "GI probes", "Shadows", "Residency"}

type pixelInspector struct {
	frame                 *render.ReferenceFrame
	last                  *gfx.FramePacket
	queued                bool
	issue                 error
	mode, index, revision int
	bounds                image.Rectangle
	img                   *image.RGBA
}

func (d *pixelInspector) capture(r *render.Renderer, src *gfx.FramePacket) {
	d.queued = false
	if src == nil || len(src.Views) != 1 || len(src.Instances) == 0 {
		d.issue = fmt.Errorf("Open a 3D scene with meshes to inspect")
		return
	}
	p := *src
	v := p.Views[0]
	v.Target = gfx.TargetOffscreen
	v.X, v.Y = 0, 0
	if v.Width > 800 || v.Height > 600 {
		scale := max(float64(v.Width)/800, float64(v.Height)/600)
		v.Width, v.Height = max(1, uint32(float64(v.Width)/scale)), max(1, uint32(float64(v.Height)/scale))
	}
	p.Views = []gfx.View{v}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	d.frame, d.issue = r.TraceReference(ctx, &p, render.ReferenceSettings{Samples: 1, Centred: true, Bounces: 2, Seed: 1, Previous: d.last})
	if d.issue == nil {
		d.last = &gfx.FramePacket{Views: p.Views, Instances: slices.Clone(p.Instances)}
		d.index = (d.frame.Height/2)*d.frame.Width + d.frame.Width/2
		d.img = nil
	}
}
func (d *pixelInspector) selectPixel(pt image.Point) {
	if d.frame == nil || !pt.In(d.bounds) {
		return
	}
	at := pt.Sub(d.bounds.Min)
	d.index = at.Y*d.frame.Height/d.bounds.Dy()*d.frame.Width + at.X*d.frame.Width/d.bounds.Dx()
}
func inspectColor(f *render.ReferenceFrame, i, mode int) color.RGBA {
	a := f.Pixels[i]
	v := vec{}
	grey := func(s float32) vec { return vec{s, s, s} }
	if a.Object > 0 {
		switch mode {
		case 0:
			for k := range 3 {
				v[k] = (a.Direct[k] + a.Indirect[k]) / max(a.Albedo[k], .025)
			}
		case 1:
			v = a.Albedo
		case 2:
			v = grey(a.Roughness)
		case 3:
			v = a.Normal.Mul(.5).Add(grey(.5))
		case 4:
			v = grey(1 / (1 + a.Depth*.1))
		case 5:
			v = vec{.5 + a.Motion[0]/32, .5 + a.Motion[1]/32, .5}
		case 6:
			v = vec{float32(a.Layers) / 6, 1 - float32(a.Layers)/8, .05}
		case 7:
			v = a.Irradiance
		case 8:
			v = grey(a.Sun)
		case 9:
			size := float32(math.Log2(float64(f.MeshBytes[a.Object-1])+1) / 24)
			v = vec{size, 1 - size, .22}
		}
	}
	to8 := func(n float32) uint8 { return uint8(255 * math.Sqrt(float64(min(1, max(0, n))))) }
	return color.RGBA{to8(v[0]), to8(v[1]), to8(v[2]), 255}
}
func (d *pixelInspector) paint(p painter) {
	w, h := p.size.X, p.size.Y
	p.button(image.Rect(w-250, 12, w-130, 46), action{label: "Resample", off: d.queued}, button{field: "inspect/again", do: func() { d.queued = true }})
	p.button(image.Rect(w-125, 12, w-16, 46), action{label: "Passes"}, button{field: "inspect/back", do: func() { p.e.frameReport.inspect = nil }})
	p.text(image.Rect(15, 5, w-270, 48), "GPU reference   /   "+displays[d.mode], 18, theme.Bright, true)
	for i, label := range displays {
		y := 60 + 36*i
		p.button(image.Rect(12, y, 142, y+30), action{label: label, primary: i == d.mode}, button{field: fmt.Sprint("inspect/", i), do: func() { d.mode = i; d.img = nil }})
	}
	if d.queued || d.issue != nil || d.frame == nil {
		msg := "Tracing viewport…"
		if d.issue != nil {
			msg = d.issue.Error()
		}
		p.text(image.Rect(160, 92, w-24, 150), msg, theme.Body, theme.Bright, false)
		return
	}
	f := d.frame
	scale := min(float64(w-178)/float64(f.Width), float64(h-188)/float64(f.Height))
	d.bounds = image.Rect(160, 60, 160+max(1, int(scale*float64(f.Width))), 60+max(1, int(scale*float64(f.Height))))
	panel := p.px(d.bounds)
	if d.img == nil || d.img.Rect.Size() != panel.Size() {
		d.img = image.NewRGBA(image.Rectangle{Max: panel.Size()})
		d.revision++
		for y := range panel.Dy() {
			for x := range panel.Dx() {
				d.img.SetRGBA(x, y, inspectColor(f, y*f.Height/panel.Dy()*f.Width+x*f.Width/panel.Dx(), d.mode))
			}
		}
	}
	p.dst.image(panel, d.img, d.revision)
	if d.mode == 7 {
		for _, uv := range f.ProbeUV {
			x, y := 160+int(uv[0]*float32(d.bounds.Dx())), 60+int(uv[1]*float32(d.bounds.Dy()))
			p.fill(image.Rect(x-1, y-1, x+2, y+2), theme.Orange)
		}
	}
	x, y := d.index%f.Width, d.index/f.Width
	cx, cy := 160+int((float64(x)+.5)*scale), 60+int((float64(y)+.5)*scale)
	p.hline(cx-5, cx+6, cy, theme.Orange)
	p.vline(cx, cy-5, cy+6, theme.Orange)
	a := f.Pixels[d.index]
	info := []string{fmt.Sprintf("Pixel %d, %d   ·   Background", x, y)}
	if a.Object != 0 {
		j := a.Object - 1
		inst := f.Instances[j]
		var ids []int
		for k, id := range f.LightSlots {
			if a.LightMask&(1<<k) != 0 {
				ids = append(ids, id)
			}
		}
		source := []string{"None", "Probe / sky", "Scene ray", "Screen and ray"}[a.Reflection]
		info = []string{fmt.Sprintf("Pixel %d, %d    Object %d    Entity %s", x, y, a.Object, inst.Entity), fmt.Sprintf("Material %d   ·   Roughness %.2f   ·   LOD %d   ·   Mesh %.1f KiB   ·   Depth %.2f m", inst.Material, a.Roughness, f.LOD[j], float64(f.MeshBytes[j])/1024, a.Depth), fmt.Sprintf("Local lights %v (first 32 slots)    Sun %.0f%%    Reflection %s    Layers %d", ids, a.Sun*100, source, a.Layers)}
	}
	info = append(info, "Click a pixel to inspect. Overdraw counts ray intersections. Motion compares two captures.")
	for i, line := range info {
		p.text(image.Rect(15, h-120+28*i, w-12, h-94+28*i), line, theme.Small, theme.Bright, false)
	}
}
