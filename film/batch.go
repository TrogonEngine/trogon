package film

import (
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render"
)

type Job struct {
	Sources render.ReferenceSources
	Lens    []render.LensSurface
	// LightGroups split scene-linear lighting by source. Mattes records
	// ranked object and material coverage in Cryptomatte channels.
	LightGroups []render.ReferenceLightGroup
	Mattes      bool
	// Readout is the signed rolling-shutter duration in seconds.
	// Positive scans down, negative scans up. Zero is global shutter.
	Readout float64
	// BandRows shares a pose across this many rows. Zero uses one row.
	BandRows int
	// CompressEXR writes lossless 16-line ZIP blocks.
	CompressEXR bool
	// TemporalDenoise reprojects the preceding frame's indirect light.
	TemporalDenoise bool
	// Adaptive is the relative RMS target for each shutter sample.
	Adaptive float32
	// DenoisePasses is the number of independent captures per shutter
	// sample, 1–64. Zero keeps a single unfiltered capture.
	DenoisePasses                                    int
	Caustics                                         render.ReferenceCaustics
	Spectral, ThinLens                               bool
	SceneKey                                         string // revision of the scene and all input assets
	First, Last, Warmup, Subframes, Samples, Bounces int
	Seed                                             uint32
}
type receipt struct {
	Job  [32]byte
	Sum  [32]byte
	Cues []Cue
}

// Run renders each frame independently. The receipt records the sound
// offsets and binds the frame to the shot, job and asset revision. Only a
// verified file from this exact job is skipped. Use a dedicated directory.
func (s Sequence) Run(ctx context.Context, r *render.Renderer, base *gfx.FramePacket, dir string, job Job) error {
	if err := s.validate(base); err != nil {
		return err
	}
	if base.Views[0].Width == 0 || base.Views[0].Height == 0 || !(math.Abs(job.Readout)*s.FPS <= 1) || job.BandRows < 0 || job.BandRows > int(base.Views[0].Height) {
		return fmt.Errorf("film: invalid rolling shutter, expected at most one frame of readout and a band within the view")
	}
	if job.Spectral && job.Samples%16 != 0 {
		return fmt.Errorf("film: spectral rendering requires a multiple of 16 samples")
	}
	if !(job.Adaptive >= 0 && job.Adaptive <= 1) {
		return fmt.Errorf("film: adaptive error target must be in [0,1]")
	}
	if job.DenoisePasses < 0 || job.DenoisePasses > 64 {
		return fmt.Errorf("film: denoising needs 1–64 passes per subframe")
	}
	if job.DenoisePasses == 1 && (job.Samples < 2 || job.Spectral && job.Samples < 32) {
		return fmt.Errorf("film: single-pass denoising needs at least 2 RGB or 32 spectral samples")
	}
	if r == nil || job.SceneKey == "" || job.First < 0 || job.Last < job.First || job.Last >= 1<<30 || job.Warmup < 0 || job.Warmup > 4096 || job.Subframes < 1 || job.Subframes > 256 || job.Samples < 1 || job.Samples > 1024 || job.Bounces < 1 || job.Bounces > 12 {
		return fmt.Errorf("film: invalid batch")
	}
	key, err := json.Marshal(struct {
		Sequence      Sequence
		Job           Job
		Width, Height uint32
	}{s, job, base.Views[0].Width, base.Views[0].Height}, json.Deterministic(true))
	if err != nil {
		return err
	}
	signature := sha256.Sum256(key)
	if err = os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	var history *temporalFrame
	for i := job.First; i <= job.Last; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := filepath.Join(dir, fmt.Sprintf("%08d.exr", i))
		ok, err := completed(name, signature)
		if err != nil {
			return err
		}
		if ok {
			history = nil
			continue
		}
		// Only the immediately preceding spatial estimate is used. A
		// resume needs at most one extra capture, independent of shot length.
		if job.TemporalDenoise && history == nil && i > job.First {
			prev, _, err := s.capture(ctx, r, base, job, i-1)
			if err != nil {
				return err
			}
			history = spatialEstimate(prev)
		}
		result, cues, err := s.capture(ctx, r, base, job, i)
		if err != nil {
			return err
		}
		if job.TemporalDenoise {
			history = temporalDenoise(result, history)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := publish(name, result, receipt{Job: signature, Cues: cues}, job.CompressEXR); err != nil {
			return err
		}
	}
	return nil
}

