package link

import (
	"archive/zip"
	"bufio"
	"bytes"
	"cmp"
	"context"
	"embed"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
)

//go:embed blender/*.py blender/trogon_link/*.py
var scripts embed.FS

const mark = "\x1etrogon "

// Blender converts models with Blender, 4.2 or later. It keeps one Blender
// running in the background, so only the first conversion waits for it to
// start. Files never run their own scripts, and the user's add-ons and
// settings play no part.
type Blender struct {
	// Path is the program; empty is "blender".
	Path string

	proc *worker
}

// Name implements [Tool].
func (*Blender) Name() string { return "blender" }

// Extensions implements [Tool].
func (*Blender) Extensions() []string {
	return []string{".blend", ".fbx", ".obj", ".stl", ".ply", ".usd", ".usda", ".usdc", ".usdz"}
}

// Output implements [Tool].
func (*Blender) Output() string { return ".glb" }

type reply struct {
	Ready    string   `json:"ready"`
	Error    string   `json:"error"`
	Warnings []string `json:"warnings"`
	Deps     []string `json:"deps"`
}

// Convert implements [Tool].
func (b *Blender) Convert(ctx context.Context, in, out string) (Report, error) {
	if b.proc == nil {
		p, err := startWorker(ctx, cmp.Or(b.Path, "blender"))
		if err != nil {
			return Report{}, err
		}
		b.proc = p
	}
	req, err := json.Marshal(map[string]string{"in": in, "out": out})
	if err != nil {
		return Report{}, err
	}
	r, err := b.proc.ask(ctx, req)
	if err != nil {
		return Report{}, errors.Join(err, b.Close()) // the next one starts afresh
	}
	if r.Error != "" {
		return Report{}, fmt.Errorf("blender: %s", r.Error)
	}
	return Report{Deps: r.Deps, Warnings: r.Warnings}, nil
}

// Close implements [Tool].
func (b *Blender) Close() error {
	if b.proc == nil {
		return nil
	}
	p := b.proc
	b.proc = nil
	return p.stop()
}

// worker is a Blender process running blender/worker.py.
type worker struct {
	dir     string
	cmd     *exec.Cmd
	in      io.WriteCloser
	replies chan reply // closed when the process ends
	tail    tail
}

func startWorker(ctx context.Context, program string) (_ *worker, err error) {
	w := &worker{replies: make(chan reply, 1)}
	if w.dir, err = os.MkdirTemp("", "trogon-link-"); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(w.dir)
		}
	}()
	tree, err := fs.Sub(scripts, "blender")
	if err != nil {
		return nil, err
	}
	if err := os.CopyFS(w.dir, tree); err != nil {
		return nil, err
	}
	w.cmd = exec.Command(program, "--background", "--factory-startup", "--disable-autoexec",
		"--python-exit-code", "1", "--python", filepath.Join(w.dir, "worker.py"))
	if w.in, err = w.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	stdout, err := w.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	w.cmd.Stderr = &w.tail
	if err := w.cmd.Start(); err != nil {
		return nil, fmt.Errorf("blender: %w", err)
	}
	go func() {
		defer close(w.replies)
		for r := bufio.NewReader(stdout); ; {
			line, err := r.ReadString('\n')
			if js, ok := strings.CutPrefix(line, mark); ok {
				var v reply
				if err := json.Unmarshal([]byte(js), &v); err != nil {
					v.Error = "unreadable answer: " + err.Error()
				}
				w.replies <- v
			} else {
				_, _ = w.tail.Write([]byte(line))
			}
			if err != nil {
				return
			}
		}
	}()
	if _, err := w.wait(ctx); err != nil {
		return nil, errors.Join(err, w.stop())
	}
	return w, nil
}

func (w *worker) ask(ctx context.Context, request []byte) (reply, error) {
	if _, err := w.in.Write(append(request, '\n')); err != nil {
		return reply{}, fmt.Errorf("blender ended: %w%s", err, w.tail.String())
	}
	return w.wait(ctx)
}

func (w *worker) wait(ctx context.Context) (reply, error) {
	select {
	case r, ok := <-w.replies:
		if !ok {
			return reply{}, fmt.Errorf("blender ended%s", w.tail.String())
		}
		return r, nil
	case <-ctx.Done():
		return reply{}, ctx.Err()
	}
}

// stop ends Blender at once: it holds nothing worth saving.
func (w *worker) stop() error {
	_ = w.in.Close()
	_ = w.cmd.Process.Kill()
	for range w.replies { // drain, so that the reader ends
	}
	_ = w.cmd.Wait() // killed
	return os.RemoveAll(w.dir)
}

// tail keeps the end of what a program printed, for error messages.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if n := len(t.buf) - 2000; n > 0 {
		t.buf = append(t.buf[:0], t.buf[n:]...)
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if s := strings.TrimSpace(string(t.buf)); s != "" {
		return ": " + s
	}
	return ""
}

// BlenderAddon returns the Trogon Link add-on as the .zip that Blender
// installs. It exports the open file on save, or live while it is edited,
// and needs no [Link] running.
func BlenderAddon() ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	tree, err := fs.Sub(scripts, "blender")
	if err != nil {
		return nil, err
	}
	err = fs.WalkDir(tree, "trogon_link", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(tree, p)
		if err != nil {
			return err
		}
		f, err := z.Create(p)
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// InstallBlenderAddon installs and enables the add-on in the user's Blender,
// and saves Blender's preferences. Close Blender first: an open one keeps
// its own preferences.
func InstallBlenderAddon(ctx context.Context, program string) error {
	addon, err := BlenderAddon()
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "trogon-link-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	script, err := scripts.ReadFile("blender/install.py")
	if err != nil {
		return err
	}
	file, install := filepath.Join(dir, "trogon_link.zip"), filepath.Join(dir, "install.py")
	if err := errors.Join(os.WriteFile(file, addon, 0o600), os.WriteFile(install, script, 0o600)); err != nil {
		return err
	}
	return run(ctx, cmp.Or(program, "blender"), "--background", "--python-exit-code", "1", "--python", install, "--", file)
}
