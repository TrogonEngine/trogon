// Command studioext scaffolds and tests Go workspace plugins and links
// trusted plugins into a separate Studio executable.
package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"go/format"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/editor/preview/gotool"
	"github.com/trogonengine/trogon/editor/project"
	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

//go:embed plugin.go.txt
var plugin string

//go:embed plugin_test.go.txt
var check string

//go:embed host.go.txt
var host string

const usage = "use studioext new DIR MODULE, test DIR, or install OUTPUT (DIR | github.com/OWNER/REPO@VERSION)..."

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	switch {
	case len(args) == 3 && args[0] == "new":
		return scaffold(args[1], args[2])
	case len(args) == 2 && args[0] == "test":
		return goCmd(ctx, args[1], out, "test", "-count=1", "./...")
	case len(args) >= 3 && args[0] == "install":
		return install(ctx, args[1], args[2:], out)
	}
	return errors.New(usage)
}

func goCmd(ctx context.Context, dir string, out io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, gotool.Path(), args...)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, out, out
	cmd.Env = append(os.Environ(), "GOWORK=")
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go %s: %w", args[0], err)
	}
	return nil
}

func writeGo(dir, name, text string) error {
	data, err := format.Source([]byte(text))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, name), data, 0644)
}

func scaffold(dir, name string) error {
	if err := module.CheckPath(name); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0755); err != nil {
		return err
	}
	if err := project.WriteNamedModule(dir, name); err != nil {
		return err
	}
	if err := writeGo(dir, "plugin.go", strings.ReplaceAll(plugin, "@id@", strconv.Quote(name))); err != nil {
		return err
	}
	return writeGo(dir, "plugin_test.go", check)
}

// A remote install resolves only a pinned module at its repository root.
// Use the Go module proxy, checksum database and the caller's normal Go
// configuration. The editor itself never downloads or runs packages.
func pinned(input string) (string, string, error) {
	name, v, ok := strings.Cut(input, "@")
	parts := strings.Split(name, "/")
	if !ok || len(parts) < 3 || parts[0] != "github.com" || !semver.IsValid(v) || module.CanonicalVersion(v) != v {
		return "", "", errors.New("supply a local plugin directory or a GitHub module pinned to a full Go version")
	}
	if err := module.Check(name, v); err != nil {
		return "", "", err
	}
	return name, v, nil
}

func fetchPlugin(ctx context.Context, dir, src string, out io.Writer) (string, error) {
	name, version, err := pinned(src)
	if err != nil {
		return "", err
	}
	if err := goCmd(ctx, dir, out, "mod", "edit", "-require="+name+"@"+version); err != nil {
		return "", err
	}
	if err := goCmd(ctx, dir, out, "mod", "download", src); err != nil {
		return "", err
	}
	return name, nil
}

func install(ctx context.Context, output string, sources []string, out io.Writer) error {
	if _, err := os.Lstat(output); err == nil {
		return fmt.Errorf("%s exists already", output)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	dir, err := os.MkdirTemp(filepath.Dir(output), ".studioext-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	dir, err = filepath.Abs(dir)
	if err != nil {
		return err
	}
	if err := project.WriteNamedModule(dir, "studiohost"); err != nil {
		return err
	}
	var imports, plugins strings.Builder
	seen := map[string]bool{}
	for i, src := range sources {
		var name string
		if info, err := os.Stat(src); err == nil && info.IsDir() {
			local, err := filepath.Abs(src)
			if err != nil {
				return err
			}
			data, err := os.ReadFile(filepath.Join(local, "go.mod"))
			if err != nil {
				return err
			}
			name = modfile.ModulePath(data)
			if err := module.CheckPath(name); err != nil {
				return err
			}
			if _, err := os.Stat(filepath.Join(dir, "go.work")); err == nil {
				if err := goCmd(ctx, dir, out, "work", "use", local); err != nil {
					return err
				}
			} else {
				_, major, ok := module.SplitPathVersion(name)
				if !ok {
					return errors.New("invalid module version")
				}
				v := module.PathMajorPrefix(major)
				if v == "" {
					v = "v0"
				}
				if err := goCmd(ctx, dir, out, "mod", "edit", "-require="+name+"@"+v+".0.0", "-replace="+name+"="+local); err != nil {
					return err
				}
			}
		} else {
			name, err = fetchPlugin(ctx, dir, src, out)
			if err != nil {
				return err
			}
		}
		if seen[name] {
			return fmt.Errorf("duplicate plugin module %s", name)
		}
		seen[name] = true
		fmt.Fprintf(&imports, "plugin%d %q\n", i, name)
		fmt.Fprintf(&plugins, "plugin%d.New(),\n", i)
	}
	if err := writeGo(dir, "main.go", strings.NewReplacer("@imports@", imports.String(), "@plugins@", plugins.String()).Replace(host)); err != nil {
		return err
	}
	// This host is generated in a scratch module. It has no VCS identity.
	build := []string{"build", "-buildvcs=false", "-o", "studio"}
	if _, err := os.Stat(filepath.Join(dir, "go.work")); errors.Is(err, os.ErrNotExist) {
		build = append(build, "-mod=mod")
	}
	if err := goCmd(ctx, dir, out, append(build, ".")...); err != nil {
		return err
	}
	// No replacement of an existing binary, even if another build finished first.
	return os.Link(filepath.Join(dir, "studio"), output)
}
