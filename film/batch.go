package film

import (
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render"
)

type Job struct {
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
	if job.Spectral && job.Samples%16 != 0 {
		return fmt.Errorf("film: spectral rendering requires a multiple of 16 samples")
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
			continue
		}
		for j := job.Warmup; j > 0; j-- {
			if err := ctx.Err(); err != nil {
				return err
			}
			p, _, err := s.Sample(base, float64(max(0, i-j)))
			if err != nil {
				return err
			}
			p.Views[0].Lens.Cut = p.Views[0].Lens.Cut || j == job.Warmup
			p.Environment.RayTracing = true
			if err = r.PrewarmFrame(&p); err != nil {
				return err
			}
		}
		var result *render.ReferenceFrame
		var cues []Cue
		for j := 0; j < job.Subframes; j++ {
			at := float64(i) + (float64(j)+.5)/float64(job.Subframes)*min(1, float64(s.Lens.Shutter)*s.FPS)
			p, sound, err := s.Sample(base, at)
			if err != nil {
				return err
			}
			if j == 0 {
				cues = sound
			}
			prev, _, err := s.Sample(base, max(0, at-1))
			if err != nil {
				return err
			}
			settings := render.ReferenceSettings{Spectral: job.Spectral, ThinLens: job.ThinLens, Previous: &prev, Samples: job.Samples, Bounces: job.Bounces, Seed: job.Seed + uint32(i)*12347 + uint32(j)*619, Raster: true}
			if i == 0 || p.Views[0].Lens.Cut {
				settings.Previous = nil
			}
			settings.ResetHistory = j == 0 && job.Warmup == 0
			frame, err := r.TraceReference(ctx, &p, settings)
			if err != nil {
				return err
			}
			if j == 0 {
				result = frame
				continue
			}
			for k, b := range frame.Pixels {
				a := &result.Pixels[k]
				t := 1 / float32(j+1)
				a.Direct = a.Direct.Add(b.Direct.Sub(a.Direct).Mul(t))
				a.Indirect = a.Indirect.Add(b.Indirect.Sub(a.Indirect).Mul(t))
				a.Emission = a.Emission.Add(b.Emission.Sub(a.Emission).Mul(t))
				a.Raster = a.Raster.Add(b.Raster.Sub(a.Raster).Mul(t))
				a.Sun += (b.Sun - a.Sun) * t
			}
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := publish(name, result, receipt{Job: signature, Cues: cues}); err != nil {
			return err
		}
	}
	return nil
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
func publish(name string, f *render.ReferenceFrame, rec receipt) error {
	dir := filepath.Dir(name)
	file, err := os.CreateTemp(dir, ".frame-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	h := sha256.New()
	err = EXR(io.MultiWriter(file, h), f)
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
