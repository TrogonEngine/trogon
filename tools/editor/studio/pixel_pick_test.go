package studio

import (
	"errors"
	"image"
	"strings"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/graphics/render/testscene"
)

type pickReader struct {
	ids    *gfx.IDBuffer
	packet *gfx.FramePacket
}

func (r *pickReader) ReadIDs(p *gfx.FramePacket) (*gfx.IDBuffer, error) {
	r.packet = p
	return r.ids, nil
}

type filteredPickReader struct {
	*pickReader
	excluded map[uuid.UUID]bool
}

func (r *filteredPickReader) ReadIDsExcept(p *gfx.FramePacket, exclude map[uuid.UUID]bool) (*gfx.IDBuffer, error) {
	r.excluded = exclude
	return r.ReadIDs(p)
}

func TestPixelPickPanel(t *testing.T) {
	e := hierarchyStudio(t)
	e.land, _ = landPlugin(nil, nil)
	size, out := image.Pt(1100, 700), image.Pt(1650, 1050)
	e.paintAt(size, out)
	panel := e.viewRect(size)
	origin := toPixels(panel.Min, size, out)
	// Keep the original physical pixel across the logical scaling step.
	at := origin.Add(image.Pt(17, 23))
	at.X = at.X/3*3 + 1 // at 1.5x, this pixel lies between logical positions
	logical := overlayPoint(float32(at.X), float32(at.Y), size, out)
	if toPixels(logical, size, out) == at {
		t.Fatal("test requires a pixel lost by logical rounding")
	}
	e.queuePick(at, logical, size, false)
	q := e.pendingPick
	if q == nil || !e.needsDraw() {
		t.Fatal("idle click did not wake drawing")
	}
	w, h := q.panel.Dx(), q.panel.Dy()
	want := uuid.NewV4()
	reader := &pickReader{ids: &gfx.IDBuffer{Width: w, Height: h, Pixels: make([]byte, w*h*4), Entities: []uuid.UUID{want}}}
	reader.ids.Pixels[4*(23*w+at.X-origin.X)] = 1
	p := &gfx.FramePacket{Views: []gfx.View{{Target: gfx.TargetPanel, X: uint32(origin.X), Y: uint32(origin.Y), Width: uint32(w), Height: uint32(h)}}}
	if got, err := q.read(reader, p); err != nil || got != want || reader.packet != p {
		t.Fatal(got, err)
	}
	filtered := &filteredPickReader{pickReader: reader}
	st, _ := world.StoreOf(e.view.w)
	if got, err := q.read(filtered, p); err != nil || got != want || !filtered.excluded[st.ID(e.view.grid[0])] || filtered.excluded[pickProxy(e, 0)] {
		t.Fatal("grid exclusion", got, err)
	}
	q.pixel.X--
	if got, err := q.read(reader, p); err != nil || got != (uuid.UUID{}) {
		t.Fatal("adjacent pixel", got, err)
	}
	reader.ids.Pixels = nil
	if _, err := q.read(reader, p); err == nil {
		t.Fatal("accepted truncated readback")
	}
	reader.packet = nil
	p.Views[0].X++
	if _, err := q.read(reader, p); err == nil || reader.packet != nil {
		t.Fatal("read a stale panel")
	}
	e.cancelDrag()
	e.queuePick(origin.Sub(image.Pt(1, 0)), panel.Min, size, false)
	if e.pendingPick != nil || e.needsDraw() {
		t.Fatal("outside click caused a draw")
	}
}

func pickProxy(e *studio, i int) uuid.UUID {
	st, _ := world.StoreOf(e.view.w)
	return st.ID(e.view.cubes[i])
}

func queuedCenter(t *testing.T, e *studio, ctrl bool) *pixelPick {
	t.Helper()
	e.paint(testSize)
	at := center(e.viewRect(testSize))
	e.queuePick(at, at, testSize, ctrl)
	if e.pendingPick == nil {
		t.Fatal("no request")
	}
	return e.pendingPick
}

func TestPixelPickGesture(t *testing.T) {
	e := hierarchyStudio(t)
	index := 3
	id, from := e.nodes[index].id, e.nodes[index].local
	proxy := pickProxy(e, index)
	if id == proxy {
		t.Fatal("test needs distinct preview and authored ids")
	}
	q := queuedCenter(t, e, false)
	q.last = q.start.Add(image.Pt(80, 20))
	e.release()
	e.applyPick(q, proxy, true, nil)
	if e.drag != nil || e.pendingPick != nil || e.current().id != id || e.current().local == from {
		t.Fatal("fast drag lost", e.status, e.current())
	}
	e.execute(platform.KeyZ, true)
	if e.nodes[index].local != from {
		t.Fatal("one undo must restore position")
	}
	q = queuedCenter(t, e, false)
	e.applyPick(q, pickProxy(e, 0), true, nil)
	if e.drag == nil || e.selected != 0 {
		t.Fatal("held press did not start a drag")
	}
	e.cancelDrag()
	q = queuedCenter(t, e, true)
	e.applyPick(q, pickProxy(e, index), true, nil)
	if e.drag != nil || e.selected != index || len(e.group) != 2 {
		t.Fatal("ctrl selection", e.group)
	}
	q = queuedCenter(t, e, true)
	e.applyPick(q, pickProxy(e, index), true, nil)
	if e.selected != 0 || len(e.group) > 0 {
		t.Fatal("ctrl deselection", e.group)
	}
}

