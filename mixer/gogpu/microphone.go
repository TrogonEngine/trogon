//go:build windows || (android && arm64) || (((linux && !android) || darwin || (freebsd && gogpu_pulse)) && (amd64 || arm64)) || (js && wasm)

package gogpu

import (
	"errors"
	"fmt"

	"github.com/trogonengine/trogon/mixer/drivers"
)

// ErrNoMicrophone means that this system cannot record yet. Linux can,
// through PulseAudio or PipeWire.
var ErrNoMicrophone = errors.New("audio: this system cannot record yet")

// Microphone records what the player says. It keeps the last second, so read
// it in every frame. Its methods may be called from any goroutine.
type Microphone struct{ r *audio.Recorder }

// OpenMicrophone starts to record in mono at this sample rate, such as
// voice.Rate. An empty device is the player's choice in the system's settings.
// Open it only when the player has asked to speak, and show that it is on.
func OpenMicrophone(rate int, device string) (*Microphone, error) {
	r, err := audio.OpenRecorder(audio.RecorderConfig{SampleRate: rate, Channels: 1, Device: device})
	if errors.Is(err, audio.ErrNoRecorder) {
		return nil, ErrNoMicrophone
	}
	if err != nil {
		return nil, fmt.Errorf("audio: open microphone: %w", err)
	}
	return &Microphone{r}, nil
}

// Read fills dst with the oldest samples not read yet and returns how many
// there were. It never waits. An error means that the microphone is gone:
// close it, and open one again when the player wants to.
func (m *Microphone) Read(dst []float32) (int, error) { return m.r.ReadFloat32s(dst) }

// Close stops recording.
func (m *Microphone) Close() error { return m.r.Close() }
