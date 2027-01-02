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
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
)

type Job struct {
	Sources render.ReferenceSources
	// Bidirectional connects diffuse camera and lamp paths in surface scenes.
	Bidirectional bool
	// RandomWalk traces subsurface scattering through closed meshes.
	RandomWalk  bool
	Lens        []render.LensSurface
	SamplePupil bool
	Diffraction bool
	Diaphragm   float32
	Ghosts      []render.LensGhost
	GhostOnly   bool
	// LightGroups split scene-linear lighting by source. Mattes records
	// ranked object and material coverage in Cryptomatte channels.
	LightGroups    []render.ReferenceLightGroup
	DeepSamples    int  // write a deep scanline EXR, with this many records per pixel per subframe
	SeparatePasses bool // split raw scene-linear EXR light into seven additive layers
	Mattes         bool
	// Readout is the signed rolling-shutter duration in seconds.
	// Positive scans down, negative scans up. Zero is global shutter.
	Readout float64
	// BandRows shares a pose across this many rows. Zero uses one row.
	BandRows int
	// BandPixels enables adaptive rolling bands. It limits projected
	// corner displacement from the shared pose, in image pixels.
	// BandRows caps their height, with zero selecting up to 32 rows.
	BandPixels float32
	// ShutterResponse gives evenly spaced nonnegative sensitivity values
	// from opening to closing. Empty selects a uniform exposure.
	ShutterResponse []float64
	// ShutterPhase shifts the opening by a fraction of the exposure.
	// Zero opens at the frame time, -.5 centres the exposure there.
	ShutterPhase float64
	// Overscan adds this many pixels on all four sides of the delivery
	// window while preserving the original pixel pitch and focal length.
	Overscan int
	// Panorama produces a 2:1 latitude-longitude frame around the
	// tracked camera. It has no planar lens or raster comparison.
	Panorama bool
	// CheckpointRows saves completed GPU strips during a frame. Zero
	// writes only the final image and receipt. The renderer may use
	// smaller strips to respect device limits.
	CheckpointRows int
	parts          *frameStrips
	// CompressEXR writes lossless 16-line ZIP blocks.
	CompressEXR bool
	// TemporalDenoise reprojects the preceding frame's indirect light.
	TemporalDenoise bool
	FutureDenoise   bool // use both neighbours and publish with one frame of latency
	// Adaptive is the relative RMS target for each shutter sample.
	Adaptive float32
	// PathBudget divides a fixed camera path budget across the frame,
	// including probes, active shutter samples, filter padding and passes.
	PathBudget      uint64
	DenoiseSpectral bool // preserve narrow bands with RGB covariance
	Confidence      bool // export sampling uncertainty on the raw image
	DenoiseDirect   bool // independently filter stochastic direct lighting
	ApertureGuides  bool // retain depth coverage across defocused edges
	// Sobol selects scrambled low-discrepancy samples at each shutter time.
	Sobol bool
	// VolumePaths samples scattering events along offline camera paths.
	VolumePaths bool
	// DenoisePasses is the number of independent captures per shutter
	// sample, 1–64. Zero keeps a single unfiltered capture.
	DenoisePasses                                    int
	Caustics                                         render.ReferenceCaustics
	Polarized                                        bool
	Polarizer                                        *float32
	AdaptiveWavelengths                              bool
	Spectral, ThinLens                               bool
	SceneKey                                         string // revision of the scene and all input assets
	First, Last, Warmup, Subframes, Samples, Bounces int
	Seed                                             uint32
}

