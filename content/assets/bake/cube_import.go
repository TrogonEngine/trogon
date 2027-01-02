package bake

import (
	"context"
	"fmt"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// CubeImporter bakes the .cube files of grading programs into a
// [gfx.ColorTable] in a blob, which [gfx.OpenColorTable] opens.
type CubeImporter struct{}

func (CubeImporter) Name() string         { return "cube" }
func (CubeImporter) Version() int         { return 1 }
func (CubeImporter) Extensions() []string { return []string{".cube"} }
func (CubeImporter) Import(_ context.Context, in *ImportContext) error {
	settings := struct {
		// MaxSide resamples a larger cube to this side.
		MaxSide int `json:"max_side"`
	}{MaxSide: 65}
	if err := in.DecodeSettings(&settings); err != nil {
		return err
	}
	if settings.MaxSide < 2 || settings.MaxSide > gfx.MaxColorCube {
		return fmt.Errorf("%w: %s: max_side must be 2 to %d", assets.ErrUnsupported, in.Path, gfx.MaxColorCube)
	}
	t, err := gfx.ParseCube(in.Source)
	if err != nil {
		return fmt.Errorf("%w: %s: %w", assets.ErrCorrupt, in.Path, err)
	}
	if t.Size > settings.MaxSide {
		t = t.Resize(settings.MaxSide)
	}
	data, err := gfx.EncodeColorTable(t)
	if err != nil {
		return fmt.Errorf("%s: %w", in.Path, err)
	}
	in.Emit("", &assets.Blob{Data: data})
	return nil
}
