package render

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// ReferencePreview combines independent captures of a still view. Use
// identical settings and geometry with a different seed for each capture,
// and ReferenceSettings.Signed for spectral ones.
// The zero value is ready for use. Raw frames and film passes are untouched.
type ReferencePreview struct {
	width, height, count int
	pixels               []previewPixel
	covariance           []colorCovariance
	panorama             bool
}

func panoramaUV(p mgl32.Vec3) mgl32.Vec2 {
	x, y, z := float64(p[0]), float64(p[1]), float64(p[2])
	return mgl32.Vec2{float32(.5 + math.Atan2(x, -z)/(2*math.Pi)), float32(.5 - math.Atan2(y, math.Hypot(x, z))/math.Pi)}
}

// ReferenceIndex maps an image-space tap to a pixel index. A planar
// image returns -1 outside its bounds. On the sphere, crossing a pole
// reflects latitude and moves halfway around the equator.
func ReferenceIndex(x, y, width, height int, panorama bool) int {
	if uint(x) < uint(width) && uint(y) < uint(height) {
		return y*width + x
	}
	if !panorama || width <= 0 || height <= 0 {
		return -1
	}
	y %= 2 * height
	if y < 0 {
		y += 2 * height
	}
	if y >= height {
		y = 2*height - 1 - y
		x += width / 2
	}
	x %= width
	if x < 0 {
		x += width
	}
	return y*width + x
}

type previewPixel struct {
	direct, indirect, emission mgl32.Vec3
	normal                     mgl32.Vec3
	aperture                   mgl32.Vec3 // lens-weighted inverse depth, second moment and visible mass
	scatter                    float32
	object, layers             uint32
}

// Add accumulates scene-linear light. Each capture has equal weight.
func (p *ReferencePreview) Add(f *ReferenceFrame) error {
	return p.add(f, nil, nil)
}

func (p *ReferencePreview) add(f *ReferenceFrame, aperture, area []mgl32.Vec3) error {
	if f == nil || f.Width <= 0 || f.Height <= 0 || len(f.Pixels)/f.Width != f.Height || len(f.Pixels)%f.Width != 0 {
		return fmt.Errorf("render: invalid reference preview dimensions")
	}
	if p.count == 0 {
		p.width, p.height = f.Width, f.Height
		p.panorama = f.Panorama
		p.pixels = make([]previewPixel, len(f.Pixels))
	} else if p.width != f.Width || p.height != f.Height || p.panorama != f.Panorama {
		return fmt.Errorf("render: reference preview size changed")
	}
	p.count++
	weight := 1 / float32(p.count)
	for i := range f.Pixels {
		sample, dst := &f.Pixels[i], &p.pixels[i]
		dst.object, dst.layers, dst.normal = sample.Object, sample.Layers, sample.Normal
		if aperture != nil {
			dst.aperture = dst.aperture.Add(aperture[i].Sub(dst.aperture).Mul(weight))
		}
		var isolated ReferencePixel
		if area != nil {
			isolated.Indirect = area[i]
			sample = &isolated
		}
		dst.direct = dst.direct.Add(sample.Direct.Sub(dst.direct).Mul(weight))
		dst.emission = dst.emission.Add(sample.Emission.Sub(dst.emission).Mul(weight))
		// Welford's second moment across all three channels catches
		// spectral colour variation even at constant luminance.
		delta := sample.Indirect.Sub(dst.indirect)
		dst.indirect = dst.indirect.Add(delta.Mul(weight))
		dst.scatter += delta.Dot(sample.Indirect.Sub(dst.indirect))
		if p.covariance != nil && p.count > 1 {
			p.covariance[i].add(delta, sample.Indirect.Sub(dst.indirect))
		}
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
	margin := 1
	if p.panorama {
		margin = 0
	}
	for y := margin; y < p.height-margin; y++ {
		for x := margin; x < p.width-margin; x++ {
			i := y*p.width + x
			if variance[i] <= 0 {
				continue
			}
			var sum mgl32.Vec3
			var squares, count float32
			closest := float32(math.MaxFloat32)
			for row := y - 1; row <= y+1; row++ {
				for col := x - 1; col <= x+1; col++ {
					j := ReferenceIndex(col, row, p.width, p.height, p.panorama)
					if i == j || !p.pixels[i].sameSurface(&p.pixels[j]) {
						continue
					}
					if p.spectralWeight(i, j, src[i], src[j], variance[i]+variance[j]) < .1 {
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
	return a.object == b.object && a.layers == b.layers && a.normal.Sub(b.normal).LenSqr() <= .2 && apertureMatch(a.aperture, b.aperture) > .04
}

// Compare the first two normalized inverse-depth moments. A large change
// in either foreground coverage or spread is evidence of a defocused edge
// even when the central rays strike the same triangle.
func apertureMatch(a, b mgl32.Vec3) float32 {
	if a == b {
		return 1
	}
	if a[2] <= 0 || b[2] <= 0 {
		return 0
	}
	u, v := a[0]/a[2], b[0]/b[2]
	u2, v2 := a[1]/a[2], b[1]/b[2]
	norm := max(u2, v2, 1e-8)
	df := (u2 - v2) / norm
	dm := (a[2] - b[2]) / max(a[2], b[2])
	delta := (u-v)*(u-v)/norm + df*df + dm*dm
	return 1 / (1 + 60*delta)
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
		for row := y - 1; row <= y+1; row++ {
			for col := x - 1; col <= x+1; col++ {
				j := ReferenceIndex(col, row, p.width, p.height, p.panorama)
				if j < 0 {
					continue
				}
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
			for dx, wx := range kernel {
				qx := x + (dx-2)*step
				j := ReferenceIndex(qx, qy, p.width, p.height, p.panorama)
				if j < 0 {
					continue
				}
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
				w := wx * wy * float32(math.Exp(-float64(excess/(1.25*noise)))) * apertureMatch(here.aperture, there.aperture)
				w *= p.spectralWeight(i, j, center, src[j], noise)
				delta = delta.Add(change.Mul(w))
				total += w
			}
		}
		dst[i] = center.Add(delta.Mul(1 / total))
	}
}
