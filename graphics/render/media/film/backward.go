package film

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/graphics/render"
)

// Back-project the next shutter exposure to the pending frame using actual
// surface motion. Using the target's motion with a reversed sign would
// sample the occluder precisely where disocclusions need the most help.
type backSample struct {
	light  mgl32.Vec3
	weight float32
}

func (h *exposureHistory) project(f *render.ReferenceFrame, first, i int, source temporalPixel, weight float32) {
	p := f.Pixels[i]
	if !(p.PreviousDepth > 0) || source.object == 0 {
		return
	}
	u := float32(i%f.Width) + p.Motion[0]
	v := float32(i/f.Width+first) + p.Motion[1]
	x, y := int(math.Floor(float64(u))), int(math.Floor(float64(v)))
	prev := h.previous
	for row := y; row <= y+1; row++ {
		for col := x; col <= x+1; col++ {
			j := render.ReferenceIndex(col, row, prev.width, prev.height, f.Panorama)
			if j < 0 {
				continue
			}
			target := prev.pixels[j]
			if target.visibility <= 0 || !source.matches(target, p.PreviousDepth) {
				continue
			}
			w := weight * (1 - mgl32.Abs(u-float32(col))) * (1 - mgl32.Abs(v-float32(row)))
			b := &h.future[j]
			b.light = b.light.Add(source.indirect.Mul(w))
			b.weight += w
		}
	}
}

// Resolve the previous exposure only after all samples of its successor.
// Never feed a temporal estimate back into another frame's history.
func (h *exposureHistory) refine(f *render.ReferenceFrame) {
	for i, b := range h.future {
		if b.weight < .5 {
			continue
		}
		a := h.previous.pixels[i]
		incoming := h.previous.clip(a, i%f.Width, i/f.Width, b.light.Mul(1/b.weight), f.Panorama)
		current := f.Denoised[i].Sub(f.Pixels[i].Emission).Sub(f.Pixels[i].Direct)
		if f.DirectCorrection != nil {
			current = current.Sub(f.DirectCorrection[i])
		}
		coverage := min(1, b.weight) * a.visibility
		if a.roughness < .25 || a.layers > 2 {
			coverage *= .5
		}
		// A full forward pair contributes two independent observations.
		// A previously occluded pixel contributes just its current one.
		mix := coverage / (1/(1-a.forward) + coverage)
		f.Denoised[i] = f.Denoised[i].Add(incoming.Sub(current).Mul(mix))
	}
}

// A completed frame waits at most one exposure for its backward pass.
// Keep its own checkpoint directory until publication succeeds.
type pendingExposure struct {
	path     string
	frame    *render.ReferenceFrame
	receipt  receipt
	compress bool
	header   frameHeader
	parts    *frameStrips
}

func (p pendingExposure) finish() error {
	if err := publish(p.path, p.frame, p.receipt, p.compress, p.header); err != nil {
		return err
	}
	if p.parts != nil {
		return p.parts.cleanup()
	}
	return nil
}
