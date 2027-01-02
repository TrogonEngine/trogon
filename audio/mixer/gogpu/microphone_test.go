//go:build linux && !android && (amd64 || arm64)

package gogpu

import (
	"math"
	"os"
	"testing"
	"time"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// TestMicrophone plays a tone into a silent output and records that. Name one
// and its monitor: AUDIO_TEST_SINK=x with "pactl load-module module-null-sink
// sink_name=x". It never opens a real microphone.
func TestMicrophone(t *testing.T) {
	sink := os.Getenv("AUDIO_TEST_SINK")
	if sink == "" {
		t.Skip("AUDIO_TEST_SINK is not set")
	}
	t.Setenv("PULSE_SINK", sink)
	const rate = 16000
	d, n := New(), 0
	if err := d.Start(a.Format{Rate: 48000, Channels: 2}, func(b []float32) {
		for i := range b {
			b[i] = float32(.25 * math.Sin(2*math.Pi*440*float64(n/2)/48000))
			n++
		}
	}); err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	m, err := OpenMicrophone(rate, sink+".monitor")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	var got []float32
	b := make([]float32, rate)
	for end := time.Now().Add(4 * time.Second); len(got) < 2*rate && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		n, err := m.Read(b)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, b[:n]...)
	}
	if len(got) < 2*rate {
		t.Fatalf("only %d samples in 4 seconds", len(got))
	}
	sum := 0.
	for _, v := range got[rate : 2*rate] {
		sum += float64(v) * float64(v)
	}
	if level := math.Sqrt(sum / rate); math.Abs(level-.25/math.Sqrt2) > .01 {
		t.Errorf("the recording has the level %.3f, want 0.177", level)
	}
}
