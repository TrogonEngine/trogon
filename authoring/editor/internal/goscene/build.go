// Package goscene builds trusted Go scene packages outside Studio's UI
// thread. The builder imports only the scene and the engine's binary bridge.
package goscene

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/preview/gotool"
	"github.com/trogonengine/trogon/foundation/core/gameplay/code"
	"github.com/trogonengine/trogon/foundation/core/gameplay/code/preview"
)

// Package initializers run before main can redirect stdout. Separate any
// startup logging from the binary data sent by the builder.
const preamble = "\x00Trogon Go scene\x00"

// The scene package exports Scene() *code.Scene. Send ordinary prints from
// Scene to stderr so that stdout carries only the completed program.
const launcher = `package main

import (
	"fmt"
	"os"
	game %q
	"github.com/trogonengine/trogon/foundation/core/gameplay/code/preview"
)

func main() {
	out := os.Stdout
	os.Stdout = os.Stderr
	fmt.Fprint(out, %q)
	if err := preview.Write(out, game.Scene()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
`

type output struct {
	buf      bytes.Buffer
	limit    int
	overflow bool
}

func (o *output) Write(data []byte) (int, error) {
	n := min(len(data), o.limit-o.buf.Len())
	o.overflow = o.overflow || n < len(data)
	o.buf.Write(data[:n])
	return len(data), nil
}

// run gives the command tmp for the working files of go, if it is not empty: a
// build that is stopped leaves them behind.
func run(ctx context.Context, dir, tmp string, dst io.Writer, command string, args ...string) error {
	cmd := exec.CommandContext(ctx, command, args...)
	cmd.Dir = dir
	if tmp != "" {
		cmd.Env = append(cmd.Environ(), "GOTMPDIR="+tmp)
	}
	cmd.WaitDelay = time.Second
	log := output{limit: 8192}
	cmd.Stderr = &log
	cmd.Stdout = dst
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		text := strings.TrimSpace(log.buf.String())
		// Go prefixes a compiler diagnostic with the import path.
		if strings.HasPrefix(text, "# ") {
			if _, rest, ok := strings.Cut(text, "\n"); ok {
				text = rest
			}
		}
		if text != "" {
			return fmt.Errorf("%s", text)
		}
		return err
	}
	return nil
}

// Build runs in a fresh private directory so stale executables cannot be
// reused after a failed compile and no generated files enter the project.
func Build(ctx context.Context, dir string) (*code.Program, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var path bytes.Buffer
	if err := run(ctx, dir, "", &path, gotool.Path(), "list", "-mod=readonly", "-buildvcs=false", "-f", "{{.ImportPath}}", "."); err != nil {
		return nil, fmt.Errorf("Go package: %w", err)
	}
	tmp, err := os.MkdirTemp("", "trogon-code-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	src, bin := filepath.Join(tmp, "main.go"), filepath.Join(tmp, "scene.exe")
	if err := os.WriteFile(src, []byte(fmt.Sprintf(launcher, strings.TrimSpace(path.String()), preamble)), 0600); err != nil {
		return nil, err
	}
	if err := run(ctx, dir, tmp, io.Discard, gotool.Path(), "build", "-mod=readonly", "-buildvcs=false", "-o", bin, src); err != nil {
		return nil, fmt.Errorf("Go build: %w", err)
	}
	execCtx, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	data := output{limit: 64 << 20}
	if err := run(execCtx, dir, "", &data, bin); err != nil {
		return nil, fmt.Errorf("Scene(): %w", err)
	}
	if data.overflow {
		return nil, fmt.Errorf("Go preview exceeds 64 MiB")
	}
	_, payload, ok := bytes.Cut(data.buf.Bytes(), []byte(preamble))
	if !ok {
		return nil, fmt.Errorf("Go builder exited without returning a scene")
	}
	p, err := preview.Read(bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("Go preview: %w", err)
	}
	return p, nil
}
