package render

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// ReferencePreview combines independent captures of a still view. Use
// identical settings and geometry with a different seed for each capture.
// The zero value is ready for use. Raw frames and film passes are untouched.
type ReferencePreview struct {
	width, height, count int
	pixels               []previewPixel
}

type previewPixel struct {
	direct, indirect, emission mgl32.Vec3
	normal                     mgl32.Vec3
	scatter                    float32
	object, layers             uint32
}

// Add accumulates scene-linear light. Each capture has equal weight.
func (p *ReferencePreview) Add(f *ReferenceFrame) error {
	if f == nil || f.Width <= 0 || f.Height <= 0 || len(f.Pixels)/f.Width != f.Height || len(f.Pixels)%f.Width != 0 {
		return fmt.Errorf("render: invalid reference preview dimensions")
	}
	if p.count == 0 {
		p.width, p.height = f.Width, f.Height
		p.pixels = make([]previewPixel, len(f.Pixels))
	} else if p.width != f.Width || p.height != f.Height {
		return fmt.Errorf("render: reference preview size changed")
	}
	p.count++
	weight := 1 / float32(p.count)
	for i := range f.Pixels {
		sample, dst := &f.Pixels[i], &p.pixels[i]
		dst.object, dst.layers, dst.normal = sample.Object, sample.Layers, sample.Normal
		dst.direct = dst.direct.Add(sample.Direct.Sub(dst.direct).Mul(weight))
		dst.emission = dst.emission.Add(sample.Emission.Sub(dst.emission).Mul(weight))
		// Welford's second moment across all three channels catches
		// spectral colour variation even at constant luminance.
		delta := sample.Indirect.Sub(dst.indirect)
		dst.indirect = dst.indirect.Add(delta.Mul(weight))
		dst.scatter += delta.Dot(sample.Indirect.Sub(dst.indirect))
	}
	return nil
}

// Beauty returns one linear RGB value per pixel. With denoising enabled,
// smooth only noisy indirect light. Direct shadows and visible emitters
// retain their original samples. Two or more captures provide a variance.
func (p *ReferencePreview) Beauty(denoise bool) []mgl32.Vec3 {
	var variance []float32
	if denoise && p.count > 1 {
		variance = make([]float32, len(p.pixels))
		noisy := false
		for i := range variance {
			variance[i] = max(0, p.pixels[i].scatter) / (float32(p.count) * float32(p.count-1))
			noisy = noisy || variance[i] > 0
		}
		// Without a noisy pixel, no neighbour can supply a missing estimate.
		if !noisy {
			variance = nil
		}
	}
	return p.beauty(variance)
}

func (p *ReferencePreview) beauty(variance []float32) []mgl32.Vec3 {
	out := make([]mgl32.Vec3, len(p.pixels))
	for i := range p.pixels {
		out[i] = p.pixels[i].indirect
	}
	if variance != nil {
		p.estimateMisses(variance)
		next := make([]mgl32.Vec3, len(out))
		// A separable B-spline kernel sampled at increasing distances
		// suppresses fine grain first, then more widely spaced blotches.
		for level, step := range [...]int{1, 1, 2, 4} {
			p.filter(out, next, variance, step, [...]float32{1, .35, .12, .045}[level])
			out, next = next, out
		}
		p.filterOutliers(out, next, variance)
		out = next
	}
	for i := range out {
		out[i] = p.pixels[i].direct.Add(out[i]).Add(p.pixels[i].emission)
	}
	return out
}

