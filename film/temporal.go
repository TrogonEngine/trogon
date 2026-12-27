package film

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/render"
)

// Sequence.Sample preserves packet instance indices across the entire shot.
// Save a single spatial estimate so filtering never feeds back across frames.
type temporalFrame struct {
	width, height int
	pixels        []temporalPixel
}
type temporalPixel struct {
	indirect, normal, albedo mgl32.Vec3
	depth, roughness         float32
	object, layers           uint32
}

func spatialEstimate(f *render.ReferenceFrame) *temporalFrame {
	h := &temporalFrame{f.Width, f.Height, make([]temporalPixel, len(f.Pixels))}
	for i, p := range f.Pixels {
		c := p.Indirect
		if f.Denoised != nil {
			c = f.Denoised[i].Sub(p.Direct).Sub(p.Emission)
		}
		h.pixels[i] = temporalPixel{c, p.Normal, p.Albedo, p.Depth, p.Roughness, p.Object, p.Layers}
	}
	return h
}

func (a temporalPixel) matches(b temporalPixel, depth float32) bool {
	return a.object == b.object && a.layers == b.layers &&
		mgl32.Abs(b.depth-depth) <= max(.002, .015*depth) &&
		a.normal.Dot(b.normal) > .94 && a.albedo.Sub(b.albedo).LenSqr() < .0025 &&
		mgl32.Abs(a.roughness-b.roughness) < .05
}

func (h *temporalFrame) lookup(a temporalPixel, p render.ReferencePixel, x, y int) (mgl32.Vec3, float32) {
	u, v := float32(x)+p.Motion[0], float32(y)+p.Motion[1]
	if !(u > -1 && u < float32(h.width) && v > -1 && v < float32(h.height)) {
		return mgl32.Vec3{}, 0
	}
	x0, y0 := int(math.Floor(float64(u))), int(math.Floor(float64(v)))
	var sum mgl32.Vec3
	var weight float32
	for j := max(0, y0); j <= min(h.height-1, y0+1); j++ {
		for k := max(0, x0); k <= min(h.width-1, x0+1); k++ {
			b := h.pixels[j*h.width+k]
			if !a.matches(b, p.PreviousDepth) {
				continue
			}
			w := (1 - mgl32.Abs(u-float32(k))) * (1 - mgl32.Abs(v-float32(j)))
			sum = sum.Add(b.indirect.Mul(w))
			weight += w
		}
	}
	if weight < .5 {
		return mgl32.Vec3{}, 0
	}
	return sum.Mul(1 / weight), weight
}

func temporalDenoise(f *render.ReferenceFrame, prev *temporalFrame) *temporalFrame {
	now := spatialEstimate(f)
	if f.Denoised == nil {
		f.Denoised = make([]mgl32.Vec3, len(f.Pixels))
		for i, p := range f.Pixels {
			f.Denoised[i] = p.Beauty()
		}
	}
	if prev == nil || prev.width != f.Width || prev.height != f.Height {
		return now
	}
	for i, p := range f.Pixels {
		// Cuts, unmatched poses and the sky have no previous surface.
		if p.PreviousDepth <= 0 || p.Object == 0 {
			continue
		}
		x, y := i%f.Width, i/f.Width
		a := now.pixels[i]
		history, coverage := prev.lookup(a, p, x, y)
		if coverage == 0 {
			continue
		}
		// Clip history to the current surface's local range. An emitter
		// switching off or a revealed shadow must not leave a bright tail.
		lo, hi := a.indirect, a.indirect
		for j := max(0, y-1); j <= min(f.Height-1, y+1); j++ {
			for k := max(0, x-1); k <= min(f.Width-1, x+1); k++ {
				b := now.pixels[j*f.Width+k]
				if !a.matches(b, a.depth) {
					continue
				}
				for ch, c := range b.indirect {
					lo[ch] = min(lo[ch], c)
					hi[ch] = max(hi[ch], c)
				}
			}
		}
		for ch, c := range history {
			history[ch] = max(lo[ch], min(hi[ch], c))
		}
		// A moving specular reflection may travel independently of its surface.
		weight := .5 * coverage
		if a.roughness < .25 || a.layers > 2 {
			weight *= .5
		}
		f.Denoised[i] = f.Denoised[i].Add(history.Sub(a.indirect).Mul(weight))
	}
	return now
}
