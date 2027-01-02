package studio

import (
	"fmt"
	"image"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

func (m *motionDesk) pause() { m.started = time.Time{} }

func (m *motionDesk) toggle(now time.Time) {
	if !m.started.IsZero() {
		m.pause()
		return
	}
	m.started, m.from = now, m.frame
}

// Time comes from the editor update loop. Late frames skip ahead without
// queuing renders or accumulating drift when FPS does not divide a second.
func (m *motionDesk) advance(now time.Time) bool {
	if m.started.IsZero() || now.Before(m.started) {
		return false
	}
	elapsed := now.Sub(m.started)
	frame := (m.from + int((int64(elapsed)*int64(m.doc.FPS)/int64(time.Second))%int64(m.doc.Frames))) % m.doc.Frames
	if frame == m.frame {
		return false
	}
	m.frame = frame
	return true
}

func (m *motionDesk) seek(frame int) {
	m.pause()
	n := m.doc.Frames
	m.frame = (frame%n + n) % n
}

func (m *motionDesk) key(key platform.Key, _ bool) bool {
	switch key {
	case platform.KeySpace:
		m.toggle(time.Now())
	case platform.KeyRight, platform.KeyLeft:
		if m.e.access.shift {
			m.seek(m.active().Adjacent(m.frame, key == platform.KeyRight))
		} else if key == platform.KeyLeft {
			m.seek(m.frame - 1)
		} else {
			m.seek(m.frame + 1)
		}
	default:
		return false
	}
	return true
}

func (m *motionDesk) markerX(frame int) int {
	return m.rail.Min.X + frame*(m.rail.Dx()-1)/max(1, m.doc.Frames-1)
}

// Clicking the bare track always seeks. Only dragging a visible marker
// changes timing. A rejected move keeps the key where it was.
func (m *motionDesk) track(pt image.Point, first bool) {
	width := max(1, m.rail.Dx()-1)
	frame := (max(0, min(width, pt.X-m.rail.Min.X))*(m.doc.Frames-1) + width/2) / width
	if first {
		m.draggingKey, m.movedKey = false, false
		best := 5
		y := pt.Y - (m.rail.Max.Y - 15)
		if y >= -6 && y <= 6 {
			for _, k := range m.active().Keys {
				dx := pt.X - m.markerX(k.Frame)
				if dist := max(dx, -dx); dist < best {
					best, frame = dist, k.Frame
					m.draggingKey = !m.active().Locked
				}
			}
		}
		m.seek(frame)
		return
	}
	if !m.draggingKey {
		m.seek(frame)
		return
	}
	if frame == m.frame {
		return
	}
	move := func() error {
		if err := m.active().Move(m.frame, frame, m.doc.Frames); err != nil {
			return err
		}
		m.frame = frame
		return nil
	}
	var err error
	if !m.movedKey {
		err = m.change(move)
		m.movedKey = err == nil
	} else {
		err = move()
	}
	m.s.problem = ""
	if err != nil {
		m.s.problem = err.Error()
	}
}

func (m *motionDesk) stroke(pt image.Point, first bool) {
	if first {
		m.pause()
		m.scrubbing = pt.In(m.rail)
		m.s.problem = ""
	}
	if m.scrubbing {
		m.track(pt, first)
		return
	}
	if !pt.In(m.picture) {
		return
	}
	if m.active().Locked || m.active().Hidden {
		m.s.problem = "Unlock and show the layer before moving it."
		return
	}
	if first {
		before := m.motionState
		before.doc = m.doc.Clone()
		m.changed = true
		m.undo = pushMotion(m.undo, before)
		m.redo = nil
	}
	p := pt.Sub(m.picture.Min)
	k := m.active().At(m.frame)
	k.X = float64(p.X*m.doc.Width) / float64(m.picture.Dx())
	k.Y = float64(p.Y*m.doc.Height) / float64(m.picture.Dy())
	// The compiled canvas shares the layer slice until a structural edit.
	m.active().Set(k)
}

func (m *motionDesk) paint(p painter, r image.Rectangle) {
	view := r
	view.Max.Y -= 40
	p.box(view, 4, theme.Edge, theme.Seam)
	picture := m.canvas.Preview(m.frame, view.Dx()*2, view.Dy()*2)
	// Show transparency on a quiet checkerboard. Exports keep the real alpha.
	for y := range picture.Rect.Dy() {
		for x := range picture.Rect.Dx() {
			i := picture.PixOffset(x, y)
			bg := uint32(36 + 7*((x/16+y/16)%2))
			a := uint32(255 - picture.Pix[i+3])
			for j := range 3 {
				picture.Pix[i+j] += byte((a*bg + 127) / 255)
			}
			picture.Pix[i+3] = 255
		}
	}
	w := max(1, min(view.Dx(), view.Dy()*m.doc.Width/m.doc.Height))
	h := max(1, min(view.Dy(), view.Dx()*m.doc.Height/m.doc.Width))
	start := view.Min.Add(image.Pt((view.Dx()-w)/2, (view.Dy()-h)/2))
	m.picture = image.Rectangle{Min: start, Max: start.Add(image.Pt(w, h))}
	p.picture(m.picture, scaleImage(picture, p.px(m.picture).Size()))
	label := "Play"
	if !m.started.IsZero() {
		label = "Pause"
	}
	bottom := r.Max.Y
	p.button(image.Rect(r.Min.X, bottom-33, r.Min.X+68, bottom-3), action{label: label}, button{field: "sheet/motion/play", do: func() { m.toggle(time.Now()) }})
	m.rail = image.Rect(r.Min.X+82, bottom-33, r.Max.X-5, bottom-3)
	left, right, y := m.rail.Min.X, m.rail.Max.X-1, bottom-18
	at := m.markerX
	p.box(image.Rect(left, y-2, right+1, y+2), 2, theme.Steel, theme.Steel)
	if pos := at(m.frame); pos > left {
		p.fill(image.Rect(left, y-2, pos, y+2), theme.Jade)
	}
	for _, k := range m.active().Keys {
		x := at(k.Frame)
		p.box(image.Rect(x-3, y-5, x+4, y+6), 2, theme.Bright, theme.Seam)
	}
	for _, cue := range m.doc.Events {
		x := at(cue.Frame)
		p.fill(image.Rect(x-2, y+8, x+3, y+13), theme.Jade)
	}
	x := at(m.frame)
	p.fill(image.Rect(x-1, y-11, x+2, y+11), theme.Orange)
	p.box(image.Rect(x-4, y-13, x+5, y-8), 2, theme.Orange, theme.Orange)
	m.s.canvas = m.picture
	m.s.scrub = m.rail
	p.register(m.rail, button{name: "Timeline", role: "slider", field: "sheet/motion/seek", value: fmt.Sprint(m.frame), do: func() { m.seek(m.frame + 1) }, slide: func(dir int) { m.seek(m.frame + dir) }})
}
