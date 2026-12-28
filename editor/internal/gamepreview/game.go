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
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/editor/internal/framepipe"
	"github.com/trogonengine/trogon/editor/preview/control"
)

// Drain even a noisy child without retaining unbounded logs.
type logBuffer struct {
	data []byte
	tee  io.Writer // also gets everything; nil for none
}

func (b *logBuffer) Write(p []byte) (int, error) {
	if b.tee != nil {
		_, _ = b.tee.Write(p)
	}
	b.data = append(b.data, p[:min(len(p), 8192-len(b.data))]...)
	return len(p), nil
}
func (b *logBuffer) message(stage string, err error) error {
	text := strings.Join(strings.Fields(string(b.data)), " ")
	if text == "" {
		text = err.Error()
	}
	return fmt.Errorf("%s: %.512s", stage, text)
}

type game struct {
	dir     string
	cmd     *exec.Cmd
	in      io.WriteCloser
	out     io.ReadCloser
	seq     uint32
	slow    int // what the game was told last
	log     logBuffer
	stop    chan struct{}
	recycle chan *image.RGBA
}

func launch(ctx context.Context, cfg Config, size image.Point) (*game, *image.RGBA, Status, error) {
	var status Status
	dir, err := os.MkdirTemp("", "trogon-game-*")
	if err != nil {
		return nil, nil, status, err
	}
	g := &game{dir: dir, log: logBuffer{tee: cfg.GameLog}, stop: make(chan struct{}), recycle: make(chan *image.RGBA, 1)}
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
	build := exec.CommandContext(ctx, "go", "build", "-buildvcs=false", "-mod=readonly", "-o", path, ".")
	build.Dir = cfg.Dir
	// A build that is stopped leaves its working files behind. Here they go
	// with the rest.
	build.Env = append(build.Environ(), "GOTMPDIR="+dir)
	output := logBuffer{tee: cfg.BuildLog}
	build.Stderr = &output
	build.WaitDelay = time.Second
	if err := build.Run(); err != nil {
		return nil, nil, status, output.message("build failed", err)
	}
	status.Build = time.Since(start)
	start = time.Now()
	cmd := exec.Command(path)
	if n := cfg.MaxMemoryBytes; n != 0 {
		cmd = exec.Command("/usr/bin/prlimit", fmt.Sprintf("--as=%d:%d", n, n), "--", path)
	}
	cmd.Dir = cfg.Project
	cmd.Env = append(cmd.Environ(), "TROGON_SCENE="+cfg.Scene)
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
	// A scene can spend its first request compiling shaders and uploading
	// materials. Cancelling Play must interrupt that request immediately.
	cancelFirst := context.AfterFunc(ctx, func() { cmd.Process.Kill() })
	startup := 3 * time.Second
	if cfg.Snapshot != nil {
		startup = 5 * time.Minute
	}
	first, workers, err := g.request(size, nil, nil, framepipe.Command{}, startup)
	cancelFirst()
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

func (g *game) frame(size image.Point, events []core.InputEvent, buf *image.RGBA, command framepipe.Command) (*image.RGBA, []control.Status, error) {
	return g.request(size, events, buf, command, 3*time.Second)
}

func (g *game) request(size image.Point, events []core.InputEvent, buf *image.RGBA, command framepipe.Command, timeout time.Duration) (*image.RGBA, []control.Status, error) {
	g.seq++
	done := make(chan struct{})
	timer := time.AfterFunc(timeout, func() {
		defer close(done)
		g.cmd.Process.Kill()
		g.in.Close()
		g.out.Close()
	})
	img, workers, err := framepipe.Request(g.in, g.out, g.seq, size, events, buf, command)
	if !timer.Stop() {
		<-done
		return nil, nil, errors.New("frame timeout")
	}
	return img, workers, err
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
