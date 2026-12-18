// This overlay exercises Studio's real decode, audition, mesh and device
// callback without opening a microphone, mixer or physical output.
package studio

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/audio"
	"github.com/trogonengine/core/contracts/platform"
	store "github.com/trogonengine/core/world"
)

type pulseOutput struct {
	format       audio.Format
	render       func([]float32)
	lost, closed bool
}

func (d *pulseOutput) Start(f audio.Format, render func([]float32)) error {
	d.format, d.render = f, render
	return nil
}
func (d *pulseOutput) Reconfigure(audio.Format) error { return fmt.Errorf("use a fresh device") }
func (d *pulseOutput) Close() error                   { d.closed = true; return nil }
func (d *pulseOutput) Lost() bool                     { return d.lost }

func TestStudioPulses(t *testing.T) {
	for _, rate := range []int{44100, 48000} {
		t.Run(fmt.Sprint(rate), func(t *testing.T) {
			dir := filepath.Join(os.Getenv("TROGON_SYNC"), fmt.Sprint(rate))
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			app := core.NewApp(store.New(), previewTypes{})
			check(app.Start())
			defer app.Shutdown()
			s := &studio{root: filepath.Join(dir, "project"), path: "level.scene", charPath: "pulse.character"}
			check(s.Init(app))
			s.execute(keyCharacter, false)
			s.execute(keyPlay, false)
			c := &s.char
			if c.aud == nil {
				t.Fatal(s.status)
			}
			d := new(pulseOutput)
			c.startSpeech(s.root, d)
			if d.format != (audio.Format{Rate: rate, Channels: 2}) || d.render == nil {
				t.Fatal("wrong device format", s.auditionStatus())
			}
			const frames = 256
			block := make([]float32, frames*2)
			var sound, visible []int
			var previous, opened bool
			var neutral [32]byte
			// Sample the simulated output clock at block boundaries. A marker is
			// timed by its decoded sample, not by the callback that supplied it.
			next := 0
			for tick := 0; tick < 300; tick++ {
				if tick > 0 {
					s.advance(1)
				}
				opened = false
				for _, w := range c.aud.Face.Weights {
					if w.Morph == "viseme.aa" && w.Value > .5 {
						opened = true
					}
				}
				if tick == 0 || opened != previous {
					s.paint(image.Pt(960, 600))
					if c.mesh.img == nil || c.mesh.problem() != nil {
						t.Fatal("missing mesh", c.mesh.problem())
					}
					hash := sha256.Sum256(c.mesh.img.Pix)
					if tick == 0 {
						neutral = hash
					}
					if opened == (hash == neutral) {
						t.Fatalf("mesh does not match cue at %d", tick)
					}
					if tick == 0 || opened && len(visible) == 0 {
						file, err := os.Create(filepath.Join(dir, fmt.Sprintf("open-%t.png", opened)))
						check(err)
						check(png.Encode(file, c.mesh.img))
						check(file.Close())
					}
					if opened {
						visible = append(visible, tick*rate/60)
					}
					previous = opened
				}
				for next < (tick+1)*rate/60 {
					d.render(block)
					for i := 0; i < len(block); i += 2 {
						if (block[i] > .1 || block[i] < -.1) && (len(sound) == 0 || next+i/2-sound[len(sound)-1] > rate/8) {
							sound = append(sound, next+i/2)
						}
					}
					next += frames
				}
			}
			if len(sound) != 20 || len(visible) != 20 {
				t.Fatal("missing pulse or mesh change", sound, visible)
			}
			// Exercise the transport after the measurement so the scheduled clock
			// cannot hide stale speech by dropping, resampling or skipping buffers.
			key := func(k platform.Key) { check(s.auditionKey(k)) }
			silent := func() {
				d.render(block)
				for _, x := range block {
					if x != 0 {
						t.Fatal("previous speech during pause")
					}
				}
			}
			key(platform.KeyHome)
			s.advance(6)
			key(platform.KeySpace)
			silent()
			key(platform.KeyRight)
			silent()
			key(platform.KeySpace)
			verify := func() {
				at := int(c.aud.Cursor() * time.Duration(rate) / time.Second)
				d.render(block)
				if !slices.Equal(block, c.voice.pcm[2*at:2*at+len(block)]) {
					t.Fatal("stale callback after transport", at)
				}
			}
			verify()
			key(platform.KeyLeft)
			verify()
			if !slices.ContainsFunc(block, func(x float32) bool { return x > .1 || x < -.1 }) {
				t.Fatal("seek missed pulse")
			}
			d.lost = true
			s.advance(1)
			if !d.closed || c.voice.note == "" || c.aud == nil {
				t.Fatal("loss did not release device")
			}
			s.execute(keyPlay, false)
			s.execute(keyPlay, false)
			other := new(pulseOutput)
			c.startSpeech(s.root, other)
			if other.render == nil || other.format != d.format {
				t.Fatal("new output failed")
			}
			other.render(block)
			if !slices.Equal(block, c.voice.pcm[:len(block)]) {
				t.Fatal("restart resumed old speech")
			}
			s.execute(keyPlay, false)
			if !other.closed {
				t.Fatal("new output leaked")
			}
			report := map[string]any{"rate": rate, "block_frames": frames, "ticks": 300, "sound_frames": sound, "mesh_frames": visible, "pause": true, "seek": true, "loss": true, "fresh_output_on_replay": true}
			data, err := json.MarshalIndent(report, "", "  ")
			check(err)
			check(os.WriteFile(filepath.Join(dir, "trace.json"), data, 0600))
		})
	}
}