// signature names a shot, job and image size in receipts and strips.
func (s Sequence) signature(base *gfx.FramePacket, job Job) ([32]byte, error) {
	key, err := json.Marshal(struct {
		Sequence      Sequence
		Job           Job
		Width, Height uint32
	}{s, job, base.Views[0].Width, base.Views[0].Height}, json.Deterministic(true))
	return sha256.Sum256(key), err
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
	if job.FutureDenoise {
		job.TemporalDenoise = true
	}
	if err := job.validateShutter(); err != nil {
		return err
	}
	if job.PathBudget != 0 && (job.Adaptive != 0 || job.DeepSamples != 0 || job.Spectral && job.PathBudget%16 != 0) {
		return fmt.Errorf("film: path budget requires whole spectra and excludes adaptive stopping and deep capture")
	}
	if job.DeepSamples != 0 && (job.DeepSamples < job.Samples || job.DeepSamples > 65535 || job.CompressEXR || job.Mattes || len(job.LightGroups) > 0 || job.SeparatePasses || job.TemporalDenoise || job.DenoisePasses != 0) {
		return fmt.Errorf("film: deep output needs Samples to 65535 records and excludes flat layers, filters and ZIP")
	}
	if job.CheckpointRows < 0 {
		return fmt.Errorf("film: negative checkpoint row count")
	}
	if job.Panorama && (uint64(base.Views[0].Width) != 2*uint64(base.Views[0].Height) || job.Readout != 0 || job.Overscan != 0 || job.ThinLens || len(job.Lens) > 0) {
		return fmt.Errorf("film: panorama requires a 2:1 gate, global shutter, no overscan and no planar lens")
	}
	if job.Overscan < 0 || job.Overscan > 1<<20 || (uint64(base.Views[0].Width)+2*uint64(job.Overscan))*(uint64(base.Views[0].Height)+2*uint64(job.Overscan)) > 1<<26 {
		return fmt.Errorf("film: invalid overscan dimensions")
	}
	if base.Views[0].Width == 0 || base.Views[0].Height == 0 || uint64(base.Views[0].Width)*uint64(base.Views[0].Height) > 1<<26 || !(math.Abs(job.Readout)*s.FPS <= 1) || job.BandRows < 0 || job.BandRows > int(base.Views[0].Height) || !(job.BandPixels >= 0 && job.BandPixels <= float32(max(base.Views[0].Width, base.Views[0].Height))) {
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
	signature, err := s.signature(base, job)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	var history *exposureHistory
	var pending *pendingExposure
	for i := job.First; i <= job.Last; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := filepath.Join(dir, fmt.Sprintf("%08d.exr", i))
		ok, err := completed(name, signature)
		if err != nil {
			return err
		}
		if ok && job.CheckpointRows > 0 {
			// The program may have been killed after it published the frame.
			if err := os.RemoveAll(stripDir(name, signature)); err != nil {
				return err
			}
		}
		if ok && pending == nil {
			history = nil
			continue
		}
		// Restore only the immediate prior guide on a gap. A completed
		// successor may also be needed for backward filtering.
		if job.TemporalDenoise && history == nil {
			history = &exposureHistory{backward: job.FutureDenoise}
			if i > job.First {
				if _, _, err := s.capture(ctx, r, base, job, i-1, history); err != nil {
					return err
				}
			}
		}
		if job.CheckpointRows > 0 && !ok {
			job.parts, err = newFrameStrips(name, signature)
			if err != nil {
				return err
			}
		}
		result, cues, err := s.capture(ctx, r, base, job, i, history)
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if pending != nil {
			history.refine(pending.frame)
			if err := pending.finish(); err != nil {
				return err
			}
			pending = nil
		}
		if ok {
			continue
		}
		header, err := s.frameHeader(base, job, i)
		if err != nil {
			return err
		}
		ready := &pendingExposure{path: name, frame: result, receipt: receipt{Job: signature, Cues: cues}, compress: job.CompressEXR, header: header, parts: job.parts}
		job.parts = nil
		if job.FutureDenoise && i < job.Last {
			pending = ready
		} else if err := ready.finish(); err != nil {
			return err
		}
	}
	return nil
}