func (s Sequence) capture(ctx context.Context, r *render.Renderer, base *gfx.FramePacket, job Job, i int) (*render.ReferenceFrame, []Cue, error) {
	for j := job.Warmup; j > 0; j-- {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		p, _, err := s.Sample(base, float64(max(0, i-j)))
		if err != nil {
			return nil, nil, err
		}
		p.Views[0].Lens.Cut = p.Views[0].Lens.Cut || j == job.Warmup
		p.Environment.RayTracing = true
		if err = r.PrewarmFrame(&p); err != nil {
			return nil, nil, err
		}
	}
	if job.Readout == 0 {
		return s.captureBand(ctx, r, base, job, i, 0, 0, 0)
	}
	width, height := int(base.Views[0].Width), int(base.Views[0].Height)
	var out *render.ReferenceFrame
	// Audio follows the global frame clock regardless of scan direction.
	_, cues, err := s.Sample(base, float64(i)+.5/float64(job.Subframes)*min(1, float64(s.Lens.Shutter)*s.FPS))
	if err != nil {
		return nil, nil, err
	}
	for y := 0; y < height; {
		n := min(max(1, job.BandRows), height-y)
		delay := job.scanDelay(s.FPS, y, n, height)
		// Include neighbouring surfaces for the multi-scale spatial filter.
		padding := 0
		if job.DenoisePasses > 0 {
			padding = 20
		}
		start, end := max(0, y-padding), min(height, y+n+padding)
		part, _, err := s.captureBand(ctx, r, base, job, i, delay, start, end-start)
		if err != nil {
			return nil, nil, err
		}
		if out == nil {
			out = &render.ReferenceFrame{Width: width, Height: height, Pixels: make([]render.ReferencePixel, width*height)}
			if part.Coverage != nil {
				out.Instances = part.Instances
				out.Coverage = make([][]render.ReferenceCoverage, width*height)
			}
			for _, layer := range part.LightLayers {
				out.LightLayers = append(out.LightLayers, render.ReferenceLightLayer{Name: layer.Name, Pixels: make([]mgl32.Vec3, width*height)})
			}
			if part.Denoised != nil {
				out.Denoised = make([]mgl32.Vec3, width*height)
			}
			if part.SampleCounts != nil {
				out.SampleCounts = make([]uint32, width*height)
			}
		}
		a, b := (y-start)*width, (y+n-start)*width
		copy(out.Pixels[y*width:], part.Pixels[a:b])
		if part.Coverage != nil {
			copy(out.Coverage[y*width:], part.Coverage[a:b])
		}
		for k, layer := range part.LightLayers {
			copy(out.LightLayers[k].Pixels[y*width:], layer.Pixels[a:b])
		}
		if part.Denoised != nil {
			copy(out.Denoised[y*width:], part.Denoised[a:b])
		}
		if part.SampleCounts != nil {
			copy(out.SampleCounts[y*width:], part.SampleCounts[a:b])
		}
		y += n
	}
	return out, cues, nil
}

func (job Job) scanDelay(fps float64, y, rows, height int) float64 {
	phase := (float64(y) + .5*float64(rows)) / float64(height)
	if job.Readout < 0 {
		phase = 1 - phase
	}
	return phase * math.Abs(job.Readout) * fps
}

// exposure is when sample j of the shutter in frame i is taken, for rows that
// are read delay frames late. A scan with a long shutter runs into the next
// frame, but not past a cut: the rest of it shows the last moment of the shot.
func (s Sequence) exposure(job Job, i, j int, delay float64) float64 {
	at := float64(i) + delay + (float64(j)+.5)/float64(job.Subframes)*min(1, float64(s.Lens.Shutter)*s.FPS)
	for _, t := range s.Tracks {
		for _, k := range t.Keys {
			if t.Kind.camera() && k.Cut && k.Frame > i && float64(k.Frame) <= at {
				at = math.Nextafter(float64(k.Frame), 0)
			}
		}
	}
	return at
}

