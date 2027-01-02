package studio

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sync/atomic"
	"time"

	"github.com/trogonengine/trogon/audio/mixer"
	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// Decode once so pause and arbitrary seeks never need disk access in the
// callback. The UI owns the device and the callback only reads immutable PCM.
type speechTrack struct {
	device audio.Device
	pcm    []float32
	rate   int64
	frame  atomic.Int64 // stereo frames, -1 while paused
	note   string
}

func readSpeech(root string, line character.Line) (*speechTrack, error) {
	if !fs.ValidPath(line.Audio) {
		return nil, errors.New("invalid audio path")
	}
	f, err := os.OpenInRoot(root, line.Audio)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() || st.Size() > 16<<20 {
		return nil, errors.New("expected an Ogg file up to 16 MiB")
	}
	ctx := context.Background()
	format, decode, err := mixer.NewVorbisDecoder(ctx, io.LimitReader(f, 16<<20), 0, 0)
	if err != nil {
		return nil, err
	}
	if format.Rate < 8000 || format.Rate > 96000 || format.Channels < 1 || format.Channels > 2 {
		return nil, errors.New("unsupported speech format")
	}
	t := &speechTrack{rate: int64(format.Rate)}
	var block [4096]float32
	// One minute of stereo at 48 kHz. Stop early at the line's out point.
	end := int(min(line.Length, time.Hour) * time.Duration(t.rate) / time.Second)
	const maxFrames = 60 * 48000
	for len(t.pcm)/2 < end {
		n, err := decode(ctx, block[:])
		for i := 0; i < n && len(t.pcm)/2 < end; i += format.Channels {
			if len(t.pcm)/2 >= maxFrames {
				return nil, errors.New("clip exceeds 2880000 frames")
			}
			t.pcm = append(t.pcm, block[i], block[i+format.Channels-1])
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, io.ErrNoProgress
		}
	}
	if len(t.pcm) == 0 {
		return nil, errors.New("empty clip")
	}
	return t, nil
}

func (t *speechTrack) render(out []float32) {
	clear(out)
	start := t.frame.Load()
	if start < 0 || start >= int64(len(t.pcm)/2) {
		return
	}
	n := copy(out, t.pcm[2*start:])
	// A pause or seek issued while we filled the buffer takes precedence.
	t.frame.CompareAndSwap(start, start+int64(n/2))
}

func (c *characterView) startSpeech(root string, device audio.Device) {
	if c.aud.Line().Audio != "" {
		c.voice = openSpeech(root, c.aud.Line(), device)
	}
}

// openSpeech plays a line's audio, paused until it is told where. A failure
// leaves a silent track that says why.
func openSpeech(root string, line character.Line, device audio.Device) *speechTrack {
	track, err := readSpeech(root, line)
	if err == nil && device == nil {
		err = errors.New("no audio backend")
	}
	if err == nil {
		err = device.Start(audio.Format{Rate: int(track.rate), Channels: 2}, track.render)
		if err != nil {
			_ = device.Close()
		}
	}
	if err != nil {
		return &speechTrack{note: fmt.Sprintf("Silent (%v)", err)}
	}
	track.device = device
	return track
}

func (c *characterView) syncSpeech(seek bool) {
	t := c.voice
	if t == nil || t.device == nil {
		return
	}
	if t.device.Lost() {
		_ = c.closeSpeech()
		c.voice = &speechTrack{note: "Silent (device lost)"}
		return
	}
	t.follow(c.aud.Cursor(), !c.aud.Paused() && !c.aud.Done(), seek)
}

// follow keeps the audio at the performance's cursor.
func (t *speechTrack) follow(cursor time.Duration, playing, seek bool) {
	if !playing {
		t.frame.Store(-1)
		return
	}
	at := int64(min(cursor, time.Hour)) * t.rate / int64(time.Second)
	now := t.frame.Load()
	// Leave room for the native output queue. Correct a stall on the next update.
	if seek || now < 0 || now-at > t.rate/5 || at-now > t.rate/5 {
		t.frame.Store(min(at, int64(len(t.pcm)/2)))
	}
}

func (c *characterView) closeSpeech() error {
	t := c.voice
	c.voice = nil
	if t != nil && t.device != nil {
		return t.device.Close()
	}
	return nil
}
