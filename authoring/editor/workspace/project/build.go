package project

import (
	"bytes"
	"context"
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
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/trogonengine/trogon/authoring/editor/preview/gotool"
)

// Target describes a desktop, web or native mobile build.
type Target struct{ ID, Label, OS, Arch string }

// Targets are the systems that the engine ships packages for.
var Targets = []Target{
	{"linux-amd64", "Linux", "linux", "amd64"},
	{"windows-amd64", "Windows", "windows", "amd64"},
	{"darwin-arm64", "macOS, Apple chip", "darwin", "arm64"},
	{"web", "Web (WebAssembly)", "js", "wasm"},
	{"android-arm64", "Android (APK)", "android", "arm64"},
	{"ios-arm64", "iOS (device)", "ios", "arm64"},
	{"ios-simulator", "iOS Simulator", "ios", "arm64"},
}

// HostTarget is the index of this computer in Targets, or 0.
func HostTarget() int {
	return max(0, slices.IndexFunc(Targets, func(t Target) bool { return t.OS == runtime.GOOS && t.Arch == runtime.GOARCH }))
}

// Build makes a folder with a game that runs without Studio: the program and
// the files of the project beside it.
type Build struct {
	PGO     string // optional CPU profile for go build
	Root    string // the project
	Program string // the folder of the Go main package
	Name    string // of the game
	Out     string // gets the new folder
	Target  Target
	Log     io.Writer                          // optional: all that the Go tool says
	Step    func(text string, done, total int) // optional; total is 0 if nobody can tell
}

// BuildFolders resolves both paths and checks the destination before any
// files are written. Studio can report the same error in its folder picker.
func BuildFolders(root, out string) (string, string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", "", err
	}
	out, err = filepath.Abs(out)
	if err != nil {
		return "", "", err
	}
	if inside(root, out) {
		return "", "", errors.New("choose a folder outside the project")
	}
	return root, out, nil
}

// Run builds the program of the project. That can run code the project
// brought along, so only call it for a project that the person trusts. It
// returns the new folder, or removes what it began.
func (b Build) Run(ctx context.Context) (folder string, err error) {
	root, out, err := BuildFolders(b.Root, b.Out)
	if err != nil {
		return "", err
	}
	src, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer src.Close()
	files, err := gameFiles(src.FS())
	if err != nil {
		return "", err
	}
	name := fileName(b.Name)
	program := name
	if slices.ContainsFunc(files, func(f string) bool {
		first, _, _ := strings.Cut(f, "/")
		return strings.EqualFold(first, program)
	}) {
		program += "-game" // a folder of the project has the name already
	}
	if b.Target.OS == "windows" {
		program += ".exe"
	}
	tmp, err := os.MkdirTemp(out, ".trogon-build-*")
	if err != nil {
		return "", fmt.Errorf("cannot write into this folder: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(tmp))
		}
	}()
	if err := os.Chmod(tmp, 0o755); err != nil { // MkdirTemp keeps other people out
		return "", err
	}
	mobile := b.Target.OS == "android" || b.Target.OS == "ios"
	web := b.Target.OS == "js"
	if web {
		program = "game.wasm"
	}
	data := tmp
	if web || mobile {
		data = filepath.Join(tmp, "data")
		if err = os.Mkdir(data, 0755); err != nil {
			return "", err
		}
	}
	dst, err := os.OpenRoot(data)
	if err != nil {
		return "", err
	}
	defer dst.Close()
	for i, name := range files {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		b.step("Copying the project files", i, len(files))
		if err := copyInto(dst, src, name); err != nil {
			return "", fmt.Errorf("copy %s: %w", name, err)
		}
	}
	if err := dst.Close(); err != nil { // Windows renames no open folder
		return "", err
	}
	// Validate the actual copy, including prefab overrides, so an edit made
	// during the Go build cannot change which scripts the game will see.
	b.step("Checking entity scripts", 0, 0)
	if err := checkGameScripts(ctx, data, files); err != nil {
		return "", err
	}
	if err := SyncComponents(root); err != nil {
		return "", err
	}
	if !mobile {
		b.step("Building the program", 0, 0)
		if err := b.compile(ctx, filepath.Join(tmp, program)); err != nil {
			return "", err
		}
	}
	if mobile || web {
		if err = b.portable(ctx, tmp, files); err != nil {
			return "", err
		}
	}
	// Never replace an older build: somebody may play it, with saves in it.
	for i := 1; ; i++ {
		folder = filepath.Join(out, name+"-"+b.Target.ID)
		if i > 1 {
			folder += "-" + strconv.Itoa(i)
		}
		if _, err := os.Lstat(folder); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		return folder, os.Rename(tmp, folder)
	}
}

