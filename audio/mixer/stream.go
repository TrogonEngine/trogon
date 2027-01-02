package mixer

import (
	"context"
	"fmt"
	"io"
	"sync/atomic"
	"time"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// Decode fills whole interleaved frames and returns the number of samples.
// It runs on the producer task, never the device callback.
type Decode func(context.Context, []float32) (int, error)

// Stream has a single producer and a single playback cursor. The last 5 ms
// of buffered data are faded when the decoder falls behind. On starvation
// the cursor waits at the first unavailable frame, without replaying old PCM.
type Stream struct {
	format            a.Format
	data              []float32
	ready             chan struct{}
	started, done     atomic.Bool
	read, write, gaps atomic.Uint64
	phase             float64
	gain              float32
	empty             bool

	// The consumer's copy of the cursors, loaded once per render block.
	cursor, end uint64
	ended       bool
}

func NewStream(f a.Format) (*Stream, error) {
	if f.Channels < 1 || f.Channels > 2 || f.Rate < 8000 || f.Rate > 384000 {
		return nil, fmt.Errorf("invalid stream format")
	}
	return &Stream{format: f, data: make([]float32, 3*f.Rate*f.Channels), ready: make(chan struct{})}, nil
}

// Ready closes at two seconds of read-ahead, or when a short stream ends.
func (s *Stream) Ready() <-chan struct{} { return s.ready }
func (s *Stream) Starvations() uint64    { return s.gaps.Load() }

// ConsumedFrames counts source frames taken by the mixer, including loop
// repetitions. Read-ahead, resampling and starvation silence do not inflate it.
// A silent fallback clock can also advance it without a device.
func (s *Stream) ConsumedFrames() uint64 { return s.read.Load() }

func (s *Stream) Run(ctx context.Context, decode Decode) error {
	if !s.started.CompareAndSwap(false, true) {
		return fmt.Errorf("stream already started")
	}
	primed := false
	defer func() {
		s.done.Store(true)
		if !primed {
			close(s.ready)
		}
	}()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	channels := s.format.Channels
	capacity := uint64(len(s.data) / channels)
	for ctx.Err() == nil {
		w, r := s.write.Load(), s.read.Load()
		if !primed && w-r >= uint64(s.format.Rate*2) {
			close(s.ready)
			primed = true
		}
		free := capacity - (w - r)
		if free == 0 {
			select {
			case <-ctx.Done():
				return nil
			case <-ticker.C:
			}
			continue
		}
		start := w % capacity
		end := start + min(free, capacity-start, 2048)
		dst := s.data[int(start)*channels : int(end)*channels : int(end)*channels]
		n, err := decode(ctx, dst)
		if n < 0 || n > len(dst) || n%channels != 0 {
			return fmt.Errorf("invalid decoded sample count %d", n)
		}
		if n > 0 {
			s.write.Store(w + uint64(n/channels))
		}
		if err == io.EOF || ctx.Err() != nil {
			return nil
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrNoProgress
		}
	}
	return nil
}

func (s *Stream) Next(rate int) (float32, float32, bool) {
	s.begin()
	l, r, done := s.next(rate, nil)
	s.commit()
	return l, r, done
}

// begin loads the shared cursors for a block of reads, and commit publishes
// the consumer's position after it. The producer's own end is read before
// its write cursor, so a finished stream has published every frame.
func (s *Stream) begin() {
	s.cursor = s.read.Load()
	s.ended = s.done.Load()
	s.end = s.write.Load()
}
func (s *Stream) commit() { s.read.Store(s.cursor) }

// Attribute a new gap to the consuming mixer once, even when the stream
// ends or its voice is replaced before the end of the render block. Call
// it between begin and commit.
func (s *Stream) next(rate int, mixerGaps *atomic.Uint64) (float32, float32, bool) {
	r := s.cursor
	done := s.ended
	available := s.end - r
	if available == 0 {
		if !done && !s.empty {
			s.gaps.Add(1)
			if mixerGaps != nil {
				mixerGaps.Add(1)
			}
		}
		s.empty = true
		s.gain = 0
		s.phase = 0
		return 0, 0, done
	}
	s.empty = false
	n := s.format.Channels
	capFrames := uint64(len(s.data) / n)
	i := r % capFrames
	j := i
	if available > 1 {
		if j++; j == capFrames {
			j = 0
		}
	}
	x, y, t := s.data[int(i)*n:][:n], s.data[int(j)*n:][:n], float32(s.phase)
	s.gain = min(1, s.gain+200/float32(rate), (float32(available)-float32(s.phase))*200/float32(s.format.Rate))
	l, h := x[0]+(y[0]-x[0])*t, x[n-1]+(y[n-1]-x[n-1])*t
	l *= s.gain
	h *= s.gain
	s.phase += float64(s.format.Rate) / float64(rate)
	step := uint64(s.phase)
	s.phase -= float64(step)
	s.cursor = r + min(step, available)
	return l, h, false
}

// fill is next for a whole run of frames at one rate. It returns how many
// it read before the end of the stream.
func (s *Stream) fill(l, r []float32, rate int, mixerGaps *atomic.Uint64) int {
	if len(l) == 0 {
		return 0
	}
	r = r[:len(l)]
	// The block's end is fixed. Once plenty reaches the fade, only the
	// fade and any trailing silence remain.
	for j := s.plenty(l, r, rate); j < len(l); j++ {
		var done bool
		if l[j], r[j], done = s.next(rate, mixerGaps); done {
			return j
		}
		if s.empty {
			// next already counted the gap and wrote its first silent frame.
			clear(l[j+1:])
			clear(r[j+1:])
			break
		}
	}
	return len(l)
}

// plenty reads frames for as long as the buffer holds more than the fade
// before a starvation, which then cannot lower the gain. That leaves neither
// a division nor a modulo for each frame.
func (s *Stream) plenty(l, r []float32, rate int) int {
	fade := uint64(s.format.Rate/200) + 3
	if rate < 1 || s.end-s.cursor < fade {
		return 0
	}
	s.empty = false
	n := s.format.Channels
	capFrames := uint64(len(s.data) / n)
	i := s.cursor % capFrames
	data, cursor, phase, gain := s.data, s.cursor, s.phase, s.gain
	rise, pace := 200/float32(rate), float64(s.format.Rate)/float64(rate)
	r = r[:len(l)]
	k := 0
	for ; k < len(l) && s.end-cursor >= fade; k++ {
		j := i + 1
		if j == capFrames {
			j = 0
		}
		t := float32(phase)
		gain = min(1, gain+rise)
		x, y := data[int(i)*n], data[int(j)*n]
		v := x + (y-x)*t
		v *= gain
		l[k] = v
		if n == 2 {
			x, y = data[int(i)*2+1], data[int(j)*2+1]
			v = x + (y-x)*t
			v *= gain
		}
		r[k] = v
		phase += pace
		step := uint64(phase)
		phase -= float64(step)
		step = min(step, s.end-cursor)
		cursor += step
		if i += step; i >= capFrames {
			i %= capFrames
		}
	}
	s.cursor, s.phase, s.gain = cursor, phase, gain
	return k
}
