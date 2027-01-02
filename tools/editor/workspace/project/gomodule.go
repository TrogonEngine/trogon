package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

const (
	engineModule = "github.com/trogonengine/trogon"
	goVersion    = "1.27.0"
)

// WriteModule gives the project in dir a go.mod, if it has none. A Studio that
// was built from a checkout also writes a go.work that uses it, so that the
// game builds against the same engine; Git ignores that file, because its
// paths mean nothing on another computer.
func WriteModule(dir string) error {
	return WriteNamedModule(dir, "mygame")
}

// WriteNamedModule gives a standalone extension the same engine workspace
// as a game while keeping the module path it will be distributed under.
func WriteNamedModule(dir, name string) error {
	if err := module.CheckImportPath(name); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if _, err := root.Lstat("go.mod"); err == nil {
		return nil
	}
	mod := "module " + name + "\n\ngo " + goVersion + "\n"
	checkout := engineCheckout()
	if checkout == "" {
		if v := engineVersion(); v != "" {
			mod += "\nrequire " + engineModule + " " + v + "\n"
		}
		return createFile(root, "go.mod", []byte(mod))
	}
	work, sums, err := workspace(checkout)
	if err != nil {
		return err
	}
	if err := createFile(root, "go.mod", []byte(mod)); err != nil {
		return err
	}
	if err := createFile(root, "go.work", work); err != nil {
		return err
	}
	if len(sums) > 0 {
		if err := createFile(root, "go.work.sum", sums); err != nil {
			return err
		}
	}
	if _, err := root.Lstat(".gitignore"); err == nil {
		return nil
	}
	return createFile(root, ".gitignore", []byte("/go.work\n/go.work.sum\n"))
}

// engineVersion is the released version of the engine in this program.
func engineVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	return releasedEngine(info)
}

// releasedEngine is the published version of the engine in a build: one from
// the module proxy, or a tag built from an unmodified checkout, as the files
// of a GitHub release are. Other commits may exist on this computer only.
func releasedEngine(info *debug.BuildInfo) string {
	if info.Main.Path == engineModule {
		v := info.Main.Version
		if semver.IsValid(v) && (info.Main.Sum != "" || semver.Build(v) == "" && !module.IsPseudoVersion(v)) {
			return v
		}
		return ""
	}
	for _, d := range info.Deps {
		if d.Path == engineModule && d.Replace == nil && semver.IsValid(d.Version) {
			return d.Version
		}
	}
	return ""
}

// engineCheckout is the folder of the engine this program was built
// from, if it is a checkout that is still there.
func engineCheckout() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok || !filepath.IsAbs(file) || strings.Contains(filepath.ToSlash(file), "@v") {
		return "" // built with -trimpath, or from the module cache
	}
	dir := filepath.Dir(filepath.Dir(filepath.Dir(file)))
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil || modfile.ModulePath(data) != engineModule {
		return ""
	}
	return dir
}

// workspace is a go.work that uses checkout and what its own go.work uses.
func workspace(checkout string) (work, sums []byte, err error) {
	out := &strings.Builder{}
	fmt.Fprintf(out, "go %s\n\nuse (\n\t.\n", goVersion)
	for dir := checkout; ; dir = filepath.Dir(dir) {
		data, err := os.ReadFile(filepath.Join(dir, "go.work"))
		if errors.Is(err, os.ErrNotExist) {
			if filepath.Dir(dir) != dir {
				continue
			}
			fmt.Fprintf(out, "\t%s\n)\n", strconv.Quote(filepath.ToSlash(checkout)))
			return []byte(out.String()), nil, nil
		}
		if err != nil {
			return nil, nil, err
		}
		w, err := modfile.ParseWork("go.work", data, nil)
		if err != nil {
			return nil, nil, err
		}
		full := func(p string) string {
			if !filepath.IsAbs(filepath.FromSlash(p)) {
				p = filepath.Join(dir, filepath.FromSlash(p))
			}
			return filepath.ToSlash(p)
		}
		if !slices.ContainsFunc(w.Use, func(u *modfile.Use) bool { return full(u.Path) == filepath.ToSlash(checkout) }) {
			// It belongs to other work that only lies around the checkout.
			if filepath.Dir(dir) == dir {
				fmt.Fprintf(out, "\t%s\n)\n", strconv.Quote(filepath.ToSlash(checkout)))
				return []byte(out.String()), nil, nil
			}
			continue
		}
		for _, u := range w.Use {
			fmt.Fprintf(out, "\t%s\n", strconv.Quote(full(u.Path)))
		}
		out.WriteString(")\n")
		for _, r := range w.Replace {
			to := r.New.Path
			if r.New.Version == "" {
				to = strconv.Quote(full(to))
			}
			fmt.Fprintf(out, "\nreplace %s => %s\n", strings.TrimSpace(r.Old.Path+" "+r.Old.Version), strings.TrimSpace(to+" "+r.New.Version))
		}
		version := goVersion
		if w.Go != nil {
			version = w.Go.Version
		}
		text := strings.Replace(out.String(), "go "+goVersion, "go "+version, 1)
		sums, err = os.ReadFile(filepath.Join(dir, "go.work.sum"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, nil, err
		}
		return []byte(text), sums, nil
	}
}
