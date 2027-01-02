package gamepreview

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/internal/framepipe"
	"github.com/trogonengine/trogon/authoring/editor/preview/control"
	"github.com/trogonengine/trogon/authoring/editor/preview/gotool"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
)

// Drain even a noisy child without retaining unbounded logs.
type logBuffer struct {
	mu   sync.Mutex
	data []byte
	tee  io.Writer // also gets everything; nil for none
}

func newLog(open func() io.Writer) logBuffer {
	if open == nil {
		return logBuffer{}
	}
	return logBuffer{tee: open()}
}

func (b *logBuffer) Write(p []byte) (int, error) {
	if b.tee != nil {
		_, _ = b.tee.Write(p)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data = append(b.data, p[:min(len(p), 8192-len(b.data))]...)
	return len(p), nil
}

// forget leaves out of the message what is no reason for a later failure.
func (b *logBuffer) forget() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data = b.data[:0]
}

func (b *logBuffer) message(stage string, err error) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	text := strings.Join(strings.Fields(string(b.data)), " ")
	if text == "" {
		text = err.Error()
	}
	return fmt.Errorf("%s: %.512s", stage, text)
}

type game struct {
	hostPackages map[string]bool
	dependencies *dependencies
	dir          string
	cmd          *exec.Cmd
	in           io.WriteCloser
	out          io.ReadCloser
	seq          uint32
	slow         int // what the game was told last
	log          logBuffer
	stop         context.CancelFunc // ends frames; set when they begin
	recycle      chan *image.RGBA
	checkpoints  chan captureRequest // non-nil only for an opted-in game
}

func launch(ctx context.Context, cfg Config, size image.Point) (*game, *image.RGBA, Status, error) {
	var status Status
	if err := project.SyncComponents(cfg.Project); err != nil {
		return nil, nil, status, err
	}
	dir, err := os.MkdirTemp("", "trogon-game-*")
	if err != nil {
		return nil, nil, status, err
	}
	g := &game{dir: dir, log: newLog(cfg.GameLog), recycle: make(chan *image.RGBA, 1)}
	defer func() {
		if status.PID == 0 {
			g.close()
		}
	}()
	path := filepath.Join(dir, "game")
	if runtime.GOOS == "windows" {
		path += ".exe"
	}
	start := time.Now()
	stage := filepath.Join(dir, "snapshot.json")
	if cfg.Snapshot != nil {
		if err := os.WriteFile(stage, cfg.Snapshot, 0600); err != nil {
			return nil, nil, status, err
		}
	}
	args := []string{"build", "-buildvcs=false", "-mod=readonly", "-o", path}
	if flag, err := gotool.PGO(cfg.PGO); err != nil {
		return nil, nil, status, err
	} else if flag != "" {
		args = append(args, flag)
	}
	manifest, err := g.compile(ctx, cfg, func() error {
		build := exec.CommandContext(ctx, gotool.Path(), append(args, ".")...)
		build.Dir = cfg.Dir
		// A build that is stopped leaves its working files behind. Here they go
		// with the rest.
		build.Env = append(build.Environ(), "GOTMPDIR="+dir)
		output := newLog(cfg.BuildLog)
		build.Stderr = &output
		build.WaitDelay = time.Second
		if err := build.Run(); err != nil {
			return output.message("build failed", err)
		}
		return nil
	})
	if err != nil {
		return nil, nil, status, err
	}
	status.Build = time.Since(start)
	start = time.Now()
	cmd := exec.Command(path)
	if n := cfg.MaxMemoryBytes; n != 0 {
		cmd = exec.Command("/usr/bin/prlimit", fmt.Sprintf("--as=%d:%d", n, n), "--", path)
	}
	cmd.Dir = cfg.Project
	cmd.Env = append(cmd.Environ(), "TROGON_SCENE="+cfg.Scene,
		"TROGON_TRAIN_PGO="+cfg.TrainPGO, "TROGON_LIVE_FUNCTIONS="+cfg.LiveFunctions, "TROGON_LIVE_HOST_PACKAGES="+manifest)
	if tool := gotool.Path(); tool != "go" {
		cmd.Env = append(cmd.Env, "TROGON_GO="+tool)
	}
	if cfg.Snapshot != nil {
		cmd.Env = append(cmd.Env, "TROGON_SNAPSHOT="+stage)
	}
	cmd.Stderr = &g.log
	cmd.WaitDelay = time.Second
	if g.in, err = cmd.StdinPipe(); err != nil {
		return nil, nil, status, err
	}
	if g.out, err = cmd.StdoutPipe(); err != nil {
		g.in.Close()
		return nil, nil, status, err
	}
	if err = cmd.Start(); err != nil {
		return nil, nil, status, err
	}
	g.cmd = cmd
	// A game loads its level before the first request, and spends that one
	// compiling shaders and uploading materials. Stopping Play or a newer
	// save ends the wait at once.
	limited, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	var enabled bool
	err = g.exchange(limited, 0, func() error {
		var err error
		enabled, err = framepipe.Open(g.in, g.out)
		return err
	})
	if err != nil {
		g.close()
		return nil, nil, status, g.diagnostic("first frame failed", err)
	}
	if enabled {
		g.checkpoints = make(chan captureRequest)
	}
	if cfg.capture != nil {
		if !enabled {
			return nil, nil, status, errors.New("preview: new game did not opt into state transfer")
		}
		checkpoint, err := cfg.capture(limited)
		if err != nil {
			return nil, nil, status, fmt.Errorf("preview: capture state: %w", err)
		}
		// Limit the pause from restore through the first successful draw.
		handoff, stop := context.WithTimeout(limited, 10*time.Second)
		defer stop()
		limited = handoff
		if err := g.exchange(limited, 0, func() error { return framepipe.Restore(g.in, checkpoint) }); err != nil {
			return nil, nil, status, g.diagnostic("restore state failed", err)
		}
	}
	first, workers, err := g.request(limited, 0, size, nil, nil, framepipe.Command{})
	status.Workers = workers
	if err != nil {
		g.close()
		return nil, nil, status, g.diagnostic("first frame failed", err)
	}
	status.Startup = time.Since(start)
	status.PID = cmd.Process.Pid
	return g, first, status, nil
}