func (s Sequence) captureBand(ctx context.Context, r *render.Renderer, base *gfx.FramePacket, job Job, i int, delay float64, first, rows int) (*render.ReferenceFrame, []Cue, error) {
	var result *render.ReferenceFrame
	var cues []Cue
	for j := 0; j < job.Subframes; j++ {
		at := s.exposure(job, i, j, delay)
		p, sound, err := s.Sample(base, at)
		if err != nil {
			return nil, nil, err
		}
		if j == 0 {
			cues = sound
		}
		prev, _, err := s.Sample(base, max(0, at-1))
		if err != nil {
			return nil, nil, err
		}
		settings := render.ReferenceSettings{
			Sources:     job.Sources,
			Lens:        job.Lens,
			LightGroups: job.LightGroups, Mattes: job.Mattes,
			FirstRow: first, RowCount: rows,
			Adaptive: job.Adaptive,
			Caustics: job.Caustics, Spectral: job.Spectral, ThinLens: job.ThinLens,
			DenoisePasses: job.DenoisePasses, Samples: job.Samples, Bounces: job.Bounces,
			Seed: job.Seed + uint32(i)*12347 + uint32(j)*619, Previous: &prev, Raster: true,
		}
		if i == 0 || p.Views[0].Lens.Cut {
			settings.Previous = nil
		}
		settings.ResetHistory = j == 0 && (job.Warmup == 0 || job.Readout != 0)
		frame, err := r.TraceReference(ctx, &p, settings)
		if err != nil {
			return nil, nil, err
		}
		if j == 0 {
			result = frame
			continue
		}
		// Motion is part of the exposure. Average already filtered
		// subframes so a moving edge never contributes to noise.
		t := 1 / float32(j+1)
		for group, layer := range frame.LightLayers {
			dest := result.LightLayers[group].Pixels
			for k, b := range layer.Pixels {
				dest[k] = dest[k].Add(b.Sub(dest[k]).Mul(t))
			}
		}
		for k, list := range frame.Coverage {
			dest := result.Coverage[k]
			for i := range dest {
				dest[i].Weight *= 1 - t
			}
			for _, hit := range list {
				dest = render.AddCoverage(dest, hit.Object, hit.Weight*t)
			}
			result.Coverage[k] = dest
		}
		for k, count := range frame.SampleCounts {
			result.SampleCounts[k] += count
		}
		for k, b := range frame.Denoised {
			a := result.Denoised[k]
			result.Denoised[k] = a.Add(b.Sub(a).Mul(t))
		}
		for k, b := range frame.Pixels {
			a := &result.Pixels[k]
			a.Direct = a.Direct.Add(b.Direct.Sub(a.Direct).Mul(t))
			a.Indirect = a.Indirect.Add(b.Indirect.Sub(a.Indirect).Mul(t))
			a.Emission = a.Emission.Add(b.Emission.Sub(a.Emission).Mul(t))
			a.Raster = a.Raster.Add(b.Raster.Sub(a.Raster).Mul(t))
			a.Sun += (b.Sun - a.Sun) * t
		}
	}
	return result, cues, nil
}
func completed(name string, job [32]byte) (bool, error) {
	data, err := os.ReadFile(name + ".json")
	if errors.Is(err, os.ErrNotExist) {
		if _, err = os.Lstat(name); errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("film: untracked output %s", name)
	}
	if err != nil {
		return false, err
	}
	var rec receipt
	if json.Unmarshal(data, &rec) != nil || rec.Job != job {
		return false, fmt.Errorf("film: different job at %s", name)
	}
	f, err := os.Open(name)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return false, err
	}
	return [32]byte(h.Sum(nil)) == rec.Sum, nil
}
func publish(name string, f *render.ReferenceFrame, rec receipt, compress bool) error {
	dir := filepath.Dir(name)
	file, err := os.CreateTemp(dir, ".frame-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	h := sha256.New()
	if compress {
		err = EXRZIP(file, f)
		// Hash the final file after the variable offsets have been written.
		if err == nil {
			_, err = file.Seek(0, io.SeekStart)
		}
		if err == nil {
			_, err = io.Copy(h, file)
		}
	} else {
		err = EXR(io.MultiWriter(file, h), f)
	}
	if err = errors.Join(err, file.Sync(), file.Close()); err != nil {
		return err
	}
	rec.Sum = [32]byte(h.Sum(nil))
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	meta, err := os.CreateTemp(dir, ".receipt-*")
	if err != nil {
		return err
	}
	defer os.Remove(meta.Name())
	_, err = meta.Write(b)
	if err = errors.Join(err, meta.Sync(), meta.Close()); err != nil {
		return err
	}
	if err = replaceFile(meta.Name(), name+".json"); err != nil {
		return err
	}
	return replaceFile(file.Name(), name)
}

// replaceFile renames the closed temporary file tmp to dst. os.CreateTemp
// makes files that only their owner can read, so the output takes the mode
// of the file it replaces, or 0644 if it is new.
func replaceFile(tmp, dst string) error {
	perm := os.FileMode(0o644)
	info, err := os.Stat(dst)
	switch {
	case err == nil:
		perm = info.Mode().Perm()
	case !errors.Is(err, os.ErrNotExist):
		return err
	}
	if err := os.Chmod(tmp, perm); err != nil {
		return err
	}
	return os.Rename(tmp, dst)
}
