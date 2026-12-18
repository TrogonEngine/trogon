package plugin

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"time"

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
	mu         sync.Mutex
	usage      MemoryUsage
	sampled    bool
	failure    error
	status     *os.File
	buf        []byte
	stop, done chan struct{}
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
	w.stop, w.done = make(chan struct{}), make(chan struct{})
	go func() {
		tick := time.NewTicker(25 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-w.stop:
				close(w.done)
				return
			case <-tick.C:
				if p.sampleResident() != nil {
					// Unblock a pending handshake or call even when the peer is hung.
					cmd.Process.Kill()
					in.Close()
					out.Close()
					// The gate holder may already be waiting for this monitor to stop.
					close(w.done)
					p.reapIdle(cmd)
					return
				}
			}
		}
	}()
	return nil
}

func (p *Process) reapIdle(cmd *exec.Cmd) {
	p.gate <- struct{}{}
	defer func() { <-p.gate }()
	if p.cmd == cmd {
		p.reap()
	}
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

// A caller can observe a final memory sample and request a restart before
// the idle reaper acquires the gate. Finish that failed child here.
func (p *Process) reapFailedWatch() {
	if p.cmd == nil || p.memory.status == nil {
		return
	}
	p.memory.mu.Lock()
	failed := p.memory.failure != nil
	p.memory.mu.Unlock()
	if failed {
		p.cmd.Process.Kill()
		p.reap()
	}
}

// reap runs under the exchange gate. The monitor signals done before
// attempting to take the gate and never touches this watch afterwards.
func (p *Process) reap() error {
	err := p.cmd.Wait()
	p.cmd = nil
	p.pid.Store(0)
	w := &p.memory
	if w.status != nil {
		close(w.stop)
		<-w.done
		w.status.Close()
		w.status = nil
		if errors.Is(w.failure, ErrMemoryLimit) {
			err = w.failure
		}
	}
	return err
}
