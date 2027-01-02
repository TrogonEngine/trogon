package film

import (
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
)

func TestSmoothTrack(t *testing.T) {
	s, p := scene()
	dolly := Track{Kind: Camera, Interpolation: Smooth, Keys: []Key{
		{Frame: 0}, {Frame: 4, Value: mgl32.Vec4{1}}, {Frame: 12, Value: mgl32.Vec4{4}}, {Frame: 16, Value: mgl32.Vec4{-2}, Cut: true},
	}}
	focus := Track{Kind: Focus, Interpolation: Smooth, Keys: []Key{{Frame: 0, Value: mgl32.Vec4{2}}, {Frame: 12, Value: mgl32.Vec4{3}}},
		Tangents: []*Tangent{{Out: mgl32.Vec4{20}}, {In: mgl32.Vec4{30}}}}
	aperture := focus
	aperture.Kind = Aperture
	focal := focus
	focal.Kind = Focal
	s.Tracks = []Track{dolly, focus, aperture, focal}
	var last float32
	for i := 0; i <= 160; i++ {
		q, _, err := s.Sample(p, float64(i)*.1)
		if err != nil {
			t.Fatal(err)
		}
		l := q.Views[0].Lens
		x := q.Views[0].View.Inv()[12]
		if l.FocusDistance < 2 || l.FocusDistance > 3 || l.FocusDistance < last || l.FocusDistance != l.FStop || l.Cut != (i == 160) || i >= 120 && i < 160 && x != 4 || i == 160 && x != -2 {
			t.Fatal("overshoot or cut", i, l, x)
		}
		last = l.FocusDistance
	}
	a, _ := dolly.sample(3.999)
	b, _ := dolly.sample(4)
	c, _ := dolly.sample(4.001)
	if math.Abs(float64((c[0]-b[0])-(b[0]-a[0]))/.001) > .002 || b[0] <= a[0] {
		t.Fatal("velocity jump", a, b, c)
	}
	dolly.Interpolation = Ease
	u, _ := dolly.sample(1)
	if u[0] != .15625 {
		t.Fatal("ease", u)
	}
}

func zRotation(degrees float32) mgl32.Vec4 {
	q := mgl32.QuatRotate(degrees*math.Pi/180, mgl32.Vec3{0, 0, 1})
	return q.V.Vec4(q.W)
}

func TestOrientationTrack(t *testing.T) {
	s, p := scene()
	_, j := p.AddPalette(1)
	j[0] = mgl32.Translate3D(2, 3, 4).Mul4(mgl32.Scale3D(2, 3, 4))
	s.Tracks = []Track{
		{Kind: ActorRotation, Keys: []Key{{Frame: 0, Value: zRotation(170)}, {Frame: 4, Value: zRotation(-170)}}},
		{Kind: JointRotation, Keys: []Key{{Frame: 0, Value: zRotation(0)}, {Frame: 4, Value: zRotation(0)}}, Turns: []int{-1}, SpinAxis: mgl32.Vec3{0, 0, 1}},
	}
	a, _, err := s.Sample(p, 2)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := s.Sample(p, 1)
	if err != nil {
		t.Fatal(err)
	}
	c, _, err := s.Sample(p, 2)
	if err != nil || !reflect.DeepEqual(a, c) || mgl32.Abs(a.Instances[0].Transform[0]+1) > 1e-5 || mgl32.Abs(b.Joints[0][1]+2) > 1e-5 || b.Joints[0].Col(3) != j[0].Col(3) || j[0][0] != 2 {
		t.Fatal("wrap, spin, scale or seek", err, a.Instances[0].Transform, b.Joints[0])
	}
}

func TestRetiming(t *testing.T) {
	s, p := scene()
	s.Tracks = append(s.Tracks, Track{Kind: Retime, Interpolation: Smooth, Keys: []Key{
		{Frame: 0}, {Frame: 4, Value: mgl32.Vec4{3}}, {Frame: 7, Value: mgl32.Vec4{3}}, {Frame: 11},
	}})
	frames := make([]gfx.FramePacket, 45)
	for i := range frames {
		f, _, err := s.Sample(p, float64(i)*.25)
		if err != nil {
			t.Fatal(err)
		}
		frames[i] = f
		if i >= 16 && i <= 28 && (f.Tick != 7 || f.Alpha != .5) {
			t.Fatal("drifting hold", i, f.Tick, f.Alpha)
		}
	}
	for i := 44; i >= 0; i-- {
		f, _, err := s.Sample(p, float64(i)*.25)
		if err != nil || !reflect.DeepEqual(f, frames[i]) || mgl32.Abs(f.Instances[0].Transform[12]-frames[44-i].Instances[0].Transform[12]) > 1e-6 {
			t.Fatal("retimed seek", i, err)
		}
	}
	if !frames[12].Views[0].Lens.Cut || !frames[36].Views[0].Lens.Cut || frames[24].Views[0].Lens.Cut {
		t.Fatal("cut crossing during speed ramp")
	}
}