func (s Sequence) capture(ctx context.Context, r *render.Renderer, base *gfx.FramePacket, job Job, i int, history *exposureHistory) (*render.ReferenceFrame, []Cue, error) {
	for j := job.Warmup; j > 0; j-- {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		p, _, err := s.capturePose(base, job, float64(max(0, i-j)))
		if err != nil {
			return nil, nil, err
		}
		p.Views[0].Lens.Cut = p.Views[0].Lens.Cut || j == job.Warmup
		p.Environment.RayTracing = true
		if err = r.PrewarmFrame(&p); err != nil {
			return nil, nil, err
		}
	}
	width, height := int(base.Views[0].Width)+2*job.Overscan, int(base.Views[0].Height)+2*job.Overscan
	if history != nil {
		history.begin(width, height)
	}
	if job.Readout == 0 {
		return s.captureBand(ctx, r, base, job, i, 0, scanBand{rows: height}, history)
	}
	var out *render.ReferenceFrame
	// Audio follows the global frame clock regardless of scan direction.
	_, cues, err := s.Sample(base, s.exposure(i, float64(i)+job.shutter(s)[0].offset))
	if err != nil {
		return nil, nil, err
	}
	var bands []scanBand
	totalRows := 0
	for y := 0; y < height; {
		n, err := s.bandHeight(r, base, job, i, y, height)
		if err != nil {
			return nil, nil, err
		}
		// Include neighbouring surfaces for the multi-scale spatial filter.
		padding := 0
		if history != nil {
			padding = 1
		}
		if job.DenoisePasses > 0 {
			padding = 20
		}
		start, end := max(0, y-padding), min(height, y+n+padding)
		bands = append(bands, scanBand{first: start, rows: end - start, top: y - start, bottom: end - y - n})
		totalRows += end - start
		y += n
	}
	before := 0
	for _, band := range bands {
		start, y, n := band.first, band.first+band.top, band.rows-band.top-band.bottom
		delay := job.scanDelay(s.FPS, y, n, height)
		section := job
		section.PathBudget = job.budgetShare(before, band.rows, totalRows)
		if job.PathBudget != 0 && section.PathBudget == 0 {
			return nil, nil, fmt.Errorf("film: path budget too small for rolling bands")
		}
		before += band.rows
		part, _, err := s.captureBand(ctx, r, base, section, i, delay, band, history)
		if err != nil {
			return nil, nil, err
		}
		if out == nil {
			out = &render.ReferenceFrame{Width: width, Height: height, Pixels: make([]render.ReferencePixel, width*height)}
			if part.Coverage != nil {
				out.Instances = part.Instances
				out.Materials = part.Materials
				out.Coverage = make([][]render.ReferenceCoverage, width*height)
			}
			if part.Confidence != nil {
				out.Confidence = make([]render.ReferenceConfidence, width*height)
			}
			if part.Deep != nil {
				out.Deep = make([][]render.DeepSample, width*height)
			}
			if part.Passes != nil {
				out.Passes = make([]render.ReferencePasses, width*height)
			}
			for _, layer := range part.LightLayers {
				out.LightLayers = append(out.LightLayers, render.ReferenceLightLayer{Name: layer.Name, Pixels: make([]mgl32.Vec3, width*height)})
			}
			if part.DirectCorrection != nil {
				out.DirectCorrection = make([]mgl32.Vec3, width*height)
			}
			if part.Denoised != nil {
				out.Denoised = make([]mgl32.Vec3, width*height)
			}
			if part.SampleCounts != nil {
				out.SampleCounts = make([]uint32, width*height)
			}
		}
		if part.Glass != nil && out.Glass == nil {
			out.Glass = make([]render.ReferenceGlass, width*height)
		}
		a, b := (y-start)*width, (y+n-start)*width
		copy(out.Pixels[y*width:], part.Pixels[a:b])
		if part.Confidence != nil {
			copy(out.Confidence[y*width:], part.Confidence[a:b])
		}
		if part.Deep != nil {
			copy(out.Deep[y*width:], part.Deep[a:b])
		}
		if part.Coverage != nil {
			copy(out.Coverage[y*width:], part.Coverage[a:b])
		}
		if part.Glass != nil {
			copy(out.Glass[y*width:], part.Glass[a:b])
		}
		if part.Passes != nil {
			copy(out.Passes[y*width:], part.Passes[a:b])
		}
		for k, layer := range part.LightLayers {
			copy(out.LightLayers[k].Pixels[y*width:], layer.Pixels[a:b])
		}
		if part.Denoised != nil {
			copy(out.Denoised[y*width:], part.Denoised[a:b])
			if part.DirectCorrection != nil {
				copy(out.DirectCorrection[y*width:], part.DirectCorrection[a:b])
			}
		}
		if part.SampleCounts != nil {
			copy(out.SampleCounts[y*width:], part.SampleCounts[a:b])
		}
	}
	return out, cues, nil
}

// Apportion complete wavelength cycles by interval. Distribute the
// remainder without multiplying a potentially large total path count.
func (job Job) budgetShare(start, count, total int) uint64 {
	stride := uint64(1)
	if job.Spectral {
		stride = 16
	}
	cycles := job.PathBudget / stride
	q, extra := cycles/uint64(total), cycles%uint64(total)
	return stride * (q*uint64(count) + min(extra, uint64(start+count)) - min(extra, uint64(start)))
}

func (job Job) scanDelay(fps float64, y, rows, height int) float64 {
	phase := (float64(y-job.Overscan) + .5*float64(rows)) / float64(height-2*job.Overscan)
	if job.Readout < 0 {
		phase = 1 - phase
	}
	return phase * math.Abs(job.Readout) * fps
}

// A scan band includes filter padding. Only its interior contributes to
// the exposure and to the next frame's surface history.
type scanBand struct{ first, rows, top, bottom int }

