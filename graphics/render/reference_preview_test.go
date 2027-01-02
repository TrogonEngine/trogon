package render

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestReferencePreviewFootprint(t *testing.T) {
	for _, tc := range []struct{ depth, weight float32 }{
		{0, 0}, {10, 0}, {4, .5}, {2, 1}, {1, 1},
	} {
		if got := photonFootprint(8, tc.depth, 4); got != tc.weight {
			t.Fatal("wrong projected footprint at depth", tc.depth, got)
		}
	}
}

func TestReferencePreviewPhotonEnergy(t *testing.T) {
	p := ReferencePreview{width: 17, height: 1, pixels: make([]previewPixel, 17)}
	in, out := make([]photonEstimate, 17), make([]photonEstimate, 17)
	in[0] = photonEstimate{mgl32.Vec3{0, 1, 0}, 5}
	guides := make([]ReferencePixel, 17)
	for i := range guides {
		guides[i].Depth = 1
	}
	p.filterPhotons(guides, in, out, &referenceNoise{radius: 8}, 8, false)
	if out[8].flux[1] <= 0 || out[0].flux[1]+out[8].flux[1]+out[16].flux[1] != 1 {
		t.Fatal("coarse filter lost light at image edge", out)
	}
}

// Odd/even residuals survive the wider taps. Exercise a painted edge and
// compare against the same projected radius without the final close taps.
func TestReferencePreviewSparsePhotons(t *testing.T) {
	const w, h = 16, 8
	f := ReferenceFrame{Width: w, Height: h, Pixels: make([]ReferencePixel, w*h)}
	photons := make([]photonEstimate, w*h)
	tint := mgl32.Vec3{1, .5, .25}
	for i := range f.Pixels {
		p := &f.Pixels[i]
		p.Depth, p.Object, p.Normal = 1, 1, mgl32.Vec3{0, 1, 0}
		if i%w < w/2 {
			p.Albedo = tint
			if i%2 == 0 {
				p.Indirect = tint
				photons[i] = photonEstimate{tint, 2}
			}
		}
	}
	check := func(sparse bool, radius float32) float32 {
		var preview ReferencePreview
		if err := preview.Add(&f); err != nil {
			t.Fatal(err)
		}
		out := preview.singlePass(&f, referenceNoise{sparse: sparse, radius: radius, photons: slices.Clone(photons)})
		var total mgl32.Vec3
		var errorSum float32
		for i, pixel := range out {
			if i%w >= w/2 {
				if pixel != (mgl32.Vec3{}) {
					t.Fatal("light crossed a painted edge", i, pixel)
				}
				continue
			}
			total = total.Add(pixel)
			errorSum += pixel.Sub(tint.Mul(.5)).LenSqr()
		}
		if total.Sub(tint.Mul(w*h/4)).Len() > 1e-4 {
			t.Fatal("lost colour or energy", total)
		}
		return errorSum
	}
	before, after := check(false, 4*.65), check(true, 4)
	if !(after < before) {
		t.Fatal("residual did not decrease", before, after)
	}
}

func TestReferencePreviewNarrowFocus(t *testing.T) {
	p := ReferencePreview{width: 2, height: 1, pixels: make([]previewPixel, 2)}
	guides := []ReferencePixel{{Depth: 1}, {Depth: 1}}
	input := []photonEstimate{{flux: mgl32.Vec3{1}, variance: 1}, {variance: 1}}
	check := func(residual bool) float32 {
		out := make([]photonEstimate, 2)
		p.filterPhotons(guides, input, out, &referenceNoise{radius: 2}, 1, residual)
		if mgl32.Abs(out[0].flux[0]+out[1].flux[0]-1) > 1e-6 {
			t.Fatal("lost energy", out)
		}
		return out[1].flux[0]
	}
	if coarse, tail := check(false), check(true); !(tail > 0 && tail < .1*coarse) {
		t.Fatal("narrow focus widened", coarse, tail)
	}
}

func TestReferencePreviewDenseFocus(t *testing.T) {
	p := ReferencePreview{width: 2, height: 1, pixels: make([]previewPixel, 2)}
	guides := []ReferencePixel{{Depth: 1}, {Depth: 1}}
	// Both pairs have the same small gradient. Only the dense pair
	// has a large enough signal to resolve that gradient confidently.
	spread := func(base float32) float32 {
		in := []photonEstimate{{mgl32.Vec3{base + 1}, 1}, {mgl32.Vec3{base}, 1}}
		out := make([]photonEstimate, 2)
		p.filterPhotons(guides, in, out, &referenceNoise{radius: 1}, 1, false)
		if mgl32.Abs(out[0].flux[0]+out[1].flux[0]-(2*base+1)) > .00001 {
			t.Fatal("lost light", out)
		}
		return out[1].flux[0] - base
	}
	if sparse, dense := spread(0), spread(16); !(dense > 0 && dense < sparse/4) {
		t.Fatal("expected less diffusion in a dense focus", sparse, dense)
	}
}

