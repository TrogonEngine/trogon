package bake

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// Speech renders a line to PCM with eSpeak NG. It needs no audio device.
// Use it when baking or before playback, never from the audio callback.
func Speech(ctx context.Context, text, voice string, wpm int) (*audio.Clip, error) {
	data, err := SpeechWAV(ctx, text, voice, wpm)
	if err != nil {
		return nil, err
	}
	return DecodeWAV(data, 0, 0)
}

// SpeechWAV returns the voice line in its importable source format.
func SpeechWAV(ctx context.Context, text, voice string, wpm int) ([]byte, error) {
	if len(text) > 4096 || strings.TrimSpace(text) == "" {
		return nil, errors.New("supply 1–4096 bytes of speech")
	}
	if voice == "" {
		voice = "en"
	}
	if wpm == 0 {
		wpm = 170
	}
	if wpm < 80 || wpm > 450 {
		return nil, errors.New("speed must be 80–450 words per minute")
	}
	dir, err := os.MkdirTemp("", "speech-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "line.wav")
	cmd := exec.CommandContext(ctx, "espeak-ng", "-w", file, "-v", voice, "-s", strconv.Itoa(wpm), "--stdin")
	cmd.Stdin = strings.NewReader(text)
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return os.ReadFile(file)
}