func (s Sequence) captureBand(ctx context.Context, r *render.Renderer, base *gfx.FramePacket, job Job, i int, delay float64, band scanBand, history *exposureHistory) (*render.ReferenceFrame, []Cue, error) {
	var result *render.ReferenceFrame
	var cues []Cue
	var exposure float64
	samples := job.shutter(s)
	var total float64
	for _, sample := range samples {
		total += sample.weight
	}
	for j, sample := range samples {
		at := s.exposure(i, float64(i)+delay+sample.offset)
		exposure += sample.weight
		p, sound, err := s.capturePose(base, job, at)
		if err != nil {
			return nil, nil, err
		}
		if j == 0 {
			cues = sound
		}
		prev, _, err := s.capturePose(base, job, max(0, at-1))
		if err != nil {
			return nil, nil, err
		}
		settings := render.ReferenceSettings{
			Sources:       job.Sources,
			Bidirectional: job.Bidirectional,
			RandomWalk:    job.RandomWalk,
			Lens:          job.Lens, SamplePupil: job.SamplePupil, Diffraction: job.Diffraction,
			Diaphragm: job.Diaphragm, Ghosts: job.Ghosts, GhostOnly: job.GhostOnly,
			LightGroups: job.LightGroups, Mattes: job.Mattes, SeparatePasses: job.SeparatePasses, DeepSamples: job.DeepSamples,
			FirstRow: band.first, RowCount: band.rows,
			Adaptive: job.Adaptive, Sobol: job.Sobol, VolumePaths: job.VolumePaths,
			Caustics: job.Caustics, Spectral: job.Spectral, Signed: true, AdaptiveWavelengths: job.AdaptiveWavelengths, Polarized: job.Polarized, Polarizer: job.Polarizer, ThinLens: job.ThinLens,
			DenoisePasses: job.DenoisePasses, Samples: job.Samples, Bounces: job.Bounces,
			Seed: job.Seed + uint32(i)*12347 + uint32(j)*619, Previous: &prev, Raster: !job.Panorama, Panorama: job.Panorama,
		}
		if i == 0 || p.Views[0].Lens.Cut {
			settings.Previous = nil
		}
		settings.ApertureGuides = job.ApertureGuides
		settings.DenoiseDirect = job.DenoiseDirect
		settings.Confidence = job.Confidence
		settings.DenoiseSpectral = job.DenoiseSpectral
		settings.PathBudget = job.budgetShare(j, 1, len(samples))
		if job.PathBudget != 0 && settings.PathBudget == 0 {
			return nil, nil, fmt.Errorf("film: path budget too small for shutter samples")
		}
		settings.ResetHistory = j == 0 && (job.Warmup == 0 || job.Readout != 0)
		settings.StripRows = job.CheckpointRows
		if job.parts != nil {
			settings.Strips = stripSample{job.parts, band, j}
		}
		frame, err := r.TraceReference(ctx, &p, settings)
		if err != nil {
			return nil, nil, err
		}
		if history != nil {
			history.accumulate(frame, band, float32(sample.weight/total))
		}
		if j == 0 {
			result = frame
			continue
		}
		// Motion is part of the exposure. Average already filtered
		// subframes so a moving edge never contributes to noise.
		t := float32(sample.weight / exposure)
		for k, b := range frame.Confidence {
			result.Confidence[k].Blend(b, t)
		}
		for k, b := range frame.Deep {
			result.Deep[k] = render.BlendDeep(result.Deep[k], b, t)
		}
		for k, b := range frame.Passes {
			result.Passes[k].Blend(b, t)
		}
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
		for k, b := range frame.DirectCorrection {
			a := result.DirectCorrection[k]
			result.DirectCorrection[k] = a.Add(b.Sub(a).Mul(t))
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
	if job.Spectral && result != nil {
		result.Clip()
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
func publish(name string, f *render.ReferenceFrame, rec receipt, compress bool, header frameHeader) error {
	dir := filepath.Dir(name)
	file, err := os.CreateTemp(dir, ".frame-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	h := sha256.New()
	if f.Deep != nil {
		err = writeDeep(io.MultiWriter(file, h), f, header)
	} else if compress {
		err = writeEXR(file, f, file, header)
		// Hash the final file after the variable offsets have been written.
		if err == nil {
			_, err = file.Seek(0, io.SeekStart)
		}
		if err == nil {
			_, err = io.Copy(h, file)
		}
	} else {
		err = writeEXR(io.MultiWriter(file, h), f, nil, header)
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
