package render

import (
	"context"
	"fmt"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// PacedFrame borrows the current full frame or its generated predecessor.
// Draw the HUD and present the texture inside the callback on the render
// thread. It may be reused as soon as the next Render starts.
type PacedFrame struct {
	Texture       gfx.TextureID
	Format        gfx.TextureFormat
	Width, Height uint32
	Generated     bool
	Deadline      time.Time
}

// FramePacer is for a single offscreen temporal view. Interval is the
// display period, e.g. time.Second/120. A zero interval selects 60 Hz.
// Use a separate pacer for each independently presented view.
type FramePacer struct {
	Interval time.Duration
	last     time.Time
	frame    uint64
	renderer *Renderer
	view     int
	now      func() time.Time
	wait     func(context.Context, time.Time) error
}

func waitForDisplay(ctx context.Context, deadline time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	delay := time.Until(deadline)
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Present waits for the display deadlines and calls show once per output.
// An interrupted pair, camera cut, missed midpoint or discontinuity goes
// straight to a real frame. Late frames never trigger a catch-up burst.
func (p *FramePacer) Present(ctx context.Context, r *Renderer, view int, show func(PacedFrame) error) error {
	if r == nil || r.closed {
		return gfx.ErrClosed
	}
	if r.inFrame || show == nil || view < 0 || view >= len(r.views) || p.Interval < 0 {
		return fmt.Errorf("render: invalid paced presentation")
	}
	t := &r.views[view]
	if t.surface || t.out == 0 || !r.temporal() || t.taa.last.frame != r.stats.Frames || r.lastIncomp {
		return fmt.Errorf("render: pacing requires a completed offscreen temporal view: %w", gfx.ErrUnsupported)
	}
	if p.renderer == r && p.view == view && p.frame == r.stats.Frames {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	now, wait := p.now, p.wait
	if now == nil {
		now = time.Now
	}
	if wait == nil {
		wait = waitForDisplay
	}
	dt := p.Interval
	if dt == 0 {
		dt = time.Second / 60
	}
	emit := func(id gfx.TextureID, format gfx.TextureFormat, generated bool) error {
		deadline := p.last.Add(dt)
		if at := now(); at.After(deadline) {
			deadline = at
		}
		if err := wait(ctx, deadline); err != nil {
			return err
		}
		at := now()
		// The timer itself can miss the midpoint. Keep the last real
		// deadline so the next emit can show the full frame immediately.
		if generated && !at.Before(p.last.Add(dt+dt/2)) {
			return nil
		}
		p.last = at
		return show(PacedFrame{Texture: id, Format: format, Width: t.nativeW, Height: t.nativeH, Generated: generated, Deadline: deadline})
	}
	consecutive := p.renderer == r && p.view == view && p.frame+1 == r.stats.Frames
	if consecutive && t.taa.last.age > 0 && now().Before(p.last.Add(dt+dt/2)) {
		mid, ok, err := r.InterpolateView(view)
		if err != nil {
			return err
		}
		if ok && now().Before(p.last.Add(dt+dt/2)) {
			// Do not replay a midpoint if a presentation callback fails.
			p.renderer = nil
			if err = emit(mid, t.taa.generatedFormat, true); err != nil {
				return err
			}
		}
	}
	if err := emit(t.out, t.outFormat, false); err != nil {
		return err
	}
	p.renderer, p.view, p.frame = r, view, r.stats.Frames
	return nil
}
