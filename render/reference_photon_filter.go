package render

import "github.com/go-gl/mathgl/mgl32"

type referenceNoise struct {
	confidence       []confidenceMoments
	covariance       []colorCovariance
	area             []mgl32.Vec3
	areaVariance     []float32
	sparse, lowCount bool
	paths            []float32
	aperture         []mgl32.Vec3
	photons          []photonEstimate
	secondary        []photonGuide
	alternate        []int // optional second deposit index by pixel
	owners           []int // pixel of each additional deposit
	worldRadius      float32
	radius           float32 // gather radius in pixels at unit view depth, or at any with parallel rays
	parallel         bool
}

// The first estimate uses the dense image index. Only mixed pixels need
// extra storage. Matching by receiver lets neighbouring pixels encounter
// the same two paths in either order.
func (n *referenceNoise) record(pixel int, q photonEstimate, guide photonGuide, extra bool) {
	if !extra {
		n.photons[pixel], n.secondary[pixel] = q, guide
		return
	}
	if n.alternate == nil {
		n.alternate = make([]int, len(n.photons))
	}
	n.alternate[pixel] = len(n.photons)
	n.owners = append(n.owners, pixel)
	n.photons = append(n.photons, q)
	n.secondary = append(n.secondary, guide)
}

func (n *referenceNoise) pixel(i int) int {
	if n.alternate != nil && i >= len(n.alternate) {
		return n.owners[i-len(n.alternate)]
	}
	return i
}

type photonGuide struct {
	receiver                 uint32
	depth                    float32
	normal, position, albedo mgl32.Vec3
}

func (g photonGuide) direct() bool { return g.receiver == 0 || g.receiver&(1<<31) != 0 }

func photonRGB(word uint32) mgl32.Vec3 {
	return mgl32.Vec3{float32(word & 255), float32(word >> 8 & 255), float32(word >> 16 & 255)}.Mul(1.0 / 255)
}

func (n *referenceNoise) guide(pixels []ReferencePixel, i int) photonGuide {
	g := n.surface(pixels, i)
	if n.parallel && g.depth > 0 {
		g.depth = 1
	}
	return g
}

func (n *referenceNoise) surface(pixels []ReferencePixel, i int) photonGuide {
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
		// Spectral RGB can leave the gamut. Keep both parts between
		// zero and their sum, whichever sign it has.
		light := &p.pixels[noise.pixel(i)].indirect
		for c := range light {
			q.flux[c] = min(max(0, light[c]), max(min(0, light[c]), q.flux[c]))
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
			p.filterPhotons(f.Pixels, noise.photons, next, &noise, step, false)
			noise.photons, next = next, noise.photons
		}
		if noise.sparse && photonFootprint(noise.radius, nearest, 2) > 0 {
			// Coarse, widely spaced taps leave a fine residual between
			// neighbouring pixels. Reconcile it at unit spacing.
			p.filterPhotons(f.Pixels, noise.photons, next, &noise, 1, true)
			noise.photons = next
		}
	}
	for i, q := range noise.photons {
		pixel := noise.pixel(i)
		out[pixel] = out[pixel].Add(q.flux)
	}
	return out
}

// Use symmetric exchanges with a fixed kernel sum. Even an isolated
// photon at the image edge keeps all its energy. Carry its uncertainty
// along with it, so the next level can fill gaps between sparse hits.
func (p *ReferencePreview) filterPhotons(guides []ReferencePixel, src, dst []photonEstimate, estimates *referenceNoise, step int, residual bool) {
	kernel := [5]float32{1, 4, 6, 4, 1}
	copy(dst, src)
	for i, center := range src {
		pixel := estimates.pixel(i)
		x, y := pixel%p.width, pixel/p.width
		here := estimates.guide(guides, i)
		radius := estimates.radius
		// At very low counts the first gather already spreads over
		// several pixels. Trim the direct footprint by one eighth.
		// Secondary paths need the support across a distorted receiver.
		if estimates.lowCount && here.direct() {
			radius *= .875
		}
		if photonFootprint(radius, here.depth, step) == 0 || residual && photonFootprint(radius, here.depth, 2) == 0 {
			continue
		}
		// Visit each unordered pair once and apply the same signed
		// exchange to both ends. Rejected taps leave the light in place.
		start := 2
		if p.panorama {
			start = 0
		}
		for dy := start; dy < len(kernel); dy++ {
			qy := y + (dy-2)*step
			for dx, wx := range kernel {
				qx := x + (dx-2)*step
				j := ReferenceIndex(qx, qy, p.width, p.height, p.panorama)
				if j <= pixel || !p.pixels[pixel].sameSurface(&p.pixels[j]) {
					continue
				}
				if estimates.alternate != nil && estimates.secondary[j].receiver != here.receiver {
					j = estimates.alternate[j]
					if j == 0 {
						continue
					}
				}
				other := src[j]
				noise := center.variance + other.variance
				if noise <= 0 {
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
				if !here.direct() && (here.normal.Sub(there.normal).LenSqr() > .2 || sep.LenSqr() > 9*estimates.worldRadius*estimates.worldRadius) {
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
				if residual && diff > 0 {
					// Estimate how far along this gradient the flux can
					// change by one standard deviation. If this width
					// is less than eight gather radii, limit the final
					// diffusion across the focus. Use the same width
					// at both ends so no light is created or destroyed.
					distance2 := float32((dx-2)*(dx-2) + (dy-2)*(dy-2))
					width2 := noise * distance2 / diff
					span := 8 * radius / max(here.depth, there.depth)
					w *= min(1, width2/(span*span))
				}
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
