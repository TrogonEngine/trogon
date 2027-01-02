package mixer

import (
	"bytes"
	"context"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// OpenVorbis prepares a baked OGG1 blob. Keep the blob immutable until the
// producer exits. Run the returned task once on a service worker, wait for
// stream.Ready before submitting the clip and cancel the task on voice teardown.
// The mixer only reads from the bounded PCM ring.
func OpenVorbis(ctx context.Context, blob []byte) (*Stream, func(context.Context) error, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	v, err := a.DecodeVorbis(blob)
	if err != nil {
		return nil, nil, err
	}
	f, decode, err := NewVorbisDecoder(ctx, bytes.NewReader(v.Data), v.LoopStart, v.LoopEnd)
	if err != nil {
		return nil, nil, err
	}
	s, err := NewStream(f)
	if err != nil {
		return nil, nil, err
	}
	return s, func(ctx context.Context) error { return s.Run(ctx, decode) }, nil
}
