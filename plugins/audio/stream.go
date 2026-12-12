package audio

import (
	"context"
	"fmt"
	"io"
	"sync/atomic"
	"time"

	a "github.com/trogonengine/trogon/contracts/audio"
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
	return s.next(rate, nil)
}

// Attribute a new gap to the consuming mixer once, even when the stream
// ends or its voice is replaced before the end of the render block.
func (s *Stream) next(rate int, mixerGaps *atomic.Uint64) (float32, float32, bool) {
	r := s.read.Load()
	done := s.done.Load()
	available := s.write.Load() - r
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
	i := int(r%capFrames) * n
	j := int((r+min(1, available-1))%capFrames) * n
	sample := func(ch int) float32 {
		x, y := s.data[i+ch], s.data[j+ch]
		return x + (y-x)*float32(s.phase)
	}
	s.gain = min(1, s.gain+200/float32(rate), (float32(available)-float32(s.phase))*200/float32(s.format.Rate))
	l, h := sample(0)*s.gain, sample(n-1)*s.gain
	s.phase += float64(s.format.Rate) / float64(rate)
	step := uint64(s.phase)
	s.phase -= float64(step)
	s.read.Store(r + min(step, available))
	return l, h, false
}
