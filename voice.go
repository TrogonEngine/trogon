package audio3d

import (
	"errors"
	"io"
	"sync"
)

// ErrSource indicates an invalid source, renderer or sample count.
var ErrSource = errors.New("audio3d: invalid source or renderer")

// Voice connects a mono Reader to one Renderer. One goroutine reads audio.
// Another may update the cue. No PCM is read on the control goroutine.
// A renderer may implement TailFrames() int to flush delayed samples at EOF.
type Voice struct {
	source           Reader
	renderer         Renderer
	channels         int
	mono             [512]float32
	mu               sync.Mutex
	pending, current Cue
	eof              bool
	tail             int
}

var _ Reader = (*Voice)(nil)

// NewVoice binds one mono source to a dedicated renderer. The channel count
// is fixed. Use the same sample rate for source, renderer and output.
func NewVoice(src Reader, r Renderer, c Cue) (*Voice, error) {
	if src == nil || r == nil || r.Channels() < 1 || r.Channels() > 32 {
		return nil, ErrSource
	}
	if !c.Valid() {
		return nil, ErrCue
	}
	return &Voice{source: src, renderer: r, channels: r.Channels(), pending: c, current: c}, nil
}

// SetCue publishes a new target. If an update overlaps a read, the audio
// goroutine uses the last complete cue and retries on the following block.
func (v *Voice) SetCue(c Cue) error {
	if !c.Valid() {
		return ErrCue
	}
	v.mu.Lock()
	v.pending = c
	v.mu.Unlock()
	return nil
}

// ReadFloat32s renders whole frames and returns the number of interleaved
// samples. The unused suffix is silent. Reads never wait for pose updates.
func (v *Voice) ReadFloat32s(dst []float32) (int, error) {
	if len(dst)%v.channels != 0 {
		return 0, ErrBuffer
	}
	clear(dst)
	if v.mu.TryLock() {
		v.current = v.pending
		v.mu.Unlock()
	}
	n := 0
	for n < len(dst) {
		count := min(len(v.mono), (len(dst)-n)/v.channels)
		samples, err := v.read(count)
		if samples < 0 || samples > count {
			return n, ErrSource
		}
		if samples > 0 {
			end := n + v.channels*samples
			if e := v.renderer.Mix(dst[n:end], v.mono[:samples], v.current); e != nil {
				return n, e
			}
			n = end
		}
		if err != nil {
			return n, err
		}
		if samples == 0 && !v.eof {
			return n, io.ErrNoProgress
		}
		if v.eof && v.tail == 0 {
			return n, io.EOF
		}
	}
	return n, nil
}

func (v *Voice) read(limit int) (int, error) {
	if v.eof {
		count := min(limit, v.tail)
		clear(v.mono[:count])
		v.tail -= count
		return count, nil
	}
	// Render one continuous ramp even when the source splits its reads.
	n := 0
	var err error
	for n < limit {
		var k int
		k, err = v.source.ReadFloat32s(v.mono[n:limit:limit])
		if k < 0 || k > limit-n {
			return n, ErrSource
		}
		n += k
		if err != nil {
			break
		}
		if k == 0 {
			return n, io.ErrNoProgress
		}
	}
	if errors.Is(err, io.EOF) {
		v.eof = true
		if r, ok := v.renderer.(interface{ TailFrames() int }); ok {
			v.tail = max(0, r.TailFrames())
		}
		return n, nil
	}
	return n, err
}
