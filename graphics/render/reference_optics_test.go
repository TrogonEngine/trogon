package render

import (
	"math"
	"math/cmplx"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestLensControls(t *testing.T) {
	v := gfx.View{Lens: gfx.Lens{FStop: 2, FocusDistance: 3}}
	for _, c := range []ReferenceSettings{
		{Diaphragm: 10}, {SamplePupil: true}, {Lens: Doublet(), Diaphragm: 6}, {Lens: Doublet(), Diaphragm: 12},
		{Lens: Doublet(), Diaphragm: 13}, {Lens: Doublet(), Diaphragm: 30},
		{Lens: Doublet(), Ghosts: []LensGhost{{0, 1}}}, {Lens: Doublet(), GhostOnly: true},
		{Lens: Doublet(), Ghosts: []LensGhost{{3, 1}, {3, 1}}},
		{Lens: Doublet(), Ghosts: []LensGhost{{4, 1}}},
	} {
		if _, err := c.lensTable(v); err == nil {
			t.Fatal(c)
		}
	}
	c := ReferenceSettings{Lens: Doublet()}
	c.Lens[0].Coating = LensCoating{Index: 1.4, ThicknessNM: -2}
	if _, err := c.lensTable(v); err == nil {
		t.Fatal("negative coating thickness")
	}
}

// A sensor ray in mm, through an explicit ordered list of surfaces.
// Supplied marks indicate reflections. Projection is onto the test card.
func cardRay(lens []LensSurface, order []int, film, entrance mgl64.Vec2, gap float64, stop lensStop) (x, y, energy float64) {
	var vertices [24]float64
	z := 0.
	for j, s := range lens {
		z += float64(s.Distance)
		vertices[j] = z
	}
	p := mgl64.Vec3{entrance[0], entrance[1], 0}
	d := p.Sub(mgl64.Vec3{film[0], film[1], -gap}).Normalize()
	g := math.Pow(d[2], 4)
	index := 1.
	for _, at := range order {
		mirror := at < 0
		if mirror {
			at = -at
		}
		i := at - 1
		hit, n, ok := lens[i].intersect(vertices[i], p, d)
		if !ok {
			return
		}
		if stop.z > 0 && (hit[2]-stop.z)*(p[2]-stop.z) < 0 && !stop.admits(p, d) {
			return
		}
		p = hit
		next := float64(lens[i].Index)
		if d[2] < 0 {
			n = n.Mul(-1)
			next = 1
			if i > 0 {
				next = float64(lens[i-1].Index)
			}
		}
		ci := -d.Dot(n)
		tangent := d.Add(n.Mul(ci)).Mul(index / next)
		if tangent.Len() >= 1 {
			return
		}
		ct := math.Sqrt(1 - tangent.Dot(tangent))
		rs := (index*ci - next*ct) / (index*ci + next*ct)
		rp := (next*ci - index*ct) / (next*ci + index*ct)
		power := (rs*rs + rp*rp) / 2
		if mirror {
			g *= power
			d = d.Add(n.Mul(2 * ci))
		} else {
			g *= 1 - power
			d = tangent.Sub(n.Mul(ct))
			index = next
		}
	}
	p = p.Add(d.Mul((z + 700 - p[2]) / d[2]))
	return p[0], p[1], g
}

func TestLensStopAndGhost(t *testing.T) {
	const w, h = 52, 32
	s := lensStage(t, w, h)
	white := mgl32.Vec4{1, 1, 1, 1}
	s.p.Instances[0].Material = s.surface(gfx.MaterialParams{BaseColor: white, Emissive: mgl32.Vec3{1, .5, .25}})
	camera := StandardCamera()
	camera.Focus = .24
	camera.Aperture = 2
	camera.Iris = gfx.Iris{Blades: 5, Rotation: .25, Squeeze: 1.05}
	v := &s.p.Views[0]
	if err := camera.Apply(v, 24, nil); err != nil {
		t.Fatal(err)
	}
	measure := func(pos float64, z float32, ghost, asphere bool) float64 {
		t.Helper()
		c := ReferenceSettings{Samples: 512, Sobol: true, Bounces: 1, Seed: 119, Lens: Doublet(), Centred: true, Diaphragm: z, SamplePupil: z > 0}
		order := []int{1, 2, 3, 4}
		if ghost {
			c.Samples = 1024
			c.Ghosts = []LensGhost{{2, 1}}
			c.GhostOnly = true
			order = []int{1, 2, -3, -2, 3, 4}
		}
		if asphere {
			c.Lens[1].Conic = -1.3
			c.Lens[1].Aspheric = [3]float32{1.6e-5, -1e-8, 2e-12}
		}
		s.p.Instances[0].Transform = mgl32.Translate3D(float32(pos*.001), 0, -.70001).Mul4(mgl32.Scale3D(.025, .025, .00001))
		f, err := s.r.TraceReference(t.Context(), s.p, c)
		if err != nil {
			t.Fatal(err)
		}
		// A wide-open ghost covers far more sensor pixels. Average four
		// independent scrambles to resolve the low-energy tails.
		if ghost && camera.Aperture < 4 {
			for j := 1; j < 4; j++ {
				c.Seed += 7927
				other, err := s.r.TraceReference(t.Context(), s.p, c)
				if err != nil {
					t.Fatal(err)
				}
				for i, p := range other.Pixels {
					x := &f.Pixels[i].Emission
					*x = x.Add(p.Emission.Sub(*x).Mul(1 / float32(j+1)))
				}
			}
		}
		b, err := c.lensTable(*v)
		if err != nil {
			t.Fatal(err)
		}
		gap, gate, radius := pupilNumber(b, 1), pupilNumber(b, 2), pupilNumber(b, 3)
		var ref, actual, rx, ax, l1 float64
		for i, p := range f.Pixels {
			x, y := float64(i%w)+.5, float64(i/w)+.5
			field := mgl64.Vec2{x*2/w - 1, y*2/h - 1}
			film := mgl64.Vec2{field[0] / float64(v.Proj[0]), -field[1] / float64(v.Proj[5])}.Mul(gate)
			r, iris := radius, camera.Iris
			if z > 0 {
				iris = gfx.Iris{}
				r = max(film.Len(), float64(c.Lens[0].ClearRadius))
			}
			stop := lensStop{camera.Iris, field, float64(z), pupilNumber(b, 7)}
			expected := 0.
			samples := 512
			if ghost && z == 0 && camera.Aperture < 4 {
				samples = 4096
			}
			for j := range samples {
				start := pupilPoint(iris, field, float64(j)*.618033988749895, (float64(j)+.5)/float64(samples), r)
				qx, qy, g := cardRay(c.Lens, order, film, start, gap, stop)
				if math.Abs(qx-pos) <= 25 && math.Abs(qy) <= 25 {
					expected += g * r * r / (radius * radius * float64(samples))
				}
			}
			got := float64(p.Emission[0])
			ref += expected
			actual += got
			rx += x * expected
			ax += x * got
			l1 += math.Abs(got - expected)
			if math.Abs(float64(p.Emission[1])-.5*got) > 1e-5 || math.Abs(float64(p.Emission[2])-.25*got) > 1e-5 {
				t.Fatal("changed colour")
			}
		}
		t.Logf("stop %.1f ghost %t asphere %t lamp %.0f mm centroid %.3f vs %.3f flux %.6f vs %.6f L1 %.4f", z, ghost, asphere, pos, ax/actual, rx/ref, actual, ref, l1/ref)
		if !(ref > 0 && math.Abs(ax/actual-rx/ref) < .2 && math.Abs(actual/ref-1) < .055 && l1/ref < .13) {
			t.Fatal("ray projection")
		}
		return ax / actual
	}
	near := measure(143, 9.15, false, false)
	far := measure(143, 11.85, false, false)
	if math.Abs(near-far) < .015 {
		t.Fatal("stationary stop")
	}
	measure(143, 10, false, true)
	measure(-112, 0, true, false)
	camera.Aperture = 8
	if err := camera.Apply(v, 24, nil); err != nil {
		t.Fatal(err)
	}
	for _, pos := range []float64{-112, 0, 112} {
		measure(pos, 0, true, false)
	}
}

// Use complex amplitude ratios, independent of the shader's power formula.
func filmPower(n1, n2, layer, thickness, nm, ci float64) float64 {
	si := n1 * math.Sqrt(1-ci*ci)
	ct := math.Sqrt(1 - si*si/(n2*n2))
	cf := math.Sqrt(1 - si*si/(layer*layer))
	phase := cmplx.Rect(1, 4*math.Pi*layer*cf*thickness/nm)
	r := 0.
	for _, p := range []bool{false, true} {
		adm := func(n, c float64) float64 {
			if p {
				return n / c
			}
			return n * c
		}
		a, b, c := adm(n1, ci), adm(layer, cf), adm(n2, ct)
		x, y := complex((a-b)/(a+b), 0), complex((b-c)/(b+c), 0)
		r += .5 * math.Pow(cmplx.Abs((x+y*phase)/(1+x*y*phase)), 2)
	}
	return r
}

func TestLensCoating(t *testing.T) {
	s := lensStage(t, 17, 17)
	cam := StandardCamera()
	cam.Aperture = 64
	if err := cam.Apply(&s.p.Views[0], 24, nil); err != nil {
		t.Fatal(err)
	}
	c := ReferenceSettings{Lens: Doublet(), Centred: true, Spectral: true, Samples: 512, Seed: 13, Bounces: 1}
	for i := range c.Lens {
		c.Lens[i].Abbe = 0
	}
	pair := []LensGhost{{1, 0}}
	for _, band := range []int{3, 7, 11} {
		var spectrum gfx.Spectrum
		spectrum[band] = 1
		white := mgl32.Vec4{1, 1, 1, 1}
		s.p.Instances[0].Material = s.surface(gfx.MaterialParams{BaseColor: white, Emissive: white.Vec3(), Optics: gfx.MaterialOptics{EmissionSpectrum: &spectrum}})
		trace := func(coat LensCoating, ghost bool) float64 {
			c.Lens[1].Coating = coat
			c.GhostOnly = ghost
			c.Ghosts = nil
			if ghost {
				c.Ghosts = pair
			}
			f, err := s.r.TraceReference(t.Context(), s.p, c)
			if err != nil {
				t.Fatal(err)
			}
			return float64(f.Pixels[144].Emission.Len())
		}
		bare := LensCoating{}
		coat := LensCoating{1.36, 101}
		trans := trace(coat, false) / trace(bare, false)
		refl := trace(coat, true) / trace(bare, true)
		n := float64(c.Lens[0].Index)
		r0 := math.Pow((n-1)/(n+1), 2)
		r := 0.
		for i := range 200 {
			r += filmPower(n, 1, float64(coat.Index), 101, 390+20*float64(band)+.1*(float64(i)+.5), 1) / 200
		}
		// A first-element ghost also transmits the coated face once.
		measuredR := refl * r0 / trans
		measuredT := trans * (1 - r0)
		t.Logf("%d nm T %.6f R %.6f analytic R %.6f", 400+20*band, measuredT, measuredR, r)
		if !(math.Abs(measuredR-r) < .001 && math.Abs(measuredT+measuredR-1) < .001) {
			t.Fatal("coating energy")
		}
	}
}
