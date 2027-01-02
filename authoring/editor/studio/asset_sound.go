package studio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path"
	"strings"
	"sync/atomic"

	"github.com/trogonengine/trogon/audio/mixer"
	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// An assetSound is a sound file of the panel that plays. A worker decodes it
// and opens the device; after that only the poll of the panel touches it.
type assetSound struct {
	file   string
	stop   context.CancelFunc
	ready  chan error // from the worker
	open   bool
	device audio.Device
	track  speechTrack  // counts frames in the callback
	short  bool         // only the start of a long file plays
	silent atomic.Int32 // callbacks after the last sample
}

// hearSeconds is how much of a long file plays. It is decoded as a whole.
const hearSeconds = 180

// endBlocks of silence let the last samples leave the queue of the device.
const endBlocks = 4

// toggleSound plays a sound file of the project, or stops it.
func (e *studio) toggleSound(file string) {
	playing := e.sound != nil && e.sound.file == file
	if err := e.stopSound(); err != nil {
		e.fail(err)
	}
	ui := e.assetPanel
	if ui.file != file || ui.many() {
		ui.selectFile(file)
	}
	e.painted = image.Point{}
	if playing || e.library == nil || e.library.group == nil {
		return
	}
	device := e.soundOut
	if device == nil {
		device = speechDevice
	}
	s := &assetSound{file: file, ready: make(chan error, 1), device: device()}
	if s.device == nil {
		ui.say(noSound(errors.New("this computer has no sound output for Studio")), true)
		return
	}
	ctx, cancel := context.WithCancel(e.library.group.Context())
	s.stop = cancel
	dir := e.root
	if err := e.library.group.Go("sound", func(context.Context) error {
		s.ready <- s.start(ctx, dir)
		return nil
	}); err != nil {
		cancel()
		ui.say(noSound(err), true)
		return
	}
	e.sound = s
	e.usedAsset(file)
}

func noSound(err error) string { return "Cannot play the sound. " + sentence(err) }

// start opens the device and lets it play. After an error the device is closed.
func (s *assetSound) start(ctx context.Context, dir string) (err error) {
	defer func() {
		if err != nil {
			err = errors.Join(err, s.device.Close())
		}
	}()
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	data, err := browser.ReadFile(root, s.file, assets.DefaultLimits().MaxFileBytes)
	if err != nil {
		return err
	}
	if s.track.pcm, s.track.rate, s.short, err = decodeSound(ctx, s.file, data); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err // stopped before it began
	}
	if err := s.device.Start(audio.Format{Rate: int(s.track.rate), Channels: 2}, func(out []float32) {
		if s.track.frame.Load() >= int64(len(s.track.pcm)/2) {
			s.silent.Add(1)
		}
		s.track.render(out)
	}); err != nil {
		return fmt.Errorf("the sound output did not open. Is a speaker on? (%w)", err)
	}
	return nil
}

// decodeSound gives the samples of a sound file in stereo.
func decodeSound(ctx context.Context, name string, data []byte) (pcm []float32, rate int64, short bool, err error) {
	add := func(block []float32, channels int) bool {
		for i := 0; i+channels <= len(block); i += channels {
			if int64(len(pcm)/2) >= hearSeconds*rate {
				return false
			}
			pcm = append(pcm, block[i], block[i+channels-1])
		}
		return true
	}
	if strings.EqualFold(path.Ext(name), ".wav") {
		clip, err := bake.DecodeWAV(data, 0, 0)
		if err != nil {
			return nil, 0, false, err
		}
		rate = int64(clip.Format.Rate)
		short = !add(clip.PCM, clip.Format.Channels)
		return pcm, rate, short, nil
	}
	format, decode, err := mixer.NewVorbisDecoder(ctx, bytes.NewReader(data), 0, 0)
	if err != nil {
		return nil, 0, false, err
	}
	if format.Channels < 1 || format.Channels > 2 || format.Rate < 1 {
		return nil, 0, false, fmt.Errorf("a sound with %d channels does not play here", format.Channels)
	}
	rate = int64(format.Rate)
	var block [4096]float32
	for {
		n, err := decode(ctx, block[:])
		if !add(block[:n], format.Channels) {
			return pcm, rate, true, nil
		}
		switch {
		case err == io.EOF && len(pcm) == 0:
			return nil, 0, false, errors.New("the file holds no sound")
		case err == io.EOF:
			return pcm, rate, false, nil
		case err != nil:
			return nil, 0, false, err
		case n == 0:
			return nil, 0, false, io.ErrNoProgress
		}
	}
}

// pollSound runs between frames. A sound stops at its end, and as soon as
// something else is selected or the panel is gone.
func (e *studio) pollSound() {
	s := e.sound
	if s == nil {
		return
	}
	if !s.open {
		select {
		case err := <-s.ready:
			s.open = true
			if err != nil {
				s.device = nil // start has closed it
				e.sound = nil
				s.stop()
				e.painted = image.Point{}
				if e.assetPanel != nil && e.assetPanel.file == s.file && !errors.Is(err, context.Canceled) {
					e.assetPanel.say(noSound(err), true)
				}
				return
			}
			if s.short && e.assetPanel != nil {
				e.assetPanel.say(fmt.Sprintf("Plays the first %d minutes", hearSeconds/60), false)
			}
		default:
		}
	}
	ui := e.assetPanel
	switch {
	case ui == nil || !e.assetsShown() || ui.file != s.file || ui.many() || s.open && s.silent.Load() > endBlocks:
		if err := e.stopSound(); err != nil {
			e.fail(err)
		}
	case s.open && s.device.Lost():
		_ = e.stopSound()
		ui.say(noSound(errors.New("the sound output is gone")), true)
	}
}

// stopSound silences the sound. One whose device is not open yet closes it
// by itself once it is.
func (e *studio) stopSound() error {
	s := e.sound
	if s == nil {
		return nil
	}
	e.sound = nil
	e.painted = image.Point{}
	s.stop()
	if s.open {
		return s.device.Close()
	}
	go func() {
		if <-s.ready == nil {
			_ = s.device.Close()
		}
	}()
	return nil
}

// paintPlayMark draws the button that plays a sound file.
func (e *studio) paintPlayMark(p painter, r image.Rectangle, file string) {
	playing := e.sound != nil && e.sound.file == file
	icon, name, ink, back := "play", "Play ", uint32(theme.Bright), uint32(theme.Raised)
	if playing {
		icon, name, ink = "stop", "Stop ", theme.Orange
	}
	if p.over(r) {
		back = theme.Bevel
	}
	p.box(r, r.Dy()/2, back, theme.Bevel)
	p.icon(icon, (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2, r.Dy()*6/10, ink)
	p.register(r, button{name: name + path.Base(file), field: "assets/play/" + file, selected: playing, do: func() { e.toggleSound(file) }})
}
