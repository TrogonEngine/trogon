// Command newgame creates a game project of its own module: a small level,
// its rules, a window and a test that plays it.
//
//	go run ./cmd/newgame -module example.com/mygame ../mygame
//
// Run it from an engine checkout. The project's go.mod requires the
// engine's version. Its go.work uses the checkout itself, so that changes
// to the engine are seen at once; -pinned leaves the go.work out.
package main

import (
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	modpath "golang.org/x/mod/module"
)

//go:embed template
var template embed.FS

const (
	engine   = "github.com/trogonengine/trogon"
	imported = engine + "/cmd/newgame/template"
)

func main() {
	module := flag.String("module", "", "module path of the game, such as example.com/mygame")
	pinned := flag.Bool("pinned", false, "build with the released engine, without a go.work")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: newgame -module example.com/mygame DIRECTORY")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 || *module == "" {
		flag.Usage()
		os.Exit(2)
	}
	root, err := engineRoot()
	if err == nil {
		err = create(root, flag.Arg(0), *module, !*pinned)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "newgame:", err)
		os.Exit(1)
	}
	fmt.Printf("created %s in %s\n\n%s", *module, flag.Arg(0), nextSteps(flag.Arg(0), *pinned))
}

// nextSteps leaves dependency downloads to the user. The engine checkout's
// go.sum has no entry for the SDK itself, which a pinned project needs.
func nextSteps(dir string, pinned bool) string {
	cd := "\tcd -- '" + strings.ReplaceAll(dir, "'", "'\\''") + "'\n"
	if pinned {
		return cd + "\tGOWORK=off go mod tidy\n\tGOWORK=off go test ./...\n\tGOWORK=off go run .\n"
	}
	return cd + "\tgo test ./...\n\tgo run .\n"
}

// engineRoot is the checkout this command is run from.
func engineRoot() (string, error) {
	cmd := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", engine)
	out, err := cmd.Output()
	dir := strings.TrimSpace(string(out))
	if err != nil || dir == "" {
		return "", errors.New("run it from a checkout of " + engine)
	}
	return dir, nil
}

var modulePath = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._~-]*(/[A-Za-z0-9][A-Za-z0-9._~-]*)*$`)

// create writes the project. The directory must be new or empty.
func create(root, dir, module string, workspace bool) error {
	if module == engine {
		return fmt.Errorf("choose a game module path different from %s", engine)
	}
	if !modulePath.MatchString(module) || modpath.CheckImportPath(module) != nil {
		return fmt.Errorf("%q is not a module path", module)
	}
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return fmt.Errorf("%s is not empty", dir)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	mod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return err
	}
	version, err := os.ReadFile(filepath.Join(root, "VERSION"))
	if err != nil {
		return err
	}
	files := map[string]string{
		"go.mod": goMod(string(mod), module, strings.TrimSpace(string(version))),
		// Ignore the documented build outputs. The module basename can
		// also be a source directory (game, scenes) or even go.mod.
		".gitignore": "/go.work\n/go.work.sum\n/mygame\n/mygame.exe\n",
	}
	// The game uses no module the engine does not, so its sums suffice.
	// "go mod tidy" adds the engine's own once it is downloaded.
	sum, err := os.ReadFile(filepath.Join(root, "go.sum"))
	if err != nil {
		return err
	}
	files["go.sum"] = string(sum)
	if workspace {
		full, err := filepath.Abs(root)
		if err != nil {
			return err
		}
		// Go reads the go.mod of the required version even when the
		// workspace supplies the module, so name the checkout for it too.
		files["go.work"] = fmt.Sprintf("go 1.27.1\n\nuse (\n\t.\n\t%q\n)\n\nreplace %s %s => %[1]q\n",
			full, engine, strings.TrimSpace(string(version)))
		// An integrated checkout can supply newer asset and mod plugins than the
		// published pins. Keep local checkouts and avoid fetching their go.mod files.
		cmd := exec.Command("go", "list", "-m", "-f", "{{if .Main}}{{.Path}} {{.Dir}}{{end}}", "github.com/trogonengine/trogon/assets", "github.com/trogonengine/trogon/mods")
		cmd.Dir = full
		local, err := cmd.Output()
		if err != nil {
			return fmt.Errorf("locating the assets and mods modules: %w", err)
		}
		for _, line := range strings.Split(strings.TrimSpace(string(local)), "\n") {
			name, path, ok := strings.Cut(line, " ")
			if !ok {
				continue
			}
			files["go.work"] += fmt.Sprintf("\nuse %q\n", path)
			for _, require := range strings.Split(string(mod), "\n") {
				fields := strings.Fields(require)
				if len(fields) >= 2 && fields[0] == name {
					files["go.work"] += fmt.Sprintf("replace %s %s => %q\n", name, fields[1], path)
					break
				}
			}
		}
	}
	err = fs.WalkDir(template, "template", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := template.ReadFile(name)
		if err != nil {
			return err
		}
		files[strings.TrimPrefix(name, "template/")] = strings.ReplaceAll(string(data), imported, module)
		return nil
	})
	if err != nil {
		return err
	}
	for name, data := range files {
		file := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, []byte(data), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// goMod turns the engine's go.mod into the game's: the same requirements
// plus the engine, without its tools.
func goMod(mod, module, version string) string {
	mod = strings.Replace(mod, "module "+engine, "module "+module, 1)
	if i := strings.Index(mod, "\ntool ("); i >= 0 {
		end := i + strings.Index(mod[i:], "\n)\n") + len("\n)\n")
		mod = mod[:i] + mod[end:]
	}
	return strings.Replace(mod, "require (\n", "require (\n\t"+engine+" "+version+"\n", 1)
}
