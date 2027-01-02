package studio

import (
	"fmt"
	"image"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// A press belongs to the exact panel and proxy mapping the user clicked.
// The pointer may move or be released before the next draw. Keep the
// gesture together until the ID pass resolves it at an app safe point.
type pixelPick struct {
	grid                          map[uuid.UUID]bool
	scene                         *project.Scene
	play                          *project.Preview
	revision, generation          uint64
	panel                         image.Rectangle
	out, size, pixel, start, last image.Point
	ctrl, released, submitted     bool
	menu                          bool        // open the menu of what is there
	skip                          []uuid.UUID // objects that clicks here reached before, which grid leaves out
}

func (e *studio) queuePick(pixel, pt, size image.Point, ctrl bool) {
	r := e.viewRect(size)
	out := e.lastOutput
	panel := image.Rectangle{Min: toPixels(r.Min, size, out), Max: toPixels(r.Max, size, out)}
	if !pixel.In(panel) || e.scene == nil || e.drag != nil {
		return
	}
	e.pendingPick = &pixelPick{scene: e.scene, play: e.play, revision: e.scene.Document.Revision(), generation: e.view.generation, grid: e.clickThrough(),
		panel: panel, out: out, size: size, pixel: pixel, start: pt, last: pt, ctrl: ctrl}
}

// read is called once, immediately after SystemDraw with the same front
// packet. The ID texture is panel-local, even on a high-density display.
// Release the large readback before posting the result to the app thread.
func (q *pixelPick) read(r gfx.IDReader, p *gfx.FramePacket) (uuid.UUID, error) {
	if p == nil || len(p.Views) != 1 {
		return uuid.UUID{}, fmt.Errorf("no single viewport to pick")
	}
	v := p.Views[0]
	if v.Target != gfx.TargetPanel || int(v.X) != q.panel.Min.X || int(v.Y) != q.panel.Min.Y || int(v.Width) != q.panel.Dx() || int(v.Height) != q.panel.Dy() {
		return uuid.UUID{}, fmt.Errorf("viewport changed before selection")
	}
	var ids *gfx.IDBuffer
	var err error
	if filtered, ok := r.(gfx.FilteredIDReader); ok {
		ids, err = filtered.ReadIDsExcept(p, q.grid)
	} else {
		ids, err = r.ReadIDs(p)
	}
	if err != nil {
		return uuid.UUID{}, err
	}
	if ids == nil || ids.Width != q.panel.Dx() || ids.Height != q.panel.Dy() || len(ids.Pixels) != ids.Width*ids.Height*4 {
		return uuid.UUID{}, fmt.Errorf("invalid viewport ID buffer")
	}
	at := q.pixel.Sub(q.panel.Min)
	return ids.At(at.X, at.Y), nil
}

func (e *studio) readPick(a *core.App, ctx *core.SystemCtx, out image.Point) {
	q := e.pendingPick
	if q == nil || q.submitted {
		return
	}
	if q.out != out || q.panel != e.panel(out.X, out.Y) || q.generation != e.view.generation {
		e.pendingPick = nil
		return
	}
	q.submitted = true
	r, present := ctx.Resource[gfx.Renderer]()
	reader, ok := r.(gfx.IDReader)
	var id uuid.UUID
	var err error
	if !present || r == nil {
		err = fmt.Errorf("renderer unavailable")
	} else if ok {
		packet, _ := ctx.MustResource[*gfx.Packets]().Front()
		id, err = q.read(reader, packet)
	}
	if postErr := a.Post(func() { e.applyPick(q, id, ok, err) }); postErr != nil {
		e.pendingPick = nil
		e.fail(postErr)
		e.painted = image.Point{}
	}
}

func (e *studio) applyPick(q *pixelPick, id uuid.UUID, supported bool, err error) {
	if e.pendingPick != q {
		return
	}
	e.pendingPick = nil
	if e.scene != q.scene || e.play != q.play || e.scene.Document.Revision() != q.revision ||
		e.view.generation != q.generation || e.size != q.size || e.lastOutput != q.out || e.access.inactive ||
		e.flat || e.design.on || e.char.on || e.game.host != nil || e.recording != nil || e.conflict != nil || e.accessScope() != "" || e.drag != nil {
		return
	}
	if e.win != nil {
		w, h := e.win.FramebufferSize()
		if image.Pt(w, h) != q.out || e.panel(w, h) != q.panel {
			return
		}
	}
	if err != nil {
		e.fail(fmt.Errorf("Viewport selection: %w", err))
		e.painted = image.Point{}
		return
	}
	index := -1
	if !supported {
		// Only hosts without ID readback use oriented boxes. A background
		// pixel on a capable host must never fall through to a proxy box.
		index = e.view.pick(e.nodes, e.viewRect(q.size), q.start, q.skip...)
	} else if id != (uuid.UUID{}) {
		st, _ := world.StoreOf(e.view.w)
		for i, proxy := range e.view.cubes {
			if st.ID(proxy) == id && i < len(e.nodes) && e.nodes[i].land == nil {
				index = i
				break
			}
		}
	}
	if q.menu {
		e.openMenu(index, q.start)
		return
	}
	if len(q.skip) > 0 {
		e.pickNext(index)
		return
	}
	e.selectAt(index, q.start, q.size, q.ctrl)
	if e.drag != nil {
		if q.last != q.start {
			e.dragTo(q.last, q.size)
		}
		if q.released {
			e.release()
		}
	}
}
