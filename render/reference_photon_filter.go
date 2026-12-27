package render

import "github.com/go-gl/mathgl/mgl32"

type referenceNoise struct {
	sparse      bool
	paths       []float32
	photons     []photonEstimate
	secondary   []photonGuide
	worldRadius float32
	radius      float32 // gather radius in pixels at unit view depth
}

type photonGuide struct {
	receiver                 uint32
	depth                    float32
	normal, position, albedo mgl32.Vec3
}

func photonRGB(word uint32) mgl32.Vec3 {
	return mgl32.Vec3{float32(word & 255), float32(word >> 8 & 255), float32(word >> 16 & 255)}.Mul(1.0 / 255)
}

func (n *referenceNoise) guide(pixels []ReferencePixel, i int) photonGuide {
	if n.secondary != nil && n.secondary[i].receiver != 0 {
		return n.secondary[i]
	}
	p := &pixels[i]
	return photonGuide{depth: p.Depth, normal: p.Normal, position: p.Position, albedo: p.Albedo}
}

type photonEstimate struct {
	flux     mgl32.Vec3
	variance float32
}

// A step can span up to three projected radii. At longer distances,
// stop sharing light before thin features merge across the receiver.
func photonFootprint(radius, depth float32, step int) float32 {
	distance := float32(step) * depth
	if distance <= 0 || distance > 3*radius {
		return 0
	}
	return min(1, radius/distance)
}

// The paths and the photon map have different spatial correlations. Remove
// the first diffuse gather from the preview before filtering the paths. Always
// keep the raw reference frame intact.
func (p *ReferencePreview) singlePass(f *ReferenceFrame, noise referenceNoise) []mgl32.Vec3 {
	var nearest float32
	for i := range noise.photons {
		q := &noise.photons[i]
		if q.variance <= 0 {
			q.flux = mgl32.Vec3{}
			continue
		}
		// Spectral RGB can leave the gamut. The integrator clamps the
		// aggregate, so keep both parts nonnegative and summing to it.
		light := &p.pixels[i].indirect
		for c := range light {
			q.flux[c] = min(light[c], max(0, q.flux[c]))
			light[c] -= q.flux[c]
		}
		if depth := noise.guide(f.Pixels, i).depth; depth > 0 && (nearest == 0 || depth < nearest) {
			nearest = depth
		}
	}
	out := p.beauty(noise.paths)
	if noise.sparse {
		// Sparse maps have a wider gather footprint already. Limit
		// secondary diffusion to the core of the splat so a noisy
		// highlight does not bleed into the surrounding penumbra.
		noise.radius *= .65
	}
	if photonFootprint(noise.radius, nearest, 1) > 0 {
		next := make([]photonEstimate, len(noise.photons))
		for step := 1; step <= 32 && photonFootprint(noise.radius, nearest, step) > 0; step *= 2 {
			p.filterPhotons(f.Pixels, noise.photons, next, &noise, step)
			noise.photons, next = next, noise.photons
		}
	}
	for i, q := range noise.photons {
		out[i] = out[i].Add(q.flux)
	}
	return out
}

// Use symmetric exchanges with a fixed kernel sum. Even an isolated
// photon at the image edge keeps all its energy. Carry its uncertainty
// along with it, so the next level can fill gaps between sparse hits.
func (p *ReferencePreview) filterPhotons(guides []ReferencePixel, src, dst []photonEstimate, estimates *referenceNoise, step int) {
	radius := estimates.radius
	kernel := [5]float32{1, 4, 6, 4, 1}
	copy(dst, src)
	for i, center := range src {
		x, y := i%p.width, i/p.width
		here := estimates.guide(guides, i)
		if photonFootprint(radius, here.depth, step) == 0 {
			continue
		}
		// Visit each unordered pair once and apply the same signed
		// exchange to both ends. Rejected taps leave the light in place.
		for dy := 2; dy < len(kernel); dy++ {
			qy := y + (dy-2)*step
			if qy >= p.height {
				break
			}
			for dx, wx := range kernel {
				qx := x + (dx-2)*step
				if dy == 2 && dx <= 2 || qx < 0 || qx >= p.width {
					continue
				}
				j := qy*p.width + qx
				other := src[j]
				noise := center.variance + other.variance
				if noise <= 0 || !p.pixels[i].sameSurface(&p.pixels[j]) {
					continue
				}
				there := estimates.guide(guides, j)
				falloff := photonFootprint(radius, max(here.depth, there.depth), step)
				if there.depth <= 0 || falloff == 0 || here.receiver != there.receiver {
					continue
				}
				// The gather includes diffuse reflectance. Do not move
				// reflected light across a painted edge on the same mesh.
				if here.albedo.Sub(there.albedo).LenSqr() > .04*max(here.albedo.LenSqr(), there.albedo.LenSqr()) {
					continue
				}
				// The same mesh may contain disconnected parallel surfaces.
				sep := here.position.Sub(there.position)
				if here.receiver != 0 && (here.normal.Sub(there.normal).LenSqr() > .2 || sep.LenSqr() > 9*estimates.worldRadius*estimates.worldRadius) {
					continue
				}
				away := max(mgl32.Abs(sep.Dot(here.normal)), mgl32.Abs(sep.Dot(there.normal)))
				if away*away > .04*sep.LenSqr() {
					continue
				}
				delta := other.flux.Sub(center.flux)
				// Reject high-confidence differences at a sharp focus.
				// The full 5x5 B-spline kernel sums to 16 squared.
				scale := 2 * noise * falloff * falloff
				diff := delta.LenSqr()
				if diff >= 2*scale {
					continue
				}
				w := wx * kernel[dy] / 256 * min(1, 2-diff/scale)
				// A dense focus already has a reliable mean. Reduce
				// diffusion above a squared signal-to-noise ratio of
				// 32, sooner on steps wider than the gather radius.
				// Both ends must use the same factor to conserve flux.
				if signal := center.flux.LenSqr() + other.flux.LenSqr(); signal > 16*scale {
					w *= 16 * scale / signal
				}
				light := delta.Mul(w)
				change := (other.variance - center.variance) * w
				dst[i].flux = dst[i].flux.Add(light)
				dst[j].flux = dst[j].flux.Sub(light)
				dst[i].variance += change
				dst[j].variance -= change
			}
		}
	}
}
