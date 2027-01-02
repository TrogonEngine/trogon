// Package plugin hosts trusted executables as Trogon plugins. The process
// speaks the TGP1 request/reply protocol over stdin and stdout. Calls block,
// so run them in a host task or between frames, outside FixedUpdate.
package plugin

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// MaxPayload bounds each request and reply in bytes.
const MaxPayload = 1 << 20

const (
	hello uint32 = iota
	shutdown
	// FirstOperation is the first application-defined operation number.
	FirstOperation
)

var (
	// ErrClosed means the process has not started or has already stopped.
	ErrClosed = errors.New("plugin: process unavailable")
	// ErrProtocol indicates an invalid response or incompatible peer.
	ErrProtocol = errors.New("plugin: invalid TGP1 reply")
)

// RemoteError is a rejected request. The process can still handle more calls.
type RemoteError struct{ Message string }

func (e *RemoteError) Error() string { return "plugin: " + e.Message }

// Config describes a trusted program. The process runs with the user's OS
// permissions. Only the listed environment variables are forwarded, plus
// any required by the OS. Diagnostics go to Stderr or are discarded.
type Config struct {
	ID     string
	Path   string // absolute executable path
	Args   []string
	Env    []string
	Stderr *os.File
	// Optional lets the app start if this child fails to launch or
	// complete its handshake. Call reports ErrClosed and the cause until
	// a successful Restart. The capability still names this process handle.
	Optional bool
	// MaxMemoryBytes sets a hard per-process virtual address space ceiling
	// before exec on Linux (util-linux prlimit). Zero inherits the host limits.
	MaxMemoryBytes uint64
	// MaxResidentBytes enables a sampled Linux RSS budget. Zero disables
	// sampling. Transient overshoot is possible between checks.
	MaxResidentBytes uint64
	Timeout          time.Duration // per exchange, including startup and shutdown, default 2s
}

// Process implements core.Plugin. Keep the returned handle to make calls.
// The plugin provides a capability named after its ID.
type Process struct {
	core.BasePlugin
	cfg      Config
	gate     chan struct{} // serializes lifecycle and request/reply pairs
	cmd      *exec.Cmd
	exit     *exit // of cmd
	in       io.WriteCloser
	out      io.ReadCloser
	started  bool
	startErr error
	memory   residentWatch
	pid      atomic.Uint32 // sampled by the preview without blocking on the exchange gate
	seq      uint32
	packet   [1024]byte // short TGP1 requests, serialized by gate
}

var _ core.Plugin = (*Process)(nil)

// New validates the configuration. Only App.Start launches the program.
func New(cfg Config) (*Process, error) {
	if cfg.ID == "" || !filepath.IsAbs(cfg.Path) || cfg.Timeout < 0 {
		return nil, errors.New("plugin: need an ID, absolute executable path and non-negative timeout")
	}
	if cfg.MaxResidentBytes != 0 && runtime.GOOS != "linux" {
		return nil, errors.New("plugin: MaxResidentBytes requires Linux procfs")
	}
	if cfg.MaxMemoryBytes != 0 {
		if runtime.GOOS != "linux" || cfg.MaxMemoryBytes >= math.MaxInt64 {
			return nil, errors.New("plugin: MaxMemoryBytes requires Linux and a finite signed byte count")
		}
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 2 * time.Second
	}
	cfg.Args = slices.Clone(cfg.Args)
	cfg.Env = append([]string{}, cfg.Env...)
	return &Process{cfg: cfg, gate: make(chan struct{}, 1)}, nil
}

func (p *Process) ID() string                  { return p.cfg.ID }
func (p *Process) Provides() []core.Capability { return []core.Capability{core.Capability(p.cfg.ID)} }

// Init starts the child and checks protocol agreement before the app starts.
func (p *Process) Init(*core.App) error { return p.start(false) }

// Restart relaunches a failed child in place without rebuilding the app or
// replacing its capability. Call between frames. Service state starts empty.
func (p *Process) Restart() error { return p.start(true) }

