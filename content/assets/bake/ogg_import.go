package bake

import (
	"context"
	"fmt"
	"math"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// OggImporter preserves Vorbis audio for streaming. Loop points use source
// frames with an exclusive end, just like WAVImporter.
type OggImporter struct{}

func (OggImporter) Name() string         { return "ogg" }
func (OggImporter) Version() int         { return 1 }
func (OggImporter) Extensions() []string { return []string{".ogg"} }

// OggLoopPoints parses the same source-frame offsets for preview and bake.
func OggLoopPoints(in *ImportContext) (int, int, error) {
	var settings struct {
		Start int `json:"loop_start"`
		End   int `json:"loop_end"`
	}
	if err := in.DecodeSettings(&settings); err != nil {
		return 0, 0, err
	}
	return settings.Start, settings.End, nil
}

func (OggImporter) Import(_ context.Context, in *ImportContext) error {
	start, end, err := OggLoopPoints(in)
	if err != nil {
		return err
	}
	// Budget the complete aligned container before copying compressed bytes.
	const align = assets.ContainerAlign
	overhead := uint64(len(assets.EncodeBlob(in.GUID, nil)))
	padded := (uint64(len(in.Source)) + audio.VorbisHeaderSize + align - 1) &^ (align - 1)
	if overhead+padded > math.MaxInt || int64(overhead+padded) > in.Limits.MaxFileBytes {
		return fmt.Errorf("%w: %s: baked Ogg exceeds file limit", assets.ErrLimit, in.Path)
	}
	data, err := audio.EncodeVorbis(in.Source, start, end)
	if err != nil {
		return fmt.Errorf("%s: %w", in.Path, err)
	}
	in.Emit("", &assets.Blob{Data: data})
	return nil
}
