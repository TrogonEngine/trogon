package bake

import (
	"context"
	"fmt"

	"github.com/trogonengine/trogon/content/assets/bake/ibl"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// HDRImporter prefilters a Radiance environment into a sky blob. FaceSize
// selects the renderer's probe resolution, 64 if omitted.
type HDRImporter struct{}

func (HDRImporter) Name() string         { return "hdr" }
func (HDRImporter) Version() int         { return 2 }
func (HDRImporter) Extensions() []string { return []string{".hdr"} }
func (HDRImporter) Import(ctx context.Context, in *ImportContext) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if int64(len(in.Source)) > in.Limits.MaxFileBytes {
		return fmt.Errorf("%s: %w", in.Path, assets.ErrLimit)
	}
	settings := struct {
		FaceSize uint32 `json:"face_size"`
	}{64}
	if err := in.DecodeSettings(&settings); err != nil {
		return err
	}
	m, err := ibl.Bake(in.Source, settings.FaceSize)
	if err != nil {
		return fmt.Errorf("%s: %w", in.Path, err)
	}
	data, err := m.MarshalBinary()
	if err != nil {
		return err
	}
	const align = assets.ContainerAlign
	padded := (int64(len(data)) + align - 1) &^ (align - 1)
	if int64(len(assets.EncodeBlob(in.GUID, nil)))+padded > in.Limits.MaxFileBytes {
		return fmt.Errorf("%s: %w", in.Path, assets.ErrLimit)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	in.Emit("", &assets.Blob{Data: data})
	return nil
}
