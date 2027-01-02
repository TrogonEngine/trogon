package film

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
)

// Check every scanline at each nonzero exposure sample. This costs CPU
// pose samples but avoids a GPU capture per row on static parts of a shot.
func (s Sequence) bandHeight(r *render.Renderer, base *gfx.FramePacket, job Job, frame, y, height int) (int, error) {
	if job.BandPixels == 0 {
		return min(max(1, job.BandRows), height-y), nil
	}
	rows := job.BandRows
	if rows == 0 {
		rows = 32
	}
	samples := job.shutter(s)
try:
	for n := min(rows, height-y); n > 1; n = (n + 1) / 2 {
		for _, sample := range samples {
			at := float64(frame) + sample.offset
			mid, _, err := s.capturePose(base, job, s.exposure(frame, at+job.scanDelay(s.FPS, y, n, height)))
			if err != nil {
				return 0, err
			}
			for j := y; j < y+n; j++ {
				line, _, err := s.capturePose(base, job, s.exposure(frame, at+job.scanDelay(s.FPS, j, 1, height)))
				if err != nil {
					return 0, err
				}
				if !closeScanPose(r, &mid, &line, j, job.BandPixels) {
					continue try
				}
			}
		}
		return n, nil
	}
	return 1, nil
}

func closeScanPose(r *render.Renderer, a, b *gfx.FramePacket, y int, tolerance float32) bool {
	va, vb := a.Views[0], b.Views[0]
	if va.Lens.Cut != vb.Lens.Cut || va.Lens.FStop != vb.Lens.FStop || va.Lens.FocusDistance != vb.Lens.FocusDistance {
		return false
	}
	if len(a.GPUEmitters) != 0 || len(a.Plays) != 0 {
		return false
	}
	for i, l := range a.Lights {
		if l.Position != b.Lights[i].Position || l.Intensity != b.Lights[i].Intensity {
			return false
		}
	}
	vp, other := va.Proj.Mul4(va.View), vb.Proj.Mul4(vb.View)
	scale := mgl32.Vec2{.5 * float32(va.Width), -.5 * float32(va.Height)}
	for k, instance := range a.Instances {
		target := b.Instances[k]
		if instance.Color != target.Color || instance.Palette != 0 || instance.Morphs.Count != 0 {
			return false
		}
		center, half, ok := r.RigidBounds(instance.Mesh)
		if !ok {
			return false
		}
		if vp == other && instance.Transform == target.Transform {
			continue
		}
		from, to := vp.Mul4(instance.Transform), other.Mul4(target.Transform)
		lo, hi := float32(math.MaxFloat32), float32(-math.MaxFloat32)
		var worst float32
		for corner := range 8 {
			p := center
			for axis := range 3 {
				if corner&(1<<axis) != 0 {
					p[axis] += half[axis]
				} else {
					p[axis] -= half[axis]
				}
			}
			u, v := from.Mul4x1(p.Vec4(1)), to.Mul4x1(p.Vec4(1))
			if !(min(u[3], v[3]) > 1e-5) {
				return false
			}
			ay, by := scale[1]*(u[1]/u[3]-1), scale[1]*(v[1]/v[3]-1)
			lo, hi = min(lo, ay, by), max(hi, ay, by)
			dx, dy := scale[0]*(u[0]/u[3]-v[0]/v[3]), ay-by
			worst = max(worst, dx*dx+dy*dy)
		}
		// Include a pixel on both sides for jittered samples.
		if lo <= float32(y+2) && hi >= float32(y-1) && worst > tolerance*tolerance {
			return false
		}
	}
	return true
}