func TestReferencePreviewOutliers(t *testing.T) {
	p := ReferencePreview{width: 3, height: 3, pixels: make([]previewPixel, 9)}
	src, dst := make([]mgl32.Vec3, 9), make([]mgl32.Vec3, 9)
	variance := make([]float32, 9)
	light := mgl32.Vec3{1, .8, .5}
	black := mgl32.Vec3{}
	check := func(label string, want mgl32.Vec3) {
		t.Helper()
		p.filterOutliers(src, dst, variance)
		if dst[4].Sub(want).LenSqr() > 1e-10 || dst[0] != src[0] {
			t.Fatal(label, dst)
		}
	}
	src[4] = light
	variance[4] = 1
	check("isolated noisy highlight", black)
	src[1], src[7] = light, light
	check("thin reflection", light)
	src[1], src[7] = black, black
	variance[4] = .001
	check("reliable pinpoint", light)
	for i := range src {
		src[i] = light
	}
	src[4] = black
	check("isolated dark speck", light)
	// Subtracting shared photon flux from repeated paths through
	// glass can leave roundoff in an otherwise constant signal.
	variance[4] = 2.4e-16
	check("black shadow behind glass", black)
	src[4] = light.Mul(.5)
	variance[4] = 1e-16
	check("resolved shadow behind glass", src[4])
	src[4] = black
	variance[4] = 0
	check("stable black", black)
	variance[4] = 1
	p.pixels[4].layers++
	check("different surface", black)
}

func TestReferencePreviewPhotonBoundaries(t *testing.T) {
	a := ReferencePixel{Object: 1, Depth: 1, Normal: mgl32.Vec3{0, 1, 0}, Albedo: mgl32.Vec3{1, 1, 1}}
	for _, tc := range []string{"paint", "layer", "object", "crease", "parallel", "miss", "sharp focus", "same surface"} {
		b := a
		b.Position[0] = .1
		light := mgl32.Vec3{1, .5, .25}
		variance := float32(5)
		switch tc {
		case "paint":
			b.Albedo = mgl32.Vec3{}
		case "layer":
			b.Layers++
		case "object":
			b.Object++
		case "crease":
			b.Normal = mgl32.Vec3{1, 0, 0}
		case "parallel":
			b.Position[1] = .5
		case "miss":
			b.Depth = 0
		case "sharp focus":
			variance = .0001
		}
		f := ReferenceFrame{Width: 2, Height: 1, Pixels: []ReferencePixel{a, b}}
		// Only the caustic should spread. A second reflection at the
		// same pixel and a visible emitter must retain their light.
		stable := mgl32.Vec3{.25, .5, .75}
		f.Pixels[0].Indirect = light.Add(stable)
		f.Pixels[1].Emission = stable
		before := slices.Clone(f.Pixels)
		var preview ReferencePreview
		if err := preview.Add(&f); err != nil {
			t.Fatal(err)
		}
		noise := referenceNoise{paths: []float32{0, 0}, photons: []photonEstimate{{light, variance}, {}}, radius: 4}
		got := preview.singlePass(&f, noise)
		if !slices.Equal(f.Pixels, before) || got[0].Add(got[1]).Sub(light.Add(stable.Mul(2))).Len() > 1e-6 {
			t.Fatal("changed raw frame or total energy", tc, got)
		}
		if tc == "same surface" {
			if got[1].Sub(stable).Sub(light.Mul(24.0/256)).Len() > 1e-6 {
				t.Fatal("incorrect flux transfer", got)
			}
		} else if got[1] != stable {
			t.Fatal("spread light across", tc, got)
		}
	}
}