func (p *Process) start(retry bool) error {
	p.gate <- struct{}{}
	defer func() { <-p.gate }()
	p.reapDead()
	if p.cmd != nil {
		return errors.New("plugin: already running")
	}
	if retry && !p.started {
		return ErrClosed
	}
	p.startErr = p.launch()
	if p.startErr == nil || (!retry && p.cfg.Optional) {
		p.started = true
		return nil
	}
	return p.startErr
}

// launch holds the exchange gate through the handshake. Failure always
// leaves the handle without a running child, including on budget errors.
func (p *Process) launch() error {
	cmd := exec.Command(p.cfg.Path, p.cfg.Args...)
	if limit := p.cfg.MaxMemoryBytes; limit != 0 {
		// Apply both limits before any child code (including constructors)
		// runs. Never fall back to an unlimited launch.
		args := []string{fmt.Sprintf("--as=%d:%d", limit, limit), "--", p.cfg.Path}
		cmd = exec.Command("/usr/bin/prlimit", append(args, p.cfg.Args...)...)
	}
	cmd.Env = p.cfg.Env
	if p.cfg.Stderr != nil {
		cmd.Stderr = p.cfg.Stderr
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	p.cmd, p.in, p.out, p.seq = cmd, in, out, 0
	p.pid.Store(uint32(cmd.Process.Pid))
	e := &exit{done: make(chan struct{}), tasks: core.NewTaskGroup(context.Background(), p.ID(), nil)}
	if err := e.tasks.Go("exit", func(context.Context) error { p.await(cmd.Process, e); return nil }); err != nil {
		cmd.Process.Kill()
		p.cmd = nil
		p.pid.Store(0)
		return errors.Join(err, cmd.Wait())
	}
	p.exit = e
	if p.cfg.MaxResidentBytes != 0 {
		if err := p.watchResident(); err != nil {
			cmd.Process.Kill()
			p.reap()
			return fmt.Errorf("plugin %q memory monitor: %w", p.cfg.ID, err)
		}
	}
	_, err = p.exchange(context.Background(), hello, nil)
	if err != nil && p.cfg.MaxMemoryBytes != 0 {
		return fmt.Errorf("plugin %q startup with %d-byte address space limit: %w", p.cfg.ID, p.cfg.MaxMemoryBytes, err)
	}
	return err
}

// exit is how a child ended. err is set once done is closed.
type exit struct {
	done  chan struct{}
	err   error
	tasks *core.TaskGroup
	// Accessed only under gate. The first interruption ends this child's life,
	// so every reset follows a successful Stop on the preceding exchange.
	timer     *time.Timer
	interrupt func()
	stopped   chan struct{}
}

// await notices the end of a child also between calls. It leaves the pipes to
// the owner of the gate, as the last reply may still be in one.
func (p *Process) await(child *os.Process, e *exit) {
	state, err := child.Wait()
	if err == nil && !state.Success() {
		err = &exec.ExitError{ProcessState: state}
	}
	e.err = err
	close(e.done)
	p.pid.CompareAndSwap(uint32(child.Pid), 0)
}

// wait waits for the end of the child. The caller holds gate.
func (p *Process) wait() error {
	<-p.exit.done
	p.in.Close()
	p.out.Close()
	return errors.Join(p.exit.err, p.exit.tasks.Shutdown(0))
}

// Call sends an application-defined operation and returns a newly allocated
// response. Concurrent callers queue. Cancellation before transmission leaves
// the child running. Once an exchange begins, cancellation, malformed output
// or broken I/O ends the session so late replies cannot reach another caller.
func (p *Process) Call(ctx context.Context, operation uint32, payload []byte) ([]byte, error) {
	if operation < FirstOperation || len(payload) > MaxPayload {
		return nil, errors.New("plugin: reserved operation or oversized request")
	}
	select {
	case p.gate <- struct{}{}:
		defer func() { <-p.gate }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p.cmd == nil {
		if p.startErr != nil {
			return nil, fmt.Errorf("plugin %q: %w: %w", p.cfg.ID, ErrClosed, p.startErr)
		}
		if errors.Is(p.memory.failure, ErrMemoryLimit) {
			return nil, fmt.Errorf("plugin %q: %w: %w", p.cfg.ID, ErrClosed, p.memory.failure)
		}
		return nil, ErrClosed
	}
	return p.exchange(ctx, operation, payload)
}

// Shutdown asks the child to exit and reaps it, including on timeout.
func (p *Process) Shutdown(*core.App) error {
	p.gate <- struct{}{}
	defer func() { <-p.gate }()
	p.started = false
	p.reapDead()
	if p.cmd == nil {
		return nil
	}
	_, err := p.exchange(context.Background(), shutdown, nil)
	return err
}

// The caller holds gate. Keep the deadline active through Wait in case a
// plugin acknowledges shutdown but never exits.
func (p *Process) exchange(parent context.Context, op uint32, payload []byte) ([]byte, error) {
	cmd, in, out, e := p.cmd, p.in, p.out, p.exit
	if e.timer == nil {
		// A caller cancellation can race the per-exchange deadline.
		// Either one interrupts only this generation of the child.
		e.stopped = make(chan struct{})
		e.interrupt = sync.OnceFunc(func() {
			defer close(e.stopped)
			cmd.Process.Kill()
			in.Close()
			out.Close()
		})
		e.timer = time.AfterFunc(p.cfg.Timeout, e.interrupt)
	} else {
		e.timer.Reset(p.cfg.Timeout)
	}
	var detach func() bool
	if parent.Done() != nil {
		detach = context.AfterFunc(parent, e.interrupt)
	}
	p.seq++
	result, err := p.roundTrip(in, out, p.seq, op, payload)
	if p.cfg.MaxResidentBytes != 0 && op != shutdown {
		if fault := p.sampleResident(); fault != nil && (err == nil || errors.Is(fault, ErrMemoryLimit)) {
			err = fault
		}
	}
	if op == shutdown && err == nil {
		in.Close()
		err = p.reap()
	}
	timedOut := !e.timer.Stop()
	cancelled := detach != nil && !detach()
	if timedOut || cancelled {
		<-e.stopped
		err = parent.Err()
		if err == nil {
			err = context.DeadlineExceeded
		}
	}
	if err != nil {
		if _, ok := err.(*RemoteError); !ok || op < FirstOperation {
			if p.cmd != nil {
				cmd.Process.Kill()
				if cause := p.reap(); errors.Is(cause, ErrMemoryLimit) {
					err = cause
				}
			}
		}
		return nil, fmt.Errorf("plugin %q operation %d: %w", p.cfg.ID, op, err)
	}
	return result, nil
}

func (p *Process) roundTrip(in io.Writer, out io.Reader, seq, op uint32, payload []byte) ([]byte, error) {
	header := p.packet[:16]
	order := binary.LittleEndian
	copy(header[:], "TGP1")
	order.PutUint32(header[4:], seq)
	order.PutUint32(header[8:], op)
	order.PutUint32(header[12:], uint32(len(payload)))
	// Most gameplay states fit in one pipe write. Stream large messages
	// directly to avoid a second payload-sized allocation and copy.
	request := header
	if len(payload) <= cap(request)-len(request) {
		request = append(request, payload...)
		payload = nil
	}
	if _, err := in.Write(request); err != nil {
		return nil, err
	}
	if len(payload) > 0 {
		if _, err := in.Write(payload); err != nil {
			return nil, err
		}
	}
	if _, err := io.ReadFull(out, header[:]); err != nil {
		return nil, err
	}
	status, n := order.Uint32(header[8:]), order.Uint32(header[12:])
	if string(header[:4]) != "TGP1" || order.Uint32(header[4:]) != seq || status > 1 || n > MaxPayload || (op < FirstOperation && status == 0 && n != 0) {
		return nil, ErrProtocol
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(out, body); err != nil {
		return nil, err
	}
	if status == 1 {
		return nil, &RemoteError{Message: string(body)}
	}
	return body, nil
}
