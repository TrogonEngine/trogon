package studio

import (
	"image"
	"slices"
	"testing"
)

func TestViewCubeFaces(t *testing.T) {
	e := hierarchyStudio(t)
	for _, size := range []image.Point{image.Pt(960, 600), testSize} {
		for i, s := range sides {
			// Approach each face obliquely so that clicking the cube has to
			// distinguish three visible faces, including the negative axes.
			e.view.yaw, e.view.pitch = .61, .46
			switch i {
			case 1:
				e.view.yaw = -.61
			case 3:
				e.view.pitch = -.46
			case 5:
				e.view.yaw = 2.53
			}
			e.mouse = image.Point{}
			e.paint(size)
			k := slices.IndexFunc(e.buttons, func(b button) bool { return b.field == "view/cube" })
			if k < 0 {
				t.Fatal("missing view cube")
			}
			mid := center(e.buttons[k].bounds)
			var way vec
			way[s.axis] = s.sign
			d := e.view.rotation().Conjugate().Rotate(way)
			at := mid.Add(axisPixel(axisPoint{d[0], -d[1]}.Mul(cubeHalf)))
			e.mouse = at
			e.paintAt(size, size.Mul(2))
			e.hit(at, size, false)
			if got := e.view.forward().Mul(-1); got.Sub(way).Len() > .001 {
				t.Fatalf("%s at %v saw %v", s.name, size, got)
			}
		}
	}
}

func TestAxisAntialiasing(t *testing.T) {
	e := hierarchyStudio(t)
	selectObjects(t, e, 4)
	e.view.yaw, e.view.pitch = .61, .42
	e.mouse = image.Point{}
	size := image.Pt(960, 600)
	for _, out := range []image.Point{size, image.Pt(1200, 750), size.Mul(2)} {
		for _, mode := range []gizmoMode{moveHandles, turnHandles, scaleHandle} {
			e.handles = mode
			// Inspect the actual overlay before compositing on the scene. Each
			// group must cover pixels only partially along its sloping edges.
			img := image.NewRGBA(image.Rectangle{Max: out})
			p := painter{e: e, size: size, out: out, dst: raster{img, &e.labels}}
			e.paintGizmo(p)
			edges := func() int {
				count := 0
				for i := 3; i < len(img.Pix); i += 4 {
					if a := img.Pix[i]; a > 0 && a < 100 {
						count++
					}
				}
				return count
			}
			if edges() < 32 {
				t.Fatal("no smooth handle edges", mode, out, edges())
			}
			clear(img.Pix)
			e.paintAxes(p)
			if edges() < 12 {
				t.Fatal("no smooth cube edges", out, edges())
			}
			for _, b := range e.buttons {
				if b.field == "axes/perspective" {
					at := p.px(b.bounds)
					for y := at.Min.Y; y < at.Max.Y; y++ {
						for x := at.Min.X; x < at.Max.X; x++ {
							if img.RGBAAt(x, y).A != 0 {
								t.Fatal("projection control visible at rest")
							}
						}
					}
				}
			}
			e.buttons = e.buttons[:0]
		}
	}
}

func TestAxisPicturesReuseUnchangedPaint(t *testing.T) {
	e := hierarchyStudio(t)
	selectObjects(t, e, 4)
	gpu := newUI()
	paintOn(t, e, gpu, testSize, testSize)
	cube, handles := e.cubeImage, e.handleImage
	paintOn(t, e, gpu, testSize, testSize)
	if cube == nil || handles == nil || cube != e.cubeImage || handles != e.handleImage {
		t.Fatal("unchanged graphics dirtied the overlay")
	}
	e.view.yaw += .25
	paintOn(t, e, gpu, testSize, testSize)
	if cube == e.cubeImage || handles == e.handleImage {
		t.Fatal("stale graphics after orbit")
	}
}
