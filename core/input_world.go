package core

// Input of step-only worlds (WorldConfig.StepOnly). Such a world owns an
// Input of its own: what an agent pushes to it is applied on the world's
// next requested tick, never on a free tick of the App, and never reaches
// the App's input, which the human at the editor keeps. Its lasting state
// (buttons held, axes, pointer, focus) is part of the world's state hash.

// Input returns the input of w: its own for a step-only world, the App's
// otherwise.
func (w *World) Input() *Input {
	if w.input != nil {
		return w.input
	}
	return &w.app.frame.input
}

// InputSnapshot returns the input snapshot of w's current tick: its own
// for a step-only world, the App's resource *InputSnapshot otherwise. A
// per-world system reads it in place of the App's resource, and declares
// ReadsRes *InputSnapshot as it would for that.
func (w *World) InputSnapshot() *InputSnapshot { return w.Input().Snapshot() }

// SaveSnapshot returns a copy of the current snapshot, for a checkpoint.
func (in *Input) SaveSnapshot() InputSnapshot {
	s := in.snap
	s.events = append([]InputEvent(nil), in.snap.events...)
	return s
}

// RestoreSnapshot puts back a snapshot SaveSnapshot returned and drops the
// events queued since the last tick: they belong to the abandoned future.
func (in *Input) RestoreSnapshot(s InputSnapshot) {
	in.mu.Lock()
	in.queue = in.queue[:0]
	in.mu.Unlock()
	events := in.snap.events[:0]
	in.snap = s
	in.snap.events = append(events, s.events...)
}

// Rewind puts back the buttons, axes and pointer of a snapshot SaveSnapshot
// returned, for a game that goes back while the App runs on: the tick, the
// connected controllers and the queued events stay as they are.
func (in *Input) Rewind(s InputSnapshot) {
	now := &in.snap
	now.down, now.touches, now.touching, now.last = s.down, s.touches, s.touching, s.last
	now.pointerX, now.pointerY = s.pointerX, s.pointerY
	for i := range now.pads {
		now.pads[i].down, now.pads[i].axes = s.pads[i].down, s.pads[i].axes
	}
}

// hashTo feeds the snapshot's lasting state to h: focus, buttons down,
// axes and pointer. Per-tick edges, motion and events are left out; what
// they changed is in the state they changed.
func (s *InputSnapshot) hashTo(h *StateHasher) {
	h.Bool(s.blurred)
	for d := range s.down {
		for _, word := range s.down[d] {
			h.Uint64(word)
		}
	}
	s.pads.hashTo(h)
	h.Int64(int64(s.last))
	s.hashTouches(h)
	h.Float32(s.pointerX)
	h.Float32(s.pointerY)
}
