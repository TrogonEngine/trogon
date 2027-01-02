package plugin

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/internal/procmem"
)

// ErrMemoryLimit reports that a plugin exceeded its resident memory budget.
var ErrMemoryLimit = errors.New("plugin: resident memory budget exceeded")

// MemoryUsage contains the latest Linux RSS sample and high-water mark in
// bytes. These include shared pages and exclude descendants.
type MemoryUsage struct {
	ResidentBytes, PeakResidentBytes uint64
}

// Memory returns the most recent sample, including after failure. The second
// result is false until a sample is available. Restart resets the counters.
// Set Config.MaxResidentBytes to enable sampling.
func (p *Process) Memory() (MemoryUsage, bool) {
	w := &p.memory
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.usage, w.sampled
}

// The exchange gate can be held by blocked I/O. Sample and interrupt the
// child independently. Only the gate owner may reap it and release the watch.
type residentWatch struct {
	mu      sync.Mutex
	usage   MemoryUsage
	sampled bool
	failure error
	status  *os.File
	buf     []byte
	tasks   *core.TaskGroup
}

func (p *Process) watchResident() error {
	w := &p.memory
	cmd, in, out := p.cmd, p.in, p.out
	w.mu.Lock()
	w.usage, w.sampled, w.failure = MemoryUsage{}, false, nil
	w.mu.Unlock()
	f, err := os.Open("/proc/" + strconv.Itoa(cmd.Process.Pid) + "/status")
	if err != nil {
		return err
	}
	w.status, w.buf = f, make([]byte, 4096)
	w.tasks = core.NewTaskGroup(context.Background(), p.ID(), nil)
	return w.tasks.Go("resident", func(ctx context.Context) error {
		tick := time.NewTicker(25 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return nil
			case <-tick.C:
				if err := p.sampleResident(); err != nil {
					cmd.Process.Kill()
					if errors.Is(err, ErrMemoryLimit) {
						// Unblock a pending handshake or call even when the peer
						// is hung. A child that ended by itself may have left a
						// reply that is still to be read.
						in.Close()
						out.Close()
					}
					// A busy gate owner may already be joining this task.
					select {
					case <-ctx.Done():
					case p.gate <- struct{}{}:
						defer func() { <-p.gate }()
						p.finishReap(p.wait())
					}
					return nil
				}
			}
		}
	})
}

func (p *Process) sampleResident() error {
	w := &p.memory
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.failure != nil {
		return w.failure
	}
	rss, peak, ok := procmem.Read(w.status, w.buf)
	if !ok {
		w.failure = errors.New("plugin: child exited or resident counters unavailable")
		return w.failure
	}
	w.usage = MemoryUsage{uint64(rss), max(w.usage.PeakResidentBytes, uint64(peak))}
	w.sampled = true
	if w.usage.PeakResidentBytes > p.cfg.MaxResidentBytes {
		w.failure = fmt.Errorf("%w: %d bytes peak, %d allowed", ErrMemoryLimit, w.usage.PeakResidentBytes, p.cfg.MaxResidentBytes)
	}
	return w.failure
}

// reapDead cleans up after a child that ended between calls. A caller can also
// observe a final memory sample and request a restart before the idle reaper
// acquires the gate. Finish that failed child here too.
func (p *Process) reapDead() {
	if p.cmd == nil {
		// An idle monitor can reap its own child but cannot join itself.
		// Finish the group here before a restart or shutdown.
		p.memory.stopMonitor()
		return
	}
	p.memory.mu.Lock()
	failed := p.memory.status != nil && p.memory.failure != nil
	p.memory.mu.Unlock()
	select {
	case <-p.exit.done:
	default:
		if !failed {
			return
		}
		p.cmd.Process.Kill()
	}
	p.reap()
}

func (w *residentWatch) stopMonitor() error {
	if w.tasks == nil {
		return nil
	}
	err := w.tasks.Shutdown(0)
	w.tasks = nil
	return err
}

// Hold the exchange gate through Wait and join the monitor before releasing
// its status file. A failing monitor can still interrupt a blocked child.
func (p *Process) reap() error {
	err := p.wait()
	if fault := p.memory.stopMonitor(); fault != nil {
		err = errors.Join(err, fault)
	}
	return p.finishReap(err)
}

func (p *Process) finishReap(err error) error {
	p.cmd = nil
	p.pid.Store(0)
	w := &p.memory
	if w.status != nil {
		w.status.Close()
		w.status = nil
		if errors.Is(w.failure, ErrMemoryLimit) {
			err = w.failure
		}
	}
	return err
}
