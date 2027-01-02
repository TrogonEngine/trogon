// Package audiofile reads whole WAV and Ogg Vorbis files for tools that
// measure sound. Games stream or bake theirs.
package audiofile

import (
	"bytes"
	"context"
	"errors"
	"io"

	"github.com/trogonengine/trogon/audio/mixer"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// MaxBytes is the largest file, and MaxSamples the longest sound, that a tool
// should read: six minutes of stereo at 48 kHz.
const (
	MaxBytes   = 128 << 20
	MaxSamples = 6 * 60 * 48000 * 2
)

// Decode returns the samples of a file at its own rate, without loop points.
// It tells the format from the content.
func Decode(ctx context.Context, data []byte) (*audio.Clip, error) {
	if len(data) > MaxBytes {
		return nil, errors.New("audio file is over 128 MiB")
	}
	if !bytes.HasPrefix(data, []byte("OggS")) {
		c, err := bake.DecodeWAV(data, 0, 0)
		if err == nil && len(c.PCM) > MaxSamples {
			return nil, errTooLong()
		}
		return c, err
	}
	src := bytes.NewReader(data)
	format, decode, err := mixer.NewVorbisDecoder(ctx, src, 0, 0)
	if err != nil {
		return nil, err
	}
	c := &audio.Clip{Format: format}
	var pcm [4096]float32
	for {
		n, err := decode(ctx, pcm[:])
		if err != nil && err != io.EOF {
			return nil, err
		}
		if c.PCM = append(c.PCM, pcm[:n]...); len(c.PCM) > MaxSamples {
			return nil, errTooLong()
		}
		if err == io.EOF {
			if src.Len() > 0 {
				return nil, errors.New("trailing data after the Vorbis stream")
			}
			return c, nil
		}
		if n == 0 {
			return nil, io.ErrNoProgress
		}
	}
}

func errTooLong() error { return errors.New("audio is longer than six minutes of stereo at 48 kHz") }
