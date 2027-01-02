package film

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/graphics/render"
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
	visibility, forward      float32
}

// Reproject each shutter sample before combining colours. Keep a single
// exposure-weighted candidate per pixel, independent of subframe count.
type exposureHistory struct {
	previous, current *temporalFrame
	backward          bool
	future            []backSample
}

func (h *exposureHistory) begin(w, height int) {
	h.previous = h.current
	if h.backward && h.previous != nil && h.previous.width == w && h.previous.height == height {
		if len(h.future) != w*height {
			h.future = make([]backSample, w*height)
		} else {
			clear(h.future)
		}
	} else {
		h.future = nil
	}
	h.current = &temporalFrame{w, height, make([]temporalPixel, w*height)}
}

func (h *exposureHistory) accumulate(f *render.ReferenceFrame, band scanBand, weight float32) {
	spatial := temporalBand(f, h.previous, band.first)
	for i := band.top * f.Width; i < (f.Height-band.bottom)*f.Width; i++ {
		p := &h.current.pixels[band.first*f.Width+i]
		q := spatial.pixels[i]
		if q.object == 0 {
			continue
		}
		if h.future != nil {
			h.project(f, band.first, i, q, weight)
		}
		w := weight
		if p.visibility > 0 && !p.matches(q, p.depth) {
			// Incompatible contributions cancel by exposure weight. A
			// silhouette with equal support on both sides has no reliable
			// history. Never average colours across the boundary.
			cancel := min(w, p.visibility)
			w -= cancel
			p.visibility -= cancel
		}
		if w <= 0 {
			continue
		}
		if p.visibility == 0 {
			*p = q
			p.visibility = w
			continue
		}
		p.visibility += w
		t := w / p.visibility
		p.indirect = p.indirect.Add(q.indirect.Sub(p.indirect).Mul(t))
		p.depth += (q.depth - p.depth) * t
		p.normal = p.normal.Add(q.normal.Sub(p.normal).Mul(t)).Normalize()
		p.albedo = p.albedo.Add(q.albedo.Sub(p.albedo).Mul(t))
		p.roughness += (q.roughness - p.roughness) * t
		p.forward += (q.forward - p.forward) * t
	}
}

func spatialEstimate(f *render.ReferenceFrame) *temporalFrame {
	h := &temporalFrame{f.Width, f.Height, make([]temporalPixel, len(f.Pixels))}
	for i, p := range f.Pixels {
		c := p.Indirect
		if f.Denoised != nil {
			c = f.Denoised[i].Sub(p.Direct).Sub(p.Emission)
			if f.DirectCorrection != nil {
				c = c.Sub(f.DirectCorrection[i])
			}
		}
		h.pixels[i] = temporalPixel{c, p.Normal, p.Albedo, p.Depth, p.Roughness, p.Object, p.Layers, 1, 0}
	}
	return h
}

func (a temporalPixel) matches(b temporalPixel, depth float32) bool {
	return a.object == b.object && a.layers == b.layers &&
		mgl32.Abs(b.depth-depth) <= max(.002, .015*depth) &&
		a.normal.Dot(b.normal) > .94 && a.albedo.Sub(b.albedo).LenSqr() < .0025 &&
		mgl32.Abs(a.roughness-b.roughness) < .05
}

func (h *temporalFrame) lookup(a temporalPixel, p render.ReferencePixel, x, y int, panorama bool) (mgl32.Vec3, float32) {
	u, v := float32(x)+p.Motion[0], float32(y)+p.Motion[1]
	if !panorama && !(u > -1 && u < float32(h.width) && v > -1 && v < float32(h.height)) {
		return mgl32.Vec3{}, 0
	}
	x0, y0 := int(math.Floor(float64(u))), int(math.Floor(float64(v)))
	var sum mgl32.Vec3
	var weight float32
	for j := y0; j <= y0+1; j++ {
		for k := x0; k <= x0+1; k++ {
			idx := render.ReferenceIndex(k, j, h.width, h.height, panorama)
			if idx < 0 {
				continue
			}
			b := h.pixels[idx]
			if !a.matches(b, p.PreviousDepth) {
				continue
			}
			w := (1 - mgl32.Abs(u-float32(k))) * (1 - mgl32.Abs(v-float32(j))) * b.visibility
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
	if prev != nil && prev.height != f.Height {
		prev = nil
	}
	return temporalBand(f, prev, 0)
}

func temporalBand(f *render.ReferenceFrame, prev *temporalFrame, first int) *temporalFrame {
	now := spatialEstimate(f)
	if f.Denoised == nil {
		f.Denoised = make([]mgl32.Vec3, len(f.Pixels))
		for i, p := range f.Pixels {
			f.Denoised[i] = p.Beauty()
		}
	}
	if prev == nil || prev.width != f.Width || prev.height < f.Height+first {
		return now
	}
	for i, p := range f.Pixels {
		// Cuts, unmatched poses and the sky have no previous surface.
		if p.PreviousDepth <= 0 || p.Object == 0 {
			continue
		}
		x, y := i%f.Width, i/f.Width
		a := now.pixels[i]
		history, coverage := prev.lookup(a, p, x, y+first, f.Panorama)
		if coverage == 0 {
			continue
		}
		history = now.clip(a, x, y, history, f.Panorama)
		// A moving specular reflection may travel independently of its surface.
		weight := .5 * coverage
		if a.roughness < .25 || a.layers > 2 {
			weight *= .5
		}
		now.pixels[i].forward = weight
		f.Denoised[i] = f.Denoised[i].Add(history.Sub(a.indirect).Mul(weight))
	}
	return now
}

func (now *temporalFrame) clip(a temporalPixel, x, y int, history mgl32.Vec3, panorama bool) mgl32.Vec3 {
	// Clip history to the current surface's local range. An emitter
	// switching off or a revealed shadow must not leave a bright tail.
	lo, hi := a.indirect, a.indirect
	for j := y - 1; j <= y+1; j++ {
		for k := x - 1; k <= x+1; k++ {
			idx := render.ReferenceIndex(k, j, now.width, now.height, panorama)
			if idx < 0 {
				continue
			}
			b := now.pixels[idx]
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
	return history
}
