// Copyright 2026 The gogpu Authors
// SPDX-License-Identifier: MIT

package audio

import (
	"errors"
	"math"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

// counting records 1, 2, 3 and so on, and fails after a number of blocks.
type counting struct {
	next, blocks, size int
	closed             atomic.Bool
}

var errUnplugged = errors.New("unplugged")

func (c *counting) Read(dst []float32) ([]float32, error) {
	if c.blocks == 0 {
		return dst, errUnplugged
	}
	c.blocks--
	for range c.size {
		c.next++
		dst = append(dst, float32(c.next))
	}
	return dst, nil
}

func (c *counting) Close() { c.closed.Store(true) }

func TestRecorder(t *testing.T) {
	for _, c := range []RecorderConfig{{SampleRate: 1}, {Channels: 33}, {BufferMs: -1}} {
		if _, err := OpenRecorder(c); err == nil {
			t.Errorf("%+v was accepted", c)
		}
	}
	// A second is 8000 samples, and 9000 come: the first 1000 are dropped.
	source := &counting{blocks: 9, size: 1000}
	r, err := openRecorder(RecorderConfig{SampleRate: 8000, BufferMs: 1}, func(string, int, int, int) (recordSession, error) { return source, nil })
	if err != nil {
		t.Fatal(err)
	}
	<-r.done
	if !source.closed.Load() {
		t.Error("the device stays open after it failed")
	}
	if r.Dropped() != 1000 {
		t.Errorf("%d samples dropped", r.Dropped())
	}
	want := float32(1000)
	b := make([]float32, 700)
	for {
		n, err := r.ReadFloat32s(b)
		for _, v := range b[:n] {
			want++
			if v != want {
				t.Fatalf("got %g, want %g", v, want)
			}
		}
		if err != nil {
			if !errors.Is(err, errUnplugged) || n != 0 {
				t.Errorf("%d samples and %v", n, err)
			}
			break
		}
	}
	if want != 9000 {
		t.Errorf("the last sample is %g", want)
	}
	for range 2 {
		if err := r.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	}
}

// TestRecordNative plays a tone into a silent output and records that. Name one
// and its monitor: AUDIO_TEST_SINK=x with "pactl load-module module-null-sink
// sink_name=x". It never opens a microphone.
func TestRecordNative(t *testing.T) {
	sink := os.Getenv("AUDIO_TEST_SINK")
	if sink == "" {
		t.Skip("AUDIO_TEST_SINK is not set")
	}
	t.Setenv("PULSE_SINK", sink)
	d := defaultDriver()
	if err := d.Open(48000, 1, 20); err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	d.SetSource(&tone{})
	if err := d.Start(); err != nil {
		t.Fatal(err)
	}
	r, err := OpenRecorder(RecorderConfig{SampleRate: 16000, Device: sink + ".monitor"})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var got []float32
	b := make([]float32, 4096)
	for end := time.Now().Add(4 * time.Second); len(got) < 32000 && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		n, err := r.ReadFloat32s(b)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, b[:n]...)
	}
	if len(got) < 32000 {
		t.Fatalf("only %d samples in 4 seconds", len(got))
	}
	got = got[16000:32000]
	var sum float64
	crossings := 0
	for i, v := range got {
		sum += float64(v) * float64(v)
		if i > 0 && got[i-1] < 0 && v >= 0 {
			crossings++
		}
	}
	if level := math.Sqrt(sum / 16000); math.Abs(level-.25/math.Sqrt2) > .01 || crossings < 438 || crossings > 442 {
		t.Errorf("a second of the recording has the level %.3f and %d waves, want 0.177 and 440", level, crossings)
	}
}

type tone struct{ n int }

func (s *tone) ReadFloat32s(p []float32) (int, error) {
	for i := range p {
		p[i] = float32(.25 * math.Sin(2*math.Pi*440*float64(s.n)/48000))
		s.n++
	}
	return len(p), nil
}