func TestPixelPickInvalidation(t *testing.T) {
	e := hierarchyStudio(t)
	e.pick(3, false)
	e.view.focus = e.nodes[0].pose.Position
	e.redraw()
	st, _ := world.StoreOf(e.view.w)
	proxy := pickProxy(e, 0)
	check := func(q *pixelPick, id uuid.UUID, err error) {
		t.Helper()
		e.applyPick(q, id, true, err)
		if e.selected != 3 || e.drag != nil || e.pendingPick != nil {
			t.Fatal("stale selection", e.selected)
		}
	}
	if e.view.pick(e.nodes, e.viewRect(testSize), center(e.viewRect(testSize))) == 3 {
		t.Fatal("need a different box hit")
	}
	// A press on what is no object starts a box, which Esc leaves without a trace.
	for _, id := range []uuid.UUID{{}, st.ID(e.view.grid[0]), uuid.NewV4()} {
		e.applyPick(queuedCenter(t, e, false), id, true, nil)
		if e.drag == nil || e.drag.box == nil {
			t.Fatal("no box on empty space")
		}
		e.execute(platform.KeyEscape, false)
		e.release()
		if e.selected != 3 || e.drag != nil {
			t.Fatal("cancelled box", e.selected)
		}
	}
	q := queuedCenter(t, e, false)
	q.revision++
	check(q, proxy, nil)
	q = queuedCenter(t, e, false)
	e.redraw()
	check(q, proxy, nil)
	q = queuedCenter(t, e, false)
	e.paintAt(testSize, testSize.Mul(2))
	check(q, proxy, nil)
	q = queuedCenter(t, e, false)
	e.cancelDrag()
	check(q, proxy, nil)
	q = queuedCenter(t, e, false)
	e.panelOpen = true
	check(q, proxy, nil)
	e.panelOpen = false
	q = queuedCenter(t, e, false)
	e.execute(platform.KeyEscape, false)
	check(q, proxy, nil)
	q = queuedCenter(t, e, false)
	check(q, uuid.UUID{}, errors.New("device lost"))
	if !strings.Contains(e.failed, "device lost") {
		t.Fatal("silent failure", e.status)
	}
	q = queuedCenter(t, e, false)
	e.release()
	e.applyPick(q, uuid.UUID{}, false, nil)
	if e.selected == 3 || e.drag != nil {
		t.Fatal("host without readback has no fallback")
	}
}

// Render two separated bars in a single foreground mesh. Its bounding box
// encloses the rear cube's center pixel, but the bars do not cover it.
func TestPixelPickDepth(t *testing.T) {
	dev, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendSoftware, NoFallback: true})
	if err != nil {
		t.Fatal(err)
	}
	defer dev.Close()
	r, err := render.New(dev, render.Config{ShadowSize: 64, ProbeSize: 16, NoBackgroundPrewarm: true})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	gate := &gfx.MeshData{}
	for _, x := range []float32{-.75, .35} {
		i := uint32(len(gate.Vertices) / 6)
		for _, p := range [][2]float32{{x, -.7}, {x + .4, -.7}, {x + .4, .7}, {x, .7}} {
			gate.Vertices = append(gate.Vertices, p[0], p[1], 0, 0, 0, 1)
		}
		gate.Indices = append(gate.Indices, i, i+1, i+2, i, i+2, i+3)
	}
	front, err := r.CreateMesh(gate)
	if err != nil {
		t.Fatal(err)
	}
	back, err := r.CreateMesh(shapes.CubeMesh())
	if err != nil {
		t.Fatal(err)
	}
	e := hierarchyStudio(t)
	v := testscene.View(161, 101)
	v.View = mgl32.Ident4()
	p := &gfx.FramePacket{Views: []gfx.View{v}, Instances: []gfx.Instance{
		{Mesh: front, Entity: pickProxy(e, 1), Transform: mgl32.Translate3D(0, 0, -2), Color: mgl32.Vec4{1, 1, 1, 1}},
		{Mesh: back, Entity: pickProxy(e, 3), Transform: mgl32.Translate3D(0, 0, -4), Color: mgl32.Vec4{1, 1, 1, 1}},
	}}
	st, _ := world.StoreOf(e.view.w)
	grid := st.ID(e.view.grid[0])
	// The helper uses the same mesh as the rear object. It covers the
	// center, so removing just its ID after readback would lose the hit.
	p.Instances = append(p.Instances, gfx.Instance{Mesh: back, Entity: grid, Transform: mgl32.Translate3D(0, 0, -1.5).Mul4(mgl32.Scale3D(.15, .15, .15)), Color: mgl32.Vec4{1, 1, 1, 1}})
	for range 3 {
		p.Frame++
		if err := r.Render(p); err != nil {
			t.Fatal(err)
		}
		ids, err := r.ReadIDs(p)
		if err != nil {
			t.Fatal(err)
		}
		if ids.At(80, 50) != grid {
			t.Fatal("helper must cover the gap")
		}
		ids, err = r.ReadIDsExcept(p, e.view.gridIDs)
		if err != nil {
			t.Fatal(err)
		}
		for _, test := range []struct{ x, want int }{{108, 1}, {80, 3}} {
			q := queuedCenter(t, e, false)
			e.release()
			id := ids.At(test.x, 50)
			e.applyPick(q, id, true, nil)
			if e.selected != test.want || id != pickProxy(e, test.want) {
				t.Fatal("wrong entity", test.x, id, e.selected, test.want)
			}
		}
		p.Instances[0], p.Instances[1], p.Instances[2] = p.Instances[1], p.Instances[2], p.Instances[0]
	}
}
