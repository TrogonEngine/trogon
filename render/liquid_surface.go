package render

import (
	"encoding/binary"
	"fmt"
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"math"
)

// LiquidSurface describes the upper particle envelope and the local
// particle velocity in world units per second. Dry points have Wet=false.
type LiquidSurface struct {
	Wet      bool
	Height   float32
	Velocity mgl32.Vec3
}

type liquidQuery struct {
	idx     gfx.SubmissionIndex
	poll    func([]byte) (bool, error)
	data    []byte
	pending int
}

// RequestSurface queues up to min(256, Particles) world XZ probes between
// frames. The query samples the latest submitted simulation step. It returns
// false when a previous request is still pending. Requires the graphics queue
// simulation and asynchronous buffer feedback.
func (l *Liquid) RequestSurface(xz []mgl32.Vec2) (bool, error) {
	return l.requestSurface(&l.probe, xz)
}
func (l *Liquid) requestSurface(q *liquidQuery, xz []mgl32.Vec2) (bool, error) {
	r := l.r
	if r == nil || r.closed {
		return false, gfx.ErrClosed
	}
	if r.inFrame {
		return false, fmt.Errorf("render: query a liquid between frames")
	}
	dev, ok := r.dev.(feedbackDevice)
	if !ok || l.async.dev != nil {
		return false, gfx.ErrUnsupported
	}
	if q.pending != 0 {
		return false, nil
	}
	if len(xz) == 0 || len(xz) > min(l.cfg.Particles, 256) {
		return false, fmt.Errorf("render: liquid queries require 1 to %d points", min(l.cfg.Particles, 256))
	}
	q.data = q.data[:0]
	for _, p := range xz {
		if !finite(p[:]...) {
			return false, fmt.Errorf("render: nonfinite liquid query position")
		}
		q.data = appendFloats(q.data, p[0], p[1], 0, 0)
	}
	if l.used == 0 {
		q.pending = len(xz)
		return true, nil
	}
	// added and guess are scratch arrays. The next step overwrites them
	// only after the queue has copied this result to independent staging.
	if err := r.dev.WriteBuffer(l.buffers[6], 0, q.data); err != nil {
		return false, err
	}
	c := &l.cmd
	c.Reset()
	c.BeginCompute()
	c.SetPipeline(r.liquids.programs.sample)
	c.SetBindGroup(groupLiquidCompute, l.group)
	c.Dispatch(uint32(len(xz)), 1, 1)
	c.EndPass()
	idx, poll, err := dev.SubmitFeedback(c, l.buffers[4], uint64(len(q.data)))
	if idx != 0 {
		r.last = idx
	}
	if err != nil {
		return false, err
	}
	q.idx, q.poll, q.pending = idx, poll, len(xz)
	return true, nil
}

// PollSurface consumes the result of RequestSurface in input order without
// waiting for the GPU. When false is returned dst is unchanged.
func (l *Liquid) PollSurface(dst []LiquidSurface) (bool, error) {
	return l.pollSurface(&l.probe, dst)
}
func (l *Liquid) pollSurface(q *liquidQuery, dst []LiquidSurface) (bool, error) {
	if l.r == nil || l.r.closed {
		return false, gfx.ErrClosed
	}
	if q.pending == 0 {
		return false, nil
	}
	if len(dst) != q.pending {
		return false, fmt.Errorf("render: expected %d liquid samples", q.pending)
	}
	if q.poll == nil {
		clear(dst)
	} else {
		ready, err := q.poll(q.data)
		if !ready && err == nil {
			return false, nil
		}
		q.poll = nil
		q.pending = 0
		if err != nil {
			return false, err
		}
		for i := range dst {
			word := func(n int) float32 { return math.Float32frombits(binary.LittleEndian.Uint32(q.data[16*i+4*n:])) }
			dst[i] = LiquidSurface{}
			if y := word(3); y >= l.cfg.Min[1] {
				dst[i] = LiquidSurface{Wet: true, Height: y, Velocity: mgl32.Vec3{word(0), word(1), word(2)}}
			}
		}
	}
	q.pending = 0
	return true, nil
}
