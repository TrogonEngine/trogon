package film

import (
	"encoding/json/v2"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
)

// Fit the lens to the delivery gate first. A larger sensor with the same
// pixel pitch then supplies real rays beyond every edge of the crop.
func (s Sequence) capturePose(base *gfx.FramePacket, job Job, at float64) (gfx.FramePacket, []Cue, error) {
	p, cues, err := s.Sample(base, at)
	if err == nil && job.Overscan > 0 {
		v := &p.Views[0]
		w, h := v.Width, v.Height
		v.Width += 2 * uint32(job.Overscan)
		v.Height += 2 * uint32(job.Overscan)
		v.Proj[0] *= float32(w) / float32(v.Width)
		v.Proj[5] *= float32(h) / float32(v.Height)
		v.Optics.SensorHeight *= float32(v.Height) / float32(h)
	}
	return p, cues, err
}

type exrField struct {
	name, kind string
	data       []byte
}

type frameHeader struct {
	border int
	fields []exrField
}

func floats(values ...float32) []byte {
	out := make([]byte, 0, len(values)*4)
	for _, v := range values {
		out = le.AppendUint32(out, math.Float32bits(v))
	}
	return out
}

func doubles(values ...float64) []byte {
	out := make([]byte, 0, len(values)*8)
	for _, v := range values {
		out = le.AppendUint64(out, math.Float64bits(v))
	}
	return out
}

func frameRate(fps float64) []byte {
	// Retain exact broadcast rates such as 24000/1001, and use a
	// microsecond-scale denominator for unusual fractional rates.
	for _, d := range []uint32{1, 1001, 1000, 1000000} {
		n := max(1, math.Round(fps*float64(d)))
		if d == 1000000 || math.Abs(fps-n/float64(d)) < 1e-10 {
			return le.AppendUint32(le.AppendUint32(nil, uint32(n)), d)
		}
	}
	return nil
}

// The hero camera represents the response centroid at the middle scanline.
// The projection targets the display window even for an overscanned image.
func (s Sequence) frameHeader(base *gfx.FramePacket, job Job, i int) (frameHeader, error) {
	h := frameHeader{border: job.Overscan}
	add := func(name, kind string, data []byte) { h.fields = append(h.fields, exrField{name, kind, data}) }
	seconds := float64(i) / s.FPS
	duration := min(float64(s.Lens.Shutter), 1/s.FPS)
	delay := .5 * math.Abs(job.Readout)
	open := seconds + job.ShutterPhase*duration
	var moment, weight float64
	for _, sample := range job.shutter(s) {
		moment += sample.weight * s.exposure(i, float64(i)+delay*s.FPS+sample.offset)
		weight += sample.weight
	}
	pose := s.exposure(i, moment/weight)
	p, _, err := s.Sample(base, pose)
	if err != nil {
		return h, err
	}
	v := p.Views[0]
	// mathgl's column-major bytes represent the same mapping with the
	// row-vector convention used by OpenEXR's Imath matrices.
	add("worldToCamera", "m44f", floats(v.View[:]...))
	if job.Panorama {
		add("envmap", "envmap", []byte{0})
		add("trogonCameraModel", "string", []byte("equirectangular"))
	} else {
		add("trogonProjection", "m44f", floats(v.Proj[:]...))
	}
	add("trogonOrigin", "v3d", doubles(v.Lens.Origin[:]...))
	add("framesPerSecond", "rational", frameRate(s.FPS))
	add("trogonFrame", "int", le.AppendUint32(nil, uint32(i)))
	add("trogonFrameTime", "double", doubles(seconds))
	add("trogonCameraTime", "double", doubles(pose/s.FPS))
	add("trogonShutterOpen", "double", doubles(open))
	add("trogonShutterClose", "double", doubles(open+duration))
	add("trogonReadout", "double", doubles(job.Readout))
	add("expTime", "float", floats(s.Lens.Shutter))
	add("isoSpeed", "float", floats(s.Lens.ISO))
	add("aperture", "float", floats(v.Lens.FStop))
	add("focus", "float", floats(v.Lens.FocusDistance))
	add("trogonGain", "float", floats(v.Optics.Gain))
	mm := v.Optics.SensorHeight * 1000
	add("trogonFocalLength", "float", floats(.5*mm*v.Proj[5]))
	add("trogonGate", "v2f", floats(mm*float32(v.Width)/float32(v.Height), mm))
	add("trogonDistortion", "float", floats(v.Optics.Distortion))
	details, err := json.Marshal(struct {
		Iris            gfx.Iris
		ThinLens        bool
		Surfaces        []render.LensSurface
		Diaphragm       float32
		Ghosts          []render.LensGhost
		GhostOnly       bool
		Diffraction     bool
		Polarized       bool
		Polarizer       *float32
		ShutterResponse []float64
		Subframes       int
	}{v.Optics.Iris, job.ThinLens, job.Lens, job.Diaphragm, job.Ghosts, job.GhostOnly, job.Diffraction, job.Polarized, job.Polarizer, job.ShutterResponse, job.Subframes})
	if err != nil {
		return h, err
	}
	add("trogonOptics", "string", details)
	return h, nil
}