func TestShutterResponse(t *testing.T) {
	s, _ := scene()
	s.Lens.Shutter = 1
	for _, n := range []int{1, 3, 4, 16, 255} {
		job := Job{Subframes: n, ShutterResponse: []float64{0, 2}, ShutterPhase: -.5}
		var mass, first float64
		for _, x := range job.shutter(s) {
			mass += x.weight
			first += x.weight * x.offset
		}
		if math.Abs(first/mass-1./6) > 1e-10 || math.Abs(mass-.5) > 1e-10 {
			t.Fatal("ramp exposure", n, mass, first)
		}
	}
	for _, j := range []Job{{ShutterResponse: []float64{0, 0}}, {ShutterResponse: []float64{1, -1}}, {ShutterResponse: []float64{1, math.NaN()}}, {ShutterPhase: math.Inf(1)}} {
		if j.validateShutter() == nil {
			t.Fatal("accepted invalid shutter", j)
		}
	}
}

func checkFilmCurves(t *testing.T, s Sequence, r *render.Renderer, base *gfx.FramePacket) {
	t.Helper()
	p := *base
	p.Instances = slices.Clone(base.Instances[:1])
	p.Instances[0].Transform = mgl32.Scale3D(.14, .3, .1)
	p.Instances[0].Color = mgl32.Vec4{1, 1, 1, 1}
	id, err := r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Emissive: mgl32.Vec3{4, 0, 0}}})
	if err != nil {
		t.Fatal(err)
	}
	p.Instances[0].Material = id
	s.Lens.Shutter = 1 / float32(s.FPS)
	s.Tracks = []Track{{Kind: Actor, Keys: []Key{{Frame: 0, Value: mgl32.Vec4{-.75, 0, -4}}, {Frame: 1, Value: mgl32.Vec4{.75, 0, -4}}}}}
	job := Job{Samples: 1, Bounces: 1, Subframes: 8}
	read := func(frame int) (float64, float64, float64) {
		img, _, err := s.capture(t.Context(), r, &p, job, frame, nil)
		if err != nil {
			t.Fatal(err)
		}
		var x, energy, motion float64
		for i, c := range img.Pixels {
			e := float64(c.Emission[0])
			x += float64(i%img.Width) * e
			energy += e
			motion += float64(c.Motion.Len())
		}
		return x / energy, energy, motion
	}
	uniform, e, _ := read(0)
	job.ShutterResponse = []float64{0, 1}
	ramp, re, _ := read(0)
	s.Tracks = append(s.Tracks, Track{Kind: Retime, Keys: []Key{{Frame: 0}, {Frame: 1, Value: mgl32.Vec4{1}}, {Frame: 2, Value: mgl32.Vec4{1}}, {Frame: 3}}})
	reverse, be, _ := read(2)
	t.Logf("moving light centroid uniform %.3f ramp %.3f reverse %.3f, energy %.2f/%.2f/%.2f", uniform, ramp, reverse, e, re, be)
	if !(ramp > uniform+2 && reverse < uniform-2 && math.Abs(reverse+ramp-2*uniform) < 1 && math.Abs(e/re-1) < .06 && math.Abs(e/be-1) < .06) {
		t.Fatal("shutter weights or reverse blur")
	}
	job = Job{Samples: 1, Subframes: 1, Bounces: 1, ShutterPhase: -.5}
	s.Tracks = []Track{{Kind: Actor, Keys: []Key{{Frame: 0, Value: mgl32.Vec4{0, 0, -4}}}},
		{Kind: ActorRotation, Keys: []Key{{Frame: 0, Value: zRotation(0)}, {Frame: 1, Value: zRotation(90)}}}}
	_, _, turn := read(1)
	_, _, still := read(2)
	if !(turn > 5 && still < .01) {
		t.Fatal("rotation motion vectors", turn, still)
	}
	// A rigid fan blade crossing the middle rows rotates by a quarter
	// turn during readout. Empty sky above and below can share a pose.
	p.GPUEmitters = nil
	p.Instances[0].Transform = mgl32.Scale3D(.72, .065, .08)
	job.Readout = 1 / s.FPS
	timed := func() (*render.ReferenceFrame, time.Duration) {
		start := time.Now()
		f, _, err := s.capture(t.Context(), r, &p, job, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		return f, time.Since(start)
	}
	ref, slow := timed()
	job.BandPixels, job.BandRows = .05, 12
	grouped, fast := timed()
	var bands, changed, lit int
	for y := 0; y < ref.Height; {
		n, err := s.bandHeight(r, &p, job, 0, y, ref.Height)
		if err != nil {
			t.Fatal(err)
		}
		bands++
		y += n
	}
	for i, a := range ref.Pixels {
		if a.Object != 0 {
			lit++
		}
		if a.Object != grouped.Pixels[i].Object {
			changed++
		}
	}
	t.Logf("fan blade %d/%d silhouette changes, %d to %d poses, %v to %v", changed, lit, ref.Height, bands, slow, fast)
	if bands >= ref.Height || bands <= 4 || changed > 1 || lit == 0 {
		t.Fatal("adaptive scan failed")
	}
}
