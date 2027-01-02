package core

import "math"

// MaxTouches is how many fingers a touch screen reports at once.
const MaxTouches = 10

// Touch is one finger on a touch screen. Places are in physical pixels of the
// window.
type Touch struct {
	Finger         int     // its button code of [DeviceTouch]; the first finger is 0
	X, Y           float32 // now, or where it was lifted
	StartX, StartY float32 // where it came down
	MoveX, MoveY   float32 // since the previous tick
	Ticks          uint32  // how many ticks it has been down, 0 in the first
	Down           bool    // false in the tick in which it was lifted
	Began          bool    // it came down in this tick
	Cancelled      bool    // it was taken away and not lifted: this is no tap
}

// Distance returns how far the finger is from where it came down.
func (t Touch) Distance() float32 { return hypot(t.X-t.StartX, t.Y-t.StartY) }

// Touches appends the fingers on the touch screen to dst, by number, with
// those lifted in this tick. A finger keeps its number until it is lifted.
func (s *InputSnapshot) Touches(dst []Touch) []Touch {
	for i := range s.touches {
		if t := s.touches[i]; t.Down || s.released[DeviceTouch].has(uint16(i)) {
			t.Finger = i
			dst = append(dst, t)
		}
	}
	return dst
}

// Pinch returns what two fingers did since the previous tick: how much they
// spread, above 1 to zoom in, and how far the point between them moved. It
// reports false unless exactly two fingers are down.
func (s *InputSnapshot) Pinch() (zoom, moveX, moveY float32, ok bool) {
	var two [2]*Touch
	n := 0
	for i := range s.touches {
		if s.touches[i].Down {
			if n == len(two) {
				return 1, 0, 0, false
			}
			two[n] = &s.touches[i]
			n++
		}
	}
	if n < len(two) {
		return 1, 0, 0, false
	}
	a, b := two[0], two[1]
	zoom = 1
	x, y := b.X-a.X, b.Y-a.Y
	if before := hypot(x-(b.MoveX-a.MoveX), y-(b.MoveY-a.MoveY)); before > 0 {
		zoom = hypot(x, y) / before
	}
	return zoom, (a.MoveX + b.MoveX) / 2, (a.MoveY + b.MoveY) / 2, true
}

func hypot(x, y float32) float32 {
	return float32(math.Sqrt(float64(x*x) + float64(y*y)))
}

func (s *InputSnapshot) beginTouches() {
	for i := range s.touches {
		if t := &s.touches[i]; t.Down {
			t.Ticks, t.Began, t.MoveX, t.MoveY = t.Ticks+1, false, 0, 0
		}
	}
}

// touch follows a finger, before its button changes.
func (s *InputSnapshot) touch(ev InputEvent) {
	t := &s.touches[ev.Code]
	if ev.Kind == InputPress && !t.Down {
		*t = Touch{X: ev.X, Y: ev.Y, StartX: ev.X, StartY: ev.Y, Down: true, Began: true}
		return
	}
	if !t.Down {
		return
	}
	if ev.Kind != InputTouchCancel {
		t.MoveX += ev.X - t.X
		t.MoveY += ev.Y - t.Y
		t.X, t.Y = ev.X, ev.Y
	}
	switch ev.Kind {
	case InputTouchCancel:
		t.Cancelled = true
		s.down[DeviceTouch].clear(ev.Code)
		s.released[DeviceTouch].set(ev.Code)
		t.Down = false
	case InputRelease:
		t.Down = false
	}
}

// cancelTouches follows the loss of the focus.
func (s *InputSnapshot) cancelTouches() {
	for i := range s.touches {
		if t := &s.touches[i]; t.Down {
			t.Down, t.Cancelled = false, true
		}
	}
}

func (s *InputSnapshot) hashTouches(h *StateHasher) {
	h.Bool(s.touching)
	for i := range s.touches {
		if t := &s.touches[i]; t.Down {
			h.Int64(int64(i))
			h.Uint32(t.Ticks)
			for _, v := range [...]float32{t.X, t.Y, t.StartX, t.StartY} {
				h.Float32(v)
			}
		}
	}
}
