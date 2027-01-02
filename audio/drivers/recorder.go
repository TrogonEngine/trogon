// Copyright 2026 The gogpu Authors
// SPDX-License-Identifier: MIT

package audio

import (
	"errors"
	"sync"
	"time"
)

// ErrNoRecorder means that this package cannot record on this system. It
// records on Linux, through PulseAudio or PipeWire.
var ErrNoRecorder = errors.New("audio: recording is not supported on this system")

// RecorderConfig describes a [Recorder].
type RecorderConfig struct {
	SampleRate int // 48000 when 0
	Channels   int // 1 when 0
	// BufferMs is how much sound comes at a time, 10 when 0.
	BufferMs int
	// Device is the server's name of the microphone. When it is empty, the
	// player's choice in the system's settings is used.
	Device string
}

// Recorder records from a microphone. Its methods may be called from any
// goroutine. Record only while the player knows of it.
type Recorder struct {
	session recordSession
	stop    chan struct{}
	done    chan struct{}
	once    sync.Once

	mu      sync.Mutex
	ring    []float32 // one second
	first   int
	size    int
	dropped uint64
	err     error
}

type recordSession interface {
	Read(dst []float32) ([]float32, error)
	Close()
}

// OpenRecorder starts to record.
func OpenRecorder(config RecorderConfig) (*Recorder, error) {
	return openRecorder(config, openRecordSession)
}

func openRecorder(c RecorderConfig, open func(device string, rate, channels, fragment int) (recordSession, error)) (*Recorder, error) {
	if c.SampleRate == 0 {
		c.SampleRate = 48000
	}
	if c.Channels == 0 {
		c.Channels = 1
	}
	if c.BufferMs == 0 {
		c.BufferMs = 10
	}
	if c.SampleRate < 8000 || c.SampleRate > 384000 || c.Channels < 1 || c.Channels > 32 || c.BufferMs < 1 || c.BufferMs > 1000 {
		return nil, errors.New("audio: invalid recording format or buffer size")
	}
	frames := (c.SampleRate*c.BufferMs + 999) / 1000
	session, err := open(c.Device, c.SampleRate, c.Channels, frames*c.Channels*4)
	if err != nil {
		return nil, err
	}
	r := &Recorder{
		session: session, stop: make(chan struct{}), done: make(chan struct{}),
		ring: make([]float32, c.SampleRate*c.Channels),
	}
	interval := time.Duration(c.BufferMs) * time.Millisecond / 2
	go r.run(min(max(interval, time.Millisecond), 10*time.Millisecond), c.Channels)
	return r, nil
}

func (r *Recorder) run(interval time.Duration, channels int) {
	defer close(r.done)
	defer r.session.Close()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var block []float32
	for {
		var err error
		block, err = r.session.Read(block[:0])
		r.push(block[:len(block)/channels*channels])
		if err != nil {
			r.mu.Lock()
			r.err = err
			r.mu.Unlock()
			return
		}
		select {
		case <-r.stop:
			return
		case <-ticker.C:
		}
	}
}

func (r *Recorder) push(b []float32) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if over := len(b) - len(r.ring); over > 0 {
		r.dropped += uint64(over)
		b = b[over:]
	}
	if over := r.size + len(b) - len(r.ring); over > 0 { // the oldest go
		r.first = (r.first + over) % len(r.ring)
		r.size -= over
		r.dropped += uint64(over)
	}
	at := (r.first + r.size) % len(r.ring)
	n := copy(r.ring[at:], b)
	copy(r.ring, b[n:])
	r.size += len(b)
}

// ReadFloat32s takes up to len(p) recorded samples, interleaved, and returns how
// many there were. It does not wait. The recorder keeps the last second.
// After the microphone is lost, it returns the rest and then an error.
func (r *Recorder) ReadFloat32s(p []float32) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := min(len(p), r.size)
	m := copy(p[:n], r.ring[r.first:])
	copy(p[m:n], r.ring)
	r.first = (r.first + n) % len(r.ring)
	r.size -= n
	if n == 0 {
		return 0, r.err
	}
	return n, nil
}

// Dropped returns how many samples nobody took in time.
func (r *Recorder) Dropped() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.dropped
}

// Close stops recording and releases the microphone.
func (r *Recorder) Close() error {
	r.once.Do(func() { close(r.stop) })
	<-r.done
	return nil
}
