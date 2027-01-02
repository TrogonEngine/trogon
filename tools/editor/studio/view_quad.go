package studio

import (
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// quarters shows the scene from the top, the front and the right beside the
// view that you work in. They are pictures, drawn again after a change and at
// most ten times a second, so four views cost little more than one.
type quarters struct {
	on   bool
	list [3]quarter
}

type quarter struct {
	r     image.Rectangle // in points, of the last paint
	want  quarterView
	img   *image.RGBA
	stale bool
	tries int
	last  time.Time
}

// quarterView is everything a picture depends on.
type quarterView struct {
	side       int
	focus      vec
	distance   float32
	size       image.Point
	generation uint64
}

// quarterSides are the entries of sides that the pictures show.
var quarterSides = [3]int{2, 4, 0}

func (e *studio) quartersShown() bool {
	return e.quarters.on && !e.fullPlay() && !e.panelOpen && !e.flat && !e.design.on && !e.char.on && e.game.host == nil && !e.logicCanvas() && e.graph == nil && e.layout == nil
}

func (e *studio) toggleQuarters() {
	e.quarters = quarters{on: !e.quarters.on}
	e.status = "One view"
	if e.quarters.on {
		e.status = "Four views    /    Work in the one with the tools, click in the others to select"
	}
	e.redraw()
}

const quarterGap = 2

// quarterOf gives the working view its place among the four: below right.
func quarterOf(r image.Rectangle) image.Rectangle {
	r.Min = r.Min.Add(r.Size().Div(2)).Add(image.Pt(quarterGap/2, quarterGap/2))
	return r
}

// quarterRects are the places of the pictures in the whole view.
func quarterRects(all image.Rectangle) [3]image.Rectangle {
	mid := all.Min.Add(all.Size().Div(2))
	const g = quarterGap / 2
	return [3]image.Rectangle{
		image.Rect(all.Min.X, all.Min.Y, mid.X-g, mid.Y-g),
		image.Rect(mid.X+g, all.Min.Y, all.Max.X, mid.Y-g),
		image.Rect(all.Min.X, mid.Y+g, mid.X-g, all.Max.Y),
	}
}

// lookAlong is the working view turned to one side, without perspective.
func (e *studio) lookAlong(side int) viewport {
	v := e.view
	v.yaw, v.pitch, v.ortho = sides[side].yaw, sides[side].pitch, true
	return v
}

func (e *studio) paintQuarters(p painter) {
	if !e.quartersShown() {
		return
	}
	all := e.wholeView(p.size)
	p.fill(all.Intersect(image.Rect(all.Min.X, all.Min.Y, all.Max.X, e.viewRect(p.size).Min.Y)), theme.Edge)
	p.fill(image.Rect(all.Min.X, all.Min.Y, e.viewRect(p.size).Min.X, all.Max.Y), theme.Edge)
	for i, r := range quarterRects(all) {
		q := &e.quarters.list[i]
		side := quarterSides[i]
		q.r = r
		want := quarterView{side, e.view.focus, e.view.distance, p.px(r).Size(), e.view.generation}
		if want != q.want {
			if want.size != q.want.size {
				q.img = nil
			}
			q.want, q.stale, q.tries = want, true, 0
		}
		p.fill(r, theme.Coal)
		if q.img != nil {
			p.picture(r, q.img)
		} else {
			note := "Drawing…"
			if e.gpu == nil {
				note = "The picture needs the graphics card"
			}
			p.put(r, note, theme.Small, theme.Quiet, false, alignMid)
		}
		e.paintQuarterMarks(p, r, side)
		p.register(r, button{name: sides[side].name + " picture", field: fmt.Sprintf("quarter/%d", i), tip: sides[side].name + "\nClick an object to select it. Click the name to look from here.",
			begin: func(pt image.Point) { e.pickInQuarter(i, pt) }, do: func() { e.lookFrom(side) }})
		name := image.Rect(r.Min.X+8, r.Min.Y+8, r.Min.X+42+p.width(sides[side].name, theme.Small, true), r.Min.Y+30)
		p.button(name, action{label: sides[side].name}, button{name: "Look from the " + strings.ToLower(sides[side].name), field: fmt.Sprintf("quarter/%d/look", i), do: func() { e.lookFrom(side) }})
		// The name is over the picture, so it has to take the press first.
		k := len(e.buttons)
		e.buttons[k-1], e.buttons[k-2] = e.buttons[k-2], e.buttons[k-1]
	}
}

// paintQuarterMarks draws the box of what is selected over a picture.
func (e *studio) paintQuarterMarks(p painter, r image.Rectangle, side int) {
	if !e.options().Highlight {
		return
	}
	v := e.lookAlong(side)
	angle, _ := v.optics()
	g := gizmoFrame{eye: v.eye(), inverse: v.rotation().Conjugate(), viewport: r, focal: float32(r.Dy()) / (2 * float32(math.Tan(float64(angle)/2)))}
	fill := func(q image.Rectangle, c uint32) {
		if q = q.Intersect(r); !q.Empty() {
			p.fill(q, c)
		}
	}
	for i := range e.nodes {
		n := &e.nodes[i]
		if n.land != nil || n.hidden || i != e.selected && !e.marked(n.id) {
			continue
		}
		lo, hi := v.bounds(n)
		area := image.Rectangle{Min: g.project(lo), Max: g.project(lo)}
		for k := range 8 {
			c := lo
			for axis := range 3 {
				if k>>axis&1 == 1 {
					c[axis] = hi[axis]
				}
			}
			at := g.project(c)
			area.Min = image.Pt(min(area.Min.X, at.X), min(area.Min.Y, at.Y))
			area.Max = image.Pt(max(area.Max.X, at.X), max(area.Max.Y, at.Y))
		}
		if area = area.Inset(-3); area.Overlaps(r) {
			outline(fill, area, theme.Jade, 1)
		}
	}
}

func (e *studio) pickInQuarter(i int, pt image.Point) {
	v := e.lookAlong(quarterSides[i])
	hits := v.trace(e.nodes, e.quarters.list[i].r, pt)
	if len(hits) == 0 {
		return
	}
	e.pick(hits[0].index, e.ctrl)
	e.remember()
	e.redraw()
}

// A photo is one picture of the scene drawn beside the view.
type photo struct {
	view gfx.View // without Target and size
	size image.Point
	skip map[uuid.UUID]bool
	even bool // no shadows: the long lens spreads them too thin
}

func (e *studio) shoot(r *render.Renderer, src *gfx.FramePacket, f photo) (*image.RGBA, bool, error) {
	p := *src
	p.Instances = make([]gfx.Instance, 0, len(src.Instances))
	for _, it := range src.Instances {
		if !f.skip[it.Entity] {
			p.Instances = append(p.Instances, it)
		}
	}
	if f.even {
		p.Sun.Shadows = false
	}
	f.view.Target, f.view.Width, f.view.Height = gfx.TargetOffscreen, uint32(f.size.X), uint32(f.size.Y)
	p.Views = []gfx.View{f.view}
	if err := r.Render(&p); err != nil {
		return nil, false, err
	}
	done := r.Settled(0)
	img := image.NewRGBA(image.Rectangle{Max: f.size})
	if err := r.ReadView(0, img.Pix); err != nil {
		return nil, false, err
	}
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	return img, !done.Incomplete && done.PendingPipelines == 0 && done.PendingProbes == 0, nil
}

func lookFrom(v *viewport, size image.Point) gfx.View {
	angle, _ := v.optics()
	turn := v.rotation().Conjugate()
	m, at := turn.Mat4(), turn.Rotate(v.eye().Mul(-1))
	m[12], m[13], m[14] = at[0], at[1], at[2]
	return gfx.View{View: m, Proj: gfx.PerspectiveReverseZ(angle, float32(size.X)/float32(size.Y), v.clip()), Clear: gfx.Color{R: .02, G: .022, B: .026, A: 1}}
}

// quarterDue is the picture that waits to be drawn, or -1.
func (e *studio) quarterDue(now time.Time) int {
	if !e.quartersShown() {
		return -1
	}
	best := -1
	for i := range e.quarters.list {
		q := &e.quarters.list[i]
		if q.stale && q.want.size.X > 0 && q.want.size.Y > 0 && now.Sub(q.last) >= shotPause && (best < 0 || q.last.Before(e.quarters.list[best].last)) {
			best = i
		}
	}
	return best
}

func (e *studio) shootQuarters(r *render.Renderer, pk *gfx.Packets) {
	i := e.quarterDue(time.Now())
	if r == nil || i < 0 || e.pendingPick != nil {
		return
	}
	src, ok := pk.Front()
	if !ok || src == nil {
		return
	}
	q := &e.quarters.list[i]
	q.last = time.Now()
	q.tries++
	v := e.lookAlong(q.want.side)
	img, done, err := e.shoot(r, src, photo{view: lookFrom(&v, q.want.size), size: q.want.size, even: true})
	if err != nil {
		q.stale = false
		e.log.Warn("studio: a picture of the scene cannot be drawn", "err", err)
		return
	}
	q.img, q.stale = img, !done && q.tries < shotTries
	e.painted = image.Point{}
}

// viewPicture waits for the frame in which the view is saved as a picture.
type viewPicture struct {
	path  string // where to, or empty
	size  image.Point
	tries int
}

// savePicture writes what the 3D view shows, without the grid, the handles
// and the icons, into the person's pictures folder.
func (e *studio) savePicture() {
	dir := e.pictures
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			e.fail(err)
			return
		}
		dir = home
		for _, name := range []string{"Pictures", "Imagens", "Bilder", "Images", "Imágenes"} {
			if info, err := os.Stat(filepath.Join(home, name)); err == nil && info.IsDir() {
				dir = filepath.Join(home, name)
				break
			}
		}
	}
	base := strings.TrimSuffix(filepath.Base(e.scene.Path), filepath.Ext(e.scene.Path)) + time.Now().Format(" 2006-01-02 15.04.05")
	size := painter{e: e, size: e.size, out: e.lastOutput}.px(e.viewRect(e.size)).Size()
	e.picture = viewPicture{path: filepath.Join(dir, base+".png"), size: size}
	e.status = "Taking a picture…"
	e.redraw()
}

