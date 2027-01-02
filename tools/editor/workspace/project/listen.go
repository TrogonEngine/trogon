package project

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/audio/audioscan"
)

const (
	maxScenarios = 200
	maxReport    = 64 << 20 // bytes the program may print, and as many errors
)

// Scenarios lists the scenario files of the project: the .json files in
// folders named scenarios. Paths are relative to root, with slashes.
func Scenarios(root string) ([]string, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var names []string
	err = fs.WalkDir(r.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		switch {
		case errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrNotExist):
			return nil
		case err != nil:
			return err
		case p != "." && d.IsDir() && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules"):
			return fs.SkipDir
		case d.Type().IsRegular() && path.Ext(p) == ".json" && path.Base(path.Dir(p)) == "scenarios":
			if names = append(names, p); len(names) == maxScenarios {
				return fs.SkipAll
			}
		}
		return nil
	})
	slices.Sort(names)
	return names, err
}

// Listen builds the game program in dir and runs it with -listen and the path
// of a scenario file. The program plays the scenario without a sound device
// and prints an [audioscan.Report] as JSON. When the scenario itself fails,
// Listen returns the report with the error. What the program says goes to log
// too, which may be nil.
func Listen(ctx context.Context, dir, scenario string, log io.Writer) (*audioscan.Report, error) {
	if log == nil {
		log = io.Discard
	}
	tmp, err := os.MkdirTemp("", "trogon-listen-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	b := Build{Program: dir, Target: Target{OS: runtime.GOOS, Arch: runtime.GOARCH}, Log: log}
	bin := filepath.Join(tmp, "game")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if err := b.compile(ctx, bin); err != nil {
		return nil, err
	}
	if scenario, err = filepath.Abs(scenario); err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, bin, "-listen", scenario)
	cmd.Dir, cmd.WaitDelay = dir, time.Second
	out, said := &limited{room: maxReport}, &limited{room: maxReport}
	cmd.Stdout, cmd.Stderr = out, io.MultiWriter(said, log)
	err = cmd.Run()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		if last := lastLine(said.kept.String()); last != "" {
			err = errors.New(last)
		}
	}
	if out.room < 0 || said.room < 0 {
		return nil, errors.New("the program printed too much")
	}
	rep := new(audioscan.Report)
	if json.Unmarshal(out.kept.Bytes(), rep) != nil || rep.TickRate <= 0 {
		if err == nil {
			err = errors.New("it printed no sound report")
		}
		return nil, fmt.Errorf("the program cannot check sound: %w", err)
	}
	return rep, err
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// limited keeps the first room bytes. After that room is negative. The
// buffer is not embedded: io.Copy would call its ReadFrom, past the limit.
type limited struct {
	kept bytes.Buffer
	room int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.room -= len(p); l.room < 0 {
		return 0, errors.New("too long")
	}
	return l.kept.Write(p)
}
