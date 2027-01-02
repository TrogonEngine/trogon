package bake

import (
	"context"
	"fmt"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// WAVImporter bakes resident sound effects. Loop settings are source frame
// indices, with an exclusive end. Omitting both plays the clip once.
type WAVImporter struct{}

func (WAVImporter) Name() string         { return "wav" }
func (WAVImporter) Version() int         { return 1 }
func (WAVImporter) Extensions() []string { return []string{".wav"} }
func (WAVImporter) Import(_ context.Context, in *ImportContext) error {
	var settings struct {
		Start int `json:"loop_start"`
		End   int `json:"loop_end"`
	}
	if err := in.DecodeSettings(&settings); err != nil {
		return err
	}
	clip, err := decodeWAV(in.Source, settings.Start, settings.End, in.Limits.MaxFileBytes)
	if err != nil {
		return fmt.Errorf("%s: %w", in.Path, err)
	}
	data, err := audio.EncodePCM(clip)
	if err != nil {
		return err
	}
	// An empty blob includes the aligned header and chunk table.
	overhead := int64(len(assets.EncodeBlob(in.GUID, nil)))
	const align = assets.ContainerAlign
	padded := (int64(len(data)) + align - 1) &^ (align - 1)
	if overhead+padded > in.Limits.MaxFileBytes {
		return fmt.Errorf("%s: baked WAV exceeds file limit", in.Path)
	}
	in.Emit("", &assets.Blob{Data: data})
	return nil
}
