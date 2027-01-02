package studioext

import (
	"context"
	"debug/buildinfo"
	_ "embed"
	"errors"
	"fmt"
	"go/format"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/authoring/agents/attach"
	"github.com/trogonengine/trogon/authoring/editor/preview/gotool"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"golang.org/x/mod/module"
)

//go:embed plugin.go.txt
var plugin string

//go:embed plugin_test.go.txt
var check string

//go:embed host.go.txt
var host string

// Test runs a trusted plugin's tests using the selected Studio compiler.
func Test(ctx context.Context, dir string, out io.Writer) error {
	return goCmd(ctx, dir, out, "test", "-count=1", "./...")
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

// Scaffold creates a new plugin module in an unused folder.
func Scaffold(dir, name string) error {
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

func fetchPlugin(ctx context.Context, dir string, src Source, out io.Writer) error {
	pin := src.Module + "@" + src.Version
	if err := goCmd(ctx, dir, out, "mod", "edit", "-require="+pin); err != nil {
		return err
	}
	return goCmd(ctx, dir, out, "mod", "download", pin)
}

// Build compiles exactly one reviewed list into a new executable. An empty
// list builds a clean Studio when the last plugin is removed.
func Build(ctx context.Context, output string, sources []Source, out io.Writer) error {
	if err := Check(sources); err != nil {
		return err
	}
	for _, src := range sources {
		if src.Dir == "" {
			continue
		}
		found, err := Local(src.Dir)
		if err != nil {
			return err
		}
		if found != src {
			return fmt.Errorf("module changed in %s, expected %s", src.Dir, src.Module)
		}
	}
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
	var imports, plugins, list strings.Builder
	for i, src := range sources {
		name, local := src.Module, src.Dir
		if local != "" {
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
		} else if err := fetchPlugin(ctx, dir, src, out); err != nil {
			return err
		}
		fmt.Fprintf(&imports, "plugin%d %q\n", i, name)
		fmt.Fprintf(&plugins, "plugin%d.New,\n", i)
		fmt.Fprintf(&list, "{Module:%q, Dir:%q, Version:%q},\n", name, local, src.Version)
	}
	if err := writeGo(dir, "main.go", strings.NewReplacer("@imports@", imports.String(), "@plugins@", plugins.String(), "@sources@", list.String()).Replace(host)); err != nil {
		return err
	}
	// This host is generated in a scratch module. It has no VCS identity.
	build := []string{"build", "-buildvcs=false", "-o", "studio"}
	// Keep development-only sharing available when rebuilding that host.
	if attach.Enabled {
		build = append(build, "-tags=agentapi")
	}
	if _, err := os.Stat(filepath.Join(dir, "go.work")); errors.Is(err, os.ErrNotExist) {
		build = append(build, "-mod=mod")
	}
	if err := goCmd(ctx, dir, out, append(build, ".")...); err != nil {
		return err
	}
	binary := filepath.Join(dir, "studio")
	info, err := buildinfo.ReadFile(binary)
	if err != nil {
		return err
	}
	if err := verifyModules(info, sources); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// No replacement of an existing binary, even if another build finished first.
	return os.Link(binary, output)
}

// A go.mod require is a minimum. A transitive dependency can select a newer
// version or a workspace replacement, even after downloading the exact pin.
func verifyModules(info *debug.BuildInfo, sources []Source) error {
	linked := make(map[string]*debug.Module, len(info.Deps))
	for _, dep := range info.Deps {
		linked[dep.Path] = dep
	}
	for _, src := range sources {
		dep := linked[src.Module]
		if dep == nil {
			return fmt.Errorf("missing plugin module %s in Studio build", src.Module)
		}
		if src.Dir != "" {
			if dep.Replace != nil && filepath.Clean(dep.Replace.Path) == src.Dir || dep.Replace == nil && dep.Version == "(devel)" {
				continue
			}
			return fmt.Errorf("expected local plugin %s from %s", src.Module, src.Dir)
		}
		if dep.Version != src.Version || dep.Replace != nil {
			actual := dep.Version
			if dep.Replace != nil {
				actual = "replacement " + dep.Replace.Path
			}
			return fmt.Errorf("plugin %s pinned to %s but Go selected %s", src.Module, src.Version, actual)
		}
	}
	return nil
}
