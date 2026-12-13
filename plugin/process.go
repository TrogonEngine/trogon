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
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"github.com/trogonengine/core"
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
	ID      string
	Path    string // absolute executable path
	Args    []string
	Env     []string
	Stderr  *os.File
	Timeout time.Duration // per exchange, including startup and shutdown, default 2s
}

// Process implements core.Plugin. Keep the returned handle to make calls.
// The plugin provides a capability named after its ID.
type Process struct {
	core.BasePlugin
	cfg  Config
	gate chan struct{} // serializes lifecycle and request/reply pairs
	cmd  *exec.Cmd
	in   io.WriteCloser
	out  io.ReadCloser
	seq  uint32
}

var _ core.Plugin = (*Process)(nil)

// New validates the configuration. Only App.Start launches the program.
func New(cfg Config) (*Process, error) {
	if cfg.ID == "" || !filepath.IsAbs(cfg.Path) || cfg.Timeout < 0 {
		return nil, errors.New("plugin: need an ID, absolute executable path and non-negative timeout")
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
func (p *Process) Init(*core.App) error {
	p.gate <- struct{}{}
	defer func() { <-p.gate }()
	if p.cmd != nil {
		return errors.New("plugin: already running")
	}
	cmd := exec.Command(p.cfg.Path, p.cfg.Args...)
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
	_, err = p.exchange(context.Background(), hello, nil)
	return err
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
		return nil, ErrClosed
	}
	return p.exchange(ctx, operation, payload)
}

// Shutdown asks the child to exit and reaps it, including on timeout.
func (p *Process) Shutdown(*core.App) error {
	p.gate <- struct{}{}
	defer func() { <-p.gate }()
	if p.cmd == nil {
		return nil
	}
	_, err := p.exchange(context.Background(), shutdown, nil)
	return err
}

// The caller holds gate. Keep the deadline active through Wait in case a
// plugin acknowledges shutdown but never exits.
func (p *Process) exchange(parent context.Context, op uint32, payload []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(parent, p.cfg.Timeout)
	defer cancel()
	cmd, in, out := p.cmd, p.in, p.out
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		cmd.Process.Kill()
		in.Close()
		out.Close()
	})
	p.seq++
	result, err := roundTrip(in, out, p.seq, op, payload)
	if op == shutdown && err == nil {
		in.Close()
		err = cmd.Wait()
		p.cmd = nil
	}
	if !stop() {
		<-done
		err = ctx.Err()
	}
	if err != nil {
		if _, ok := err.(*RemoteError); !ok || op < FirstOperation {
			if p.cmd != nil {
				cmd.Process.Kill()
				cmd.Wait()
				p.cmd = nil
			}
		}
		return nil, fmt.Errorf("plugin %q operation %d: %w", p.cfg.ID, op, err)
	}
	return result, nil
}

func roundTrip(in io.Writer, out io.Reader, seq, op uint32, payload []byte) ([]byte, error) {
	var header [16]byte
	order := binary.LittleEndian
	copy(header[:], "TGP1")
	order.PutUint32(header[4:], seq)
	order.PutUint32(header[8:], op)
	order.PutUint32(header[12:], uint32(len(payload)))
	if _, err := in.Write(header[:]); err != nil {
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
