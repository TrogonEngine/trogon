package window

import (
	"sync"

	"github.com/gogpu/gpucontext"
)

// Pen is the most recent stylus sample in logical window coordinates.
// It is live device state, independent of the recorded touch input.
type Pen struct {
	ID                            int
	X, Y                          float64
	Pressure, TiltX, TiltY, Twist float32
	InRange, Down, Eraser, Barrel bool
}

type stylus struct {
	mu     sync.Mutex
	sample Pen
}

func (p *Plugin) Pen() Pen { p.pen.mu.Lock(); defer p.pen.mu.Unlock(); return p.pen.sample }
func (s *stylus) push(ev gpucontext.PointerEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ev.Type == gpucontext.PointerCancel || ev.Type == gpucontext.PointerLeave {
		s.sample = Pen{}
		return
	}
	down := s.sample.Down && s.sample.ID == ev.PointerID
	if ev.Type == gpucontext.PointerDown {
		down = true
	} else if ev.Type == gpucontext.PointerUp {
		down = false
	}
	eraser := ev.Button == gpucontext.ButtonEraser || ev.Buttons&gpucontext.ButtonsEraser != 0
	if down && s.sample.Down && s.sample.ID == ev.PointerID {
		eraser = eraser || s.sample.Eraser
	}
	s.sample = Pen{ID: ev.PointerID, X: ev.X, Y: ev.Y, Pressure: min(1, max(0, ev.Pressure)), TiltX: ev.TiltX, TiltY: ev.TiltY, Twist: ev.Twist, InRange: true, Down: down, Eraser: eraser, Barrel: ev.Buttons&gpucontext.ButtonsRight != 0}
}
