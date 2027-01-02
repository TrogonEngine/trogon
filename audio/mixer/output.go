package mixer

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	a "github.com/trogonengine/trogon/foundation/core/contracts/audio"
)

// Output runs on a service task. Failed probes leave the mixer advancing
// at its normal rate. Closing the device fences all prior callbacks.
type Output struct {
	Mixer     *Mixer
	Device    a.Device
	lifecycle atomic.Uint64
	seen      uint64
	online    bool
	retry     time.Time
	silence   []float32
	last      time.Time
	fraction  int64
	silent    atomic.Uint64
	rendered  atomic.Uint64
	starts    atomic.Uint64
	failures  atomic.Uint64
	losses    atomic.Uint64
	rate      atomic.Int64 // wanted device rate, zero for the mixer's own
}

// OutputStats counts frames handed to the device separately from frames
// mixed in its absence. A callback cannot confirm actual speaker playback.
type OutputStats struct {
	DeviceFrames, SilentFrames    uint64
	Starts, StartFailures, Losses uint64
}

func (o *Output) Stats() OutputStats {
	return OutputStats{
		DeviceFrames: o.rendered.Load(), SilentFrames: o.silent.Load(),
		Starts: o.starts.Load(), StartFailures: o.failures.Load(), Losses: o.losses.Load(),
	}
}

// SetSuspended runs on the app thread. The low bit records the requested
// state. Count transitions too so a quick suspend/resume between two polls
// still invalidates the old stream. Only the service task touches Device.
func (o *Output) SetSuspended(suspended bool) {
	if (o.lifecycle.Load()&1 != 0) != suspended {
		o.lifecycle.Add(1)
	}
}

// SetRate asks for another device rate. The service task closes the device,
// moves the mixer and starts again; playback resumes where it was. It may be
// called from any goroutine.
func (o *Output) SetRate(rate int) error {
	if rate < 8000 || rate > 384000 {
		return fmt.Errorf("mixer: invalid rate %d", rate)
	}
	o.rate.Store(int64(rate))
	return nil
}

func (o *Output) Run(ctx context.Context) error {
	t := time.NewTicker(10 * time.Millisecond)
	defer t.Stop()
	defer o.close()
	if ctx.Err() == nil {
		o.last = time.Time{}
		o.poll(time.Now())
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			o.poll(time.Now())
		}
	}
}
func (o *Output) close() {
	if o.online {
		_ = o.Device.Close()
		o.online = false
	}
}
func (o *Output) poll(now time.Time) {
	last := o.last
	o.last = now
	state := o.lifecycle.Load()
	if state != o.seen {
		o.close()
		o.retry = time.Time{}
		o.seen = state
		// Never catch up time spent asleep, including a suspend/resume pair
		// that fell between two polls.
		last = now
		o.fraction = 0
	}
	if state&1 != 0 {
		return
	}
	if rate := int(o.rate.Load()); rate != 0 && rate != o.Mixer.format.Rate {
		if o.online {
			o.close()
		} else if !last.IsZero() {
			o.advance(now.Sub(last))
		}
		last = now
		// SetRate checked the rate, so this cannot fail.
		_ = o.Mixer.SetRate(rate)
		o.silence, o.fraction, o.retry = nil, 0, now
	}
	if o.online {
		if !o.Device.Lost() {
			return
		}
		o.losses.Add(1)
		o.close()
		o.retry = now
	}
	// Finish the silent interval before a new callback can take ownership.
	if !last.IsZero() {
		o.advance(now.Sub(last))
	}
	if o.Device != nil && !now.Before(o.retry) {
		o.retry = now.Add(500 * time.Millisecond)
		if o.Device.Start(o.Mixer.format, o.render) == nil {
			o.online = true
			o.starts.Add(1)
			return
		}
		o.failures.Add(1)
	}
}

func (o *Output) render(dst []float32) {
	o.Mixer.Render(dst)
	o.rendered.Add(uint64(len(dst) / o.Mixer.format.Channels))
}

// A delayed ticker may drop notifications. Carry the fractional sample
// between calls and split long gaps into bounded mixer buffers.
func (o *Output) advance(dt time.Duration) {
	if dt <= 0 {
		return
	}
	f := o.Mixer.format
	rate := int64(f.Rate)
	part := int64(dt%time.Second)*rate + o.fraction
	frames := int64(dt/time.Second)*rate + part/int64(time.Second)
	o.fraction = part % int64(time.Second)
	if o.silence == nil {
		o.silence = make([]float32, (f.Rate+99)/100*f.Channels)
	}
	for left := frames; left > 0; {
		n := min(left, int64(len(o.silence)/f.Channels))
		o.Mixer.Render(o.silence[:int(n)*f.Channels])
		left -= n
	}
	o.silent.Add(uint64(frames))
}