// A few samples can agree by chance. After filtering, correct a noisy
// pixel only if even its closest colour neighbour differs by more than
// the surrounding spread. Thin lines have at least one matching neighbour.
func (p *ReferencePreview) filterOutliers(src, dst []mgl32.Vec3, variance []float32) {
	copy(dst, src)
	for y := 1; y < p.height-1; y++ {
		for x := 1; x < p.width-1; x++ {
			i := y*p.width + x
			if variance[i] <= 0 {
				continue
			}
			var sum mgl32.Vec3
			var squares, count float32
			closest := float32(math.MaxFloat32)
			for row := y - 1; row <= y+1; row++ {
				for j := row*p.width + x - 1; j <= row*p.width+x+1; j++ {
					if i == j || !p.pixels[i].sameSurface(&p.pixels[j]) {
						continue
					}
					delta := src[j].Sub(src[i])
					d2 := delta.LenSqr()
					closest = min(closest, d2)
					sum = sum.Add(delta)
					squares += d2
					count++
				}
			}
			if count < 6 || closest == 0 {
				continue
			}
			mean := sum.Mul(1 / count)
			spread := max(0, squares/count-mean.LenSqr())
			// Subtracting shared photon flux can leave roundoff in the
			// path variance. Even a black pixel can inherit it from nearby
			// hits. Below one float32 spacing at the scale of the proposed
			// change there is no evidence of noise to correct.
			const epsilon = 0x1p-23
			if variance[i] <= epsilon*epsilon*mean.LenSqr() {
				continue
			}
			// Preserve bright pinpoints with a well-resolved signal.
			if closest > spread && !(mean.Dot(src[i]) < 0 && mean.LenSqr() > 16*variance[i]) {
				dst[i] = src[i].Add(mean.Mul(1 - spread/closest))
			}
		}
	}
}

// The opaque ID can stay the same across a transparent silhouette or a
// crease. Layer counts and centre-ray normals separate those surfaces.
func (a *previewPixel) sameSurface(b *previewPixel) bool {
	return a.object == b.object && a.layers == b.layers && a.normal.Sub(b.normal).LenSqr() <= .2
}

// When all paths miss a small light, both the mean and the measured noise
// are zero. Estimate the uncertainty from neighbouring hits, never from
// other misses. This keeps the estimate local and independent of scan order.
func (p *ReferencePreview) estimateMisses(variance []float32) {
	for i, v := range variance {
		here := &p.pixels[i]
		if v != 0 || here.indirect != (mgl32.Vec3{}) {
			continue
		}
		x, y := i%p.width, i/p.width
		var sum float32
		hits := 0
		for row := max(0, y-1); row <= min(p.height-1, y+1); row++ {
			for col := max(0, x-1); col <= min(p.width-1, x+1); col++ {
				j := row*p.width + col
				other := &p.pixels[j]
				if variance[j] > 0 && other.indirect != (mgl32.Vec3{}) && here.sameSurface(other) {
					sum += variance[j]
					hits++
				}
			}
		}
		if hits >= 2 {
			variance[i] = sum / float32(hits)
		}
	}
}

func (p *ReferencePreview) filter(src, dst []mgl32.Vec3, variance []float32, step int, tolerance float32) {
	kernel := [5]float32{1, 4, 6, 4, 1}
	for i, center := range src {
		if variance[i] <= 0 {
			dst[i] = center
			continue
		}
		x, y := i%p.width, i/p.width
		here := &p.pixels[i]
		var delta mgl32.Vec3
		total := float32(36)
		for dy, wy := range kernel {
			qy := y + (dy-2)*step
			if qy < 0 || qy >= p.height {
				continue
			}
			for dx, wx := range kernel {
				qx := x + (dx-2)*step
				if qx < 0 || qx >= p.width {
					continue
				}
				j := qy*p.width + qx
				there := &p.pixels[j]
				if i == j || !here.sameSurface(there) {
					continue
				}
				noise := tolerance * (variance[i] + variance[j])
				if noise <= 0 {
					continue
				}
				change := src[j].Sub(center)
				diff := change.LenSqr()
				// Discount the difference predicted by sampling noise. A
				// repeatable difference instead marks a real colour edge.
				excess := max(0, diff-1.5*noise)
				if excess > 12*noise {
					continue
				}
				w := wx * wy * float32(math.Exp(-float64(excess/(1.25*noise))))
				delta = delta.Add(change.Mul(w))
				total += w
			}
		}
		dst[i] = center.Add(delta.Mul(1 / total))
	}
}