func TestReferencePreview(t *testing.T) {
	const w, h = 80, 40
	frame := &ReferenceFrame{Width: w, Height: h, Pixels: make([]ReferencePixel, w*h)}
	var preview ReferencePreview
	if preview.Add(nil) == nil || preview.Add(&ReferenceFrame{Width: 1, Height: 1}) == nil {
		t.Fatal("accepted invalid dimensions")
	}
	rng := rand.New(rand.NewPCG(27, 41))
	want := func(x int) mgl32.Vec3 {
		if x >= w/2 {
			return mgl32.Vec3{.55, .25, .13}
		}
		return mgl32.Vec3{.12, .3, .62}
	}
	for pass := range 8 {
		for i := range frame.Pixels {
			noise := func() float32 { return .14 * (rng.Float32() - .5) }
			q := ReferencePixel{Indirect: want(i % w).Add(mgl32.Vec3{noise(), noise(), noise()})}
			if i%w == 5 {
				q.Direct[1] = 5
			}
			if i%w == w-2 {
				q.Emission[0] = 8
			}
			frame.Pixels[i] = q
		}
		before := slices.Clone(frame.Pixels)
		if err := preview.Add(frame); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(frame.Pixels, before) {
			t.Fatal("modified source")
		}
		if pass == 0 && !slices.Equal(preview.Beauty(false), preview.Beauty(true)) {
			t.Fatal("filter changed a single capture")
		}
	}
	if preview.Add(&ReferenceFrame{Width: h, Height: w, Pixels: frame.Pixels}) == nil {
		t.Fatal("accepted changed size")
	}
	raw, clean := preview.Beauty(false), preview.Beauty(true)
	if !slices.Equal(raw, preview.Beauty(false)) || !slices.Equal(clean, preview.Beauty(true)) {
		t.Fatal("resolve changed accumulated light")
	}
	var a, b float64
	for i, p := range clean {
		q := frame.Pixels[i]
		expected := want(i % w).Add(q.Direct).Add(q.Emission)
		a += float64(raw[i].Sub(expected).LenSqr())
		b += float64(p.Sub(expected).LenSqr())
		if p.Sub(expected).Len() > .055 {
			t.Fatal("lost a highlight or crossed a sharp edge", i, p, expected)
		}
	}
	t.Log("relative RMS error after filtering", math.Sqrt(b/a))
	if !(b < a*.12) {
		t.Fatal("little noise reduction", a, b)
	}
}

func TestReferencePreviewBoundaries(t *testing.T) {
	var preview ReferencePreview
	f := ReferenceFrame{Width: 4, Height: 1, Pixels: make([]ReferencePixel, 4)}
	for pass := range 4 {
		for i := range f.Pixels {
			// Only the guides distinguish these changes in layer count,
			// object ID, then face orientation on the same object.
			f.Pixels[i] = ReferencePixel{Object: uint32(i / 2), Layers: uint32(min(1, i)), Indirect: mgl32.Vec3{float32(pass), float32(i) * .01, 0}}
			f.Pixels[i].Normal[i/3] = 1
		}
		if err := preview.Add(&f); err != nil {
			t.Fatal(err)
		}
	}
	for i, v := range preview.Beauty(true) {
		if v.Sub(mgl32.Vec3{1.5, float32(i) * .01, 0}).Len() > 1e-6 {
			t.Fatal("crossed a boundary", i, v)
		}
	}
}

func TestReferencePreviewStableLight(t *testing.T) {
	f := ReferenceFrame{Width: 2, Height: 1, Pixels: []ReferencePixel{
		{Indirect: mgl32.Vec3{.1, .2, .3}},
		{Indirect: mgl32.Vec3{.1, .2, .4}},
	}}
	var preview ReferencePreview
	for pass := range 4 {
		f.Pixels[1].Indirect[0] = float32(pass)
		if err := preview.Add(&f); err != nil {
			t.Fatal(err)
		}
	}
	if preview.Beauty(true)[0] != f.Pixels[0].Beauty() {
		t.Fatal("a noisy neighbour changed a stable pixel")
	}
}

func TestReferencePreviewMisses(t *testing.T) {
	f := ReferenceFrame{Width: 5, Height: 1, Pixels: make([]ReferencePixel, 5)}
	var preview ReferencePreview
	for pass := range 4 {
		for _, i := range []int{0, 2, 4} {
			f.Pixels[i].Indirect[2] = float32(pass % 2)
		}
		f.Pixels[4].Layers = 1
		if err := preview.Add(&f); err != nil {
			t.Fatal(err)
		}
	}
	out := preview.Beauty(true)
	if out[1][2] <= .1 || out[3][2] != 0 || preview.Beauty(false)[1][2] != 0 {
		t.Fatal("miss estimate crossed a silhouette or changed the raw sample", out)
	}
}