func (g *game) diagnostic(stage string, err error) error { return g.log.message(stage, err) }

// frame asks for the next picture for as long as ctx lasts. A game may load a
// level between two frames, or stand at a breakpoint.
func (g *game) frame(ctx context.Context, size image.Point, events []core.InputEvent, buf *image.RGBA, command framepipe.Command) (*image.RGBA, []control.Status, error) {
	img, workers, err := g.request(ctx, time.Second, size, events, buf, command)
	if err == nil {
		g.log.forget()
	}
	return img, workers, err
}

// ended reports whether the closed game ended by itself and in order, as after
// App.RequestQuit, when err was the answer to the last request.
func (g *game) ended(err error) bool {
	gone := errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.EPIPE)
	return gone && g.cmd.ProcessState != nil && g.cmd.ProcessState.ExitCode() == 0
}

// request ends the game when it does not answer within grace after ctx ended.
func (g *game) request(ctx context.Context, grace time.Duration, size image.Point, events []core.InputEvent, buf *image.RGBA, command framepipe.Command) (*image.RGBA, []control.Status, error) {
	g.seq++
	var img *image.RGBA
	var workers []control.Status
	err := g.exchange(ctx, grace, func() error {
		var err error
		img, workers, err = framepipe.Request(g.in, g.out, g.seq, size, events, buf, command)
		return err
	})
	return img, workers, err
}

func (g *game) exchange(ctx context.Context, grace time.Duration, call func() error) error {
	answered, ended := make(chan struct{}), make(chan bool)
	go func() {
		select {
		case <-answered:
			ended <- false
			return
		case <-ctx.Done():
		}
		timer := time.NewTimer(grace)
		defer timer.Stop()
		select {
		case <-answered:
			ended <- false
		case <-timer.C:
			g.cmd.Process.Kill()
			g.in.Close()
			g.out.Close()
			ended <- true
		}
	}()
	err := call()
	close(answered)
	if <-ended {
		return errors.New("frame timeout")
	}
	return err
}

// Closing stdin lets Run return through app.Shutdown before forced cleanup.
func (g *game) close() {
	if g.dir == "" {
		return
	}
	if g.cmd != nil {
		g.in.Close()
		timer := time.AfterFunc(time.Second, func() { g.cmd.Process.Kill() })
		g.cmd.Wait()
		timer.Stop()
	}
	os.RemoveAll(g.dir)
	g.dir = ""
}

// compile installs watches before the first build, including for missing
// embeds. During a normal edit the active watch set already covers the
// inputs, so go list and go build can run together. Join both even on error
// or cancellation before the temporary build directory can be removed.
func (g *game) compile(ctx context.Context, cfg Config, build func() error) (string, error) {
	var done chan error
	if cfg.watched != nil {
		done = make(chan error, 1)
		go func() { done <- build() }()
	}
	manifest, manifestErr := g.packageManifest(ctx, cfg)
	var err error
	if done != nil {
		err = <-done
	}
	// A newly discovered file could have changed between compilation and
	// subscription. Recheck with Go's build cache after the watch is live,
	// also when that file was missing during the speculative build.
	if done == nil || manifestErr == nil && ctx.Err() == nil && cfg.watched != g.dependencies {
		err = build()
	}
	if err != nil {
		return "", err
	}
	return manifest, manifestErr
}