func (b Build) step(text string, done, total int) {
	if b.Step != nil {
		b.Step(text, done, total)
	}
}

func (b Build) compile(ctx context.Context, out string) error {
	flags := "-s -w"
	if b.Target.OS == "windows" {
		flags += " -H=windowsgui" // no console window behind the game
	}
	args := []string{"build", "-buildvcs=false", "-mod=readonly", "-trimpath", "-tags", "trogon_build_release", "-ldflags", flags, "-o", out}
	if flag, err := gotool.PGO(b.PGO); err != nil {
		return err
	} else if flag != "" {
		args = append(args, flag)
	}
	cmd := exec.CommandContext(ctx, gotool.Path(), append(args, ".")...)
	cmd.Dir = b.Program
	// A build that is stopped leaves its working files behind. Beside the
	// program they go with the unfinished folder.
	cmd.Env = append(cmd.Environ(), "CGO_ENABLED=0", "GOOS="+b.Target.OS, "GOARCH="+b.Target.Arch, "GOTMPDIR="+filepath.Dir(out))
	var said bytes.Buffer
	cmd.Stderr = &said
	if b.Log != nil {
		cmd.Stderr = io.MultiWriter(&said, b.Log)
	}
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, exec.ErrNotFound):
		return errors.New("Go is not installed on this computer. Get it from go.dev/dl, then try again")
	}
	for line := range strings.Lines(said.String()) {
		// The line with # names the package; the next one says what is wrong.
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			return fmt.Errorf("the program does not build: %.300s", line)
		}
	}
	return fmt.Errorf("the program does not build: %w", err)
}

// inside reports whether path is dir or lies in it, links followed.
func inside(dir, path string) bool {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	rel, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(rel)
}

// fileName makes a file name for every system out of the name of a game.
func fileName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, strings.TrimSpace(name))
	if name = strings.Trim(name, "-"); name == "" {
		return "game"
	}
	return name
}

// gameFiles lists what a finished game reads: everything of the project but
// Go code, what belongs to it, and hidden files, such as the journals of Studio.
func gameFiles(files fs.FS) ([]string, error) {
	var out []string
	err := fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case name == ".":
			return nil
		case d.IsDir() && name == placementDir:
			return fs.SkipDir // Studio placement tools and their data
		case strings.HasPrefix(d.Name(), "."), d.IsDir() && forTools(files, name):
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		case d.IsDir():
			return nil
		case !d.Type().IsRegular():
			return fmt.Errorf("%s is a link. Put the file itself into the project", name)
		case path.Dir(name) == "tools" && path.Ext(name) == ".tmod":
			// Project transform tools only run in Studio. Keep game and mod scripts elsewhere.
			return nil
		case path.Ext(name) == ".pprof", path.Ext(name) == ".pgo":
			return nil // private developer profiles
		case strings.HasSuffix(name, ".screen.scenario.json"), path.Ext(name) == ".go" || slices.Contains([]string{"go.mod", "go.sum", "go.work", "go.work.sum"}, d.Name()):
			return nil
		}
		out = append(out, name)
		return nil
	})
	return out, err
}

// forTools reports whether a folder is for the tools that build the program.
// The name is not enough: people keep assets of others in a folder vendor.
func forTools(files fs.FS, dir string) bool {
	sign := ""
	switch path.Base(dir) {
	case "engine-sdk":
		sign = path.Join(dir, "go.mod")
	case "vendor":
		sign = path.Join(dir, "modules.txt")
	case "testdata":
		sign = path.Join(path.Dir(dir), "*_test.go")
	case "node_modules":
		sign = path.Join(path.Dir(dir), "package.json")
	default:
		return false
	}
	found, err := fs.Glob(files, sign)
	return err == nil && len(found) > 0
}

func copyInto(dst, src *os.Root, name string) (err error) {
	in, err := src.Open(name)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := dst.MkdirAll(path.Dir(name), 0o755); err != nil {
		return err
	}
	f, err := dst.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, in)
	return errors.Join(err, f.Close())
}