func TestReferenceSinglePassDenoise(t *testing.T) {
	s := referenceCausticStage(t)
	glass := gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1.5, Optics: gfx.MaterialOptics{SolidGlass: true, AbbeNumber: 12}}
	s.put(shapes.SphereMesh(24, 48), glass, mgl32.Vec3{1.4, .95, 0}, mgl32.Vec3{.8, .8, .8})
	for _, spectral := range []bool{false, true} {
		c := ReferenceSettings{Samples: 32, Bounces: 3, Spectral: spectral, Seed: 7, ResetHistory: true,
			Caustics: ReferenceCaustics{Photons: 1 << 14, Radius: .075}}
		raw := captureCaustics(t, s, c)
		c.DenoisePasses = 1
		frame := captureCaustics(t, s, c)
		if len(frame.Denoised) != len(raw.Pixels) {
			t.Fatal("missing denoised frame")
		}
		changed := 0
		for i, p := range raw.Pixels {
			q := frame.Pixels[i]
			if p.Direct != q.Direct || p.Indirect != q.Indirect || p.Emission != q.Emission || p.Object != q.Object || p.Motion != q.Motion {
				t.Fatal("single-pass denoising changed the raw capture", spectral, i)
			}
			if !finite(frame.Denoised[i][:]...) {
				t.Fatal("non-finite filtered light", i)
			}
			if frame.Denoised[i].Sub(p.Beauty()).LenSqr() > 1e-10 {
				changed++
			}
		}
		if changed == 0 {
			t.Fatal("no indirect light filtered", spectral)
		}
		t.Log("spectral", spectral, "changed pixels", changed)
	}

	// Identical centre rays see a fixed flux at the first hit, with no
	// path variance. Only the photon estimate can smooth this light.
	c := ReferenceSettings{Samples: 2, Bounces: 1, Seed: 7, ResetHistory: true,
		Centred: true, DenoisePasses: 1, Caustics: ReferenceCaustics{Photons: 1 << 14, Radius: .075}}
	f := captureCaustics(t, s, c)
	var raw, filtered, change float64
	for i, p := range f.Pixels {
		light := f.Denoised[i].Sub(p.Direct).Sub(p.Emission)
		raw += float64(p.Indirect[1])
		filtered += float64(light[1])
		change += math.Abs(float64(f.Denoised[i][1] - p.Beauty()[1]))
	}
	if !(raw > 0 && change > .005*raw && math.Abs(filtered/raw-1) < .001) {
		t.Fatal("expected photon smoothing with similar total light", raw, filtered, change)
	}
	t.Log("centre rays, raw and filtered photon energy", raw, filtered)
}

func TestReferenceDenoisePasses(t *testing.T) {
	s := referenceCausticStage(t)
	glass := gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1.5, Optics: gfx.MaterialOptics{SolidGlass: true, AbbeNumber: 12}}
	s.put(shapes.SphereMesh(24, 48), glass, mgl32.Vec3{1.4, .95, 0}, mgl32.Vec3{.8, .8, .8})
	c := ReferenceSettings{Samples: 16, Bounces: 3, Spectral: true, Signed: true, Seed: 7, ResetHistory: true,
		Caustics: ReferenceCaustics{Photons: 1 << 14, Radius: .075}}
	for _, n := range []int{-1, 1, 65} {
		c.DenoisePasses = n
		if _, err := s.r.TraceReference(t.Context(), s.p, c); err == nil {
			t.Fatal("accepted pass count", n)
		}
	}
	c.DenoisePasses = 3
	combined := captureCaustics(t, s, c)
	// Replay the same seeds as independent single captures. Both the
	// average and the variance estimate must include every new photon map.
	var manual ReferencePreview
	c.DenoisePasses = 0
	for range 3 {
		f := captureCaustics(t, s, c)
		if f.Denoised != nil {
			t.Fatal("filtered a single capture")
		}
		if err := manual.Add(f); err != nil {
			t.Fatal(err)
		}
		c.Seed += 0x9e3779b9
	}
	raw, clean := manual.Beauty(false), manual.Beauty(true)
	if slices.Equal(raw, clean) || !slices.Equal(combined.Denoised, clean) {
		t.Fatal("filtered output differs from independent captures or has no effect")
	}
	for i, pixel := range combined.Pixels {
		if pixel.Beauty() != raw[i] {
			t.Fatal("raw mean differs at pixel", i)
		}
	}
}

func TestReferencePreviewZeroVariance(t *testing.T) {
	const size = 64
	p := ReferencePreview{}
	f := &ReferenceFrame{Width: size, Height: size, Pixels: make([]ReferencePixel, size*size)}
	for i := range f.Pixels {
		f.Pixels[i].Indirect = mgl32.Vec3{.25, .75, 1}
	}
	for range 2 {
		if err := p.Add(f); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(p.Beauty(true), p.Beauty(false)) {
		t.Fatal("different outputs")
	}
	a := testing.AllocsPerRun(8, func() { p.Beauty(false) })
	b := testing.AllocsPerRun(8, func() { p.Beauty(true) })
	if b > a+1 {
		t.Errorf("identical passes: raw %.0f allocations, denoised %.0f", a, b)
	}
}
