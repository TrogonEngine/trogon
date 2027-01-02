package bake

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"path"
	"strconv"

	"github.com/trogonengine/trogon/content/assets/bake/vdb"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// VDBImporter bakes OpenVDB files into a [gfx.VolumeClip] in a blob: smoke,
// fire and clouds. A sequence is imported through its first file.
type VDBImporter struct{}

const maxVDBFrames = 4096

func (VDBImporter) Name() string         { return "vdb" }
func (VDBImporter) Version() int         { return 2 }
func (VDBImporter) Extensions() []string { return []string{".vdb"} }
func (VDBImporter) Import(ctx context.Context, in *ImportContext) error {
	settings := struct {
		// Frames is the number of files, counted on from the number at the
		// end of this file's name. 0 leaves the file out, for the later ones
		// of a sequence.
		Frames int     `json:"frames"`
		FPS    float32 `json:"fps"`
		// Up is the axis that points up in the file: y or z.
		Up      string  `json:"up"`
		Scale   float64 `json:"scale"`
		MaxSide int     `json:"max_side"`
		// Precision is the number of bits of density to keep.
		Precision   int    `json:"precision"`
		Density     string `json:"density"`
		Temperature string `json:"temperature"`
		Emission    string `json:"emission"`
	}{Frames: 1, FPS: 24, Up: "y", Scale: 1, MaxSide: 256, Precision: 10}
	if err := in.DecodeSettings(&settings); err != nil {
		return err
	}
	if settings.Frames == 0 {
		return nil
	}
	if settings.Frames < 0 || settings.Frames > maxVDBFrames || settings.Up != "y" && settings.Up != "z" {
		return fmt.Errorf(`%w: %s: frames must be 0 to %d and up "y" or "z"`, assets.ErrUnsupported, in.Path, maxVDBFrames)
	}
	at := 0
	data, err := gfx.EncodeVolumeClip(settings.FPS, settings.Precision, func() (*gfx.VolumeData, error) {
		if at == settings.Frames {
			return nil, nil
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		p, src := in.Path, in.Source
		if at > 0 {
			var err error
			if p, err = numbered(in.Path, at); err != nil {
				return nil, err
			}
			if src, err = in.ReadFile(p); err != nil {
				return nil, err
			}
		}
		at++
		if int64(len(src)) > in.Limits.MaxFileBytes {
			return nil, fmt.Errorf("%s: %w", p, assets.ErrLimit)
		}
		f, err := vdb.Open(src)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, unsupported(err))
		}
		v, err := f.Volume(vdb.Options{Density: settings.Density, Temperature: settings.Temperature, Emission: settings.Emission,
			ZUp: settings.Up == "z", Scale: settings.Scale, MaxSide: settings.MaxSide, MaxLeaves: int(in.Limits.MaxFileBytes / 2048),
			Warn: func(format string, args ...any) { in.Warn("%s: %s", path.Base(p), fmt.Sprintf(format, args...)) }})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p, unsupported(err))
		}
		return v, nil
	})
	if err != nil {
		return err
	}
	const align = assets.ContainerAlign
	padded := (int64(len(data)) + align - 1) &^ (align - 1)
	if int64(len(assets.EncodeBlob(in.GUID, nil)))+padded > in.Limits.MaxFileBytes {
		return fmt.Errorf("%s: %w", in.Path, assets.ErrLimit)
	}
	in.Emit("", &assets.Blob{Data: data})
	return nil
}

// VDBFrames returns the other files that the .vdb file p reads with the
// settings of its .meta: the later frames of its sequence.
func VDBFrames(p string, settings []byte) ([]string, error) {
	var s struct {
		Frames int `json:"frames"`
	}
	if len(settings) > 0 {
		if err := json.Unmarshal(settings, &s); err != nil {
			return nil, err
		}
	}
	var out []string
	for i := 1; i < min(s.Frames, maxVDBFrames); i++ {
		name, err := numbered(p, i)
		if err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, nil
}

func unsupported(err error) error {
	if errors.Is(err, vdb.ErrUnsupported) {
		return fmt.Errorf("%w: %w", assets.ErrUnsupported, err)
	}
	return err
}

// numbered returns the path of a sequence n files after p, with as many
// digits.
func numbered(p string, n int) (string, error) {
	ext := path.Ext(p)
	stem := p[:len(p)-len(ext)]
	k := len(stem)
	for k > 0 && stem[k-1] >= '0' && stem[k-1] <= '9' {
		k--
	}
	first, err := strconv.Atoi(stem[k:])
	if err != nil {
		return "", fmt.Errorf("%w: %s: the first file of a sequence needs a number at the end of its name", assets.ErrUnsupported, p)
	}
	return fmt.Sprintf("%s%0*d%s", stem[:k], len(stem)-k, first+n, ext), nil
}