func (e *studio) shootPicture(r *render.Renderer, pk *gfx.Packets) {
	w := &e.picture
	if w.path == "" || r == nil || e.pendingPick != nil || w.size.X < 1 || w.size.Y < 1 {
		return
	}
	src, ok := pk.Front()
	if !ok || src == nil {
		return
	}
	w.tries++
	img, done, err := e.scenePicture(r, src, w.size)
	e.painted = image.Point{}
	if err == nil && !done && w.tries < shotTries {
		return
	}
	path := w.path
	*w = viewPicture{}
	if err == nil {
		err = writePicture(path, img)
	}
	if err != nil {
		e.fail(fmt.Errorf("the picture was not saved: %w", err))
		return
	}
	e.status = "Saved the picture    /    " + shortPath(path)
}

func (e *studio) scenePicture(r *render.Renderer, src *gfx.FramePacket, size image.Point) (*image.RGBA, bool, error) {
	skip := make(map[uuid.UUID]bool, len(e.view.gridIDs))
	for id := range e.view.gridIDs {
		skip[id] = true
	}
	st := e.view.store()
	for i, proxy := range e.view.cubes {
		if i < len(e.nodes) && e.nodes[i].mesh.Mesh == (uuid.UUID{}) {
			skip[st.ID(proxy)] = true
		}
	}
	var img *image.RGBA
	var done bool
	var err error
	e.withoutHelp(r, func() {
		img, done, err = e.shoot(r, src, photo{view: lookFrom(&e.view, size), size: size, skip: skip, even: e.view.ortho})
	})
	return img, done, err
}

func writePicture(path string, img image.Image) (err error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if closed := f.Close(); err == nil {
			err = closed
		}
	}()
	return png.Encode(f, img)
}
