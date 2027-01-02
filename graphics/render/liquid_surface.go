package render

import (
	"fmt"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// LiquidSurface is the top of a liquid above one point: its height and the
// velocity of the particle there, in metres and seconds. A point without
// liquid has Wet false.
type LiquidSurface struct {
	Wet      bool
	Height   float32
	Velocity mgl32.Vec3
}

// maxLiquidQuery is the number of points in one request.
const maxLiquidQuery = 256

// liquidQuery is a request on its way back from the GPU.
type liquidQuery struct {
	idx     gfx.SubmissionIndex
	poll    func([]byte) (bool, error) // nil for an empty liquid
	data    []byte
	pending int // points
}

func (q *liquidQuery) drop(r *Renderer) {
	if q.poll != nil {
		_ = r.dev.Wait(q.idx)
		_, _ = q.poll(nil)
	}
	*q = liquidQuery{}
}

// RequestSurface asks for the surface at up to 256 points, X and Z in the
// world, as the last step left it. A liquid with fewer Particles takes that
// many points. Call it between frames. It returns false while an earlier
// request waits for PollSurface. It needs a device that reads buffers back
// beside the frame, and no Config.AsyncCompute.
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
		return false, fmt.Errorf("render: liquid queries need buffer feedback on the graphics queue: %w", gfx.ErrUnsupported)
	}
	if q.pending != 0 {
		return false, nil
	}
	if most := min(l.cfg.Particles, maxLiquidQuery); len(xz) == 0 || len(xz) > most {
		return false, fmt.Errorf("render: a liquid query has 1 to %d points", most)
	}
	q.data = q.data[:0]
	for _, p := range xz {
		if !finite(p[:]...) {
			return false, fmt.Errorf("render: a liquid query has an infinite position")
		}
		q.data = appendFloats(q.data, p[0], p[1], 0, 0)
	}
	if l.used == 0 {
		q.pending = len(xz)
		return true, nil
	}
	// A step fills both arrays again before it reads them, and this
	// submission has copied the answer by then.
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

// PollSurface takes the answer to RequestSurface, in the order of its points.
// It never waits: until the answer is there it returns false and leaves dst.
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
		return false, fmt.Errorf("render: the liquid query has %d points, not %d", q.pending, len(dst))
	}
	if q.poll == nil {
		clear(dst)
		q.pending = 0
		return true, nil
	}
	ready, err := q.poll(q.data)
	if !ready && err == nil {
		return false, nil
	}
	q.poll, q.pending = nil, 0
	if err != nil {
		return false, err
	}
	for i := range dst {
		at := q.data[16*i:]
		dst[i] = LiquidSurface{}
		if y := readStreamFloat(at[12:]); y >= l.cfg.Min[1] {
			dst[i] = LiquidSurface{Wet: true, Height: y, Velocity: readStreamVec(at)}
		}
	}
	return true, nil
}
