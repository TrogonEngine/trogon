package placement

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/design/placement/tool"
	"github.com/trogonengine/trogon/authoring/editor/preview/gotool"
)

// Ship the same small Go API that Studio uses to decode the tool's output.
// A project needs no module edits, SDK checkout or network access.
//
//go:embed tool/inputs.go tool/tool.go
var sdk embed.FS

func (s sources) stage(dir string) error {
	const mod = "module github.com/trogonengine/trogon\n\ngo 1.27.0\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(mod), 0600); err != nil {
		return err
	}
	if err := os.CopyFS(filepath.Join(dir, "authoring", "editor", "design", "placement"), sdk); err != nil {
		return err
	}
	for name, data := range s {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			return err
		}
	}
	return nil
}

type limitedOutput struct {
	buf      bytes.Buffer
	limit    int
	overflow bool
}

func (out *limitedOutput) Write(data []byte) (int, error) {
	n := min(len(data), out.limit-out.buf.Len())
	out.buf.Write(data[:n])
	out.overflow = out.overflow || n < len(data)
	return len(data), nil
}

func execute(ctx context.Context, cmd *exec.Cmd) error {
	log := limitedOutput{limit: 8 << 10}
	cmd.Stderr = &log
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		if msg := strings.TrimSpace(log.buf.String()); msg != "" {
			return errors.New(msg)
		}
	}
	return err
}

// Compile only the selected snapshot, independently of project build flags
// and modules. Native tools run with the caller's permissions. The deadline
// catches accidental loops, it does not sandbox the executable.
func (s sources) run(ctx context.Context, inputs tool.Inputs) (*tool.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if inputs == nil {
		inputs = tool.Inputs{}
	}
	data, err := json.Marshal(inputs)
	if err != nil {
		return nil, err
	}
	if _, err := tool.ParseInputs(data); err != nil {
		return nil, err
	}

	dir, err := os.MkdirTemp("", "trogon-placement-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err := s.stage(dir); err != nil {
		return nil, err
	}
	bin := filepath.Join(dir, "placement.exe")
	buildCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	build := exec.CommandContext(buildCtx, gotool.Path(), "build", "-buildvcs=false", "-mod=readonly", "-o", bin, ".")
	build.Dir = dir
	build.Env = append(build.Environ(), "GOWORK=off", "GOENV=off", "GOFLAGS=", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local",
		"GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH, "CGO_ENABLED=0", "GOTMPDIR="+dir)
	if err := execute(buildCtx, build); err != nil {
		return nil, fmt.Errorf("build placement tool: %w", err)
	}

	runCtx, stop := context.WithTimeout(ctx, time.Second)
	defer stop()
	cmd := exec.CommandContext(runCtx, bin)
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(data)
	out := limitedOutput{limit: 8 << 20}
	cmd.Stdout = &out
	if err := execute(runCtx, cmd); err != nil {
		return nil, fmt.Errorf("run placement tool: %w", err)
	}
	if out.overflow {
		return nil, errors.New("placement tool output exceeds 8 MiB")
	}
	var result tool.Result
	if err := json.Unmarshal(out.buf.Bytes(), &result); err != nil {
		return nil, fmt.Errorf("invalid placement output: %w", err)
	}
	if err := inputs.Validate(result.Parameters); err != nil {
		return nil, err
	}
	return &result, nil
}
