package project

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"
	"uuid"

	"github.com/trogonengine/trogon/content/mods/scripting"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
)

// Keep controller paths portable, relative to the project, and separate
// from editor tools and mod handlers.
func validScript(file string) bool {
	return fs.ValidPath(file) && path.Dir(file) == "scripts" && strings.HasSuffix(file, ".tmod") &&
		len(file) <= core.MaxTextLen && !strings.HasPrefix(path.Base(file), ".") &&
		!strings.ContainsAny(file, "\\:*?\"<>|") && !strings.ContainsFunc(file, unicode.IsControl)
}

func scriptRoot(dir string, create bool) (*os.Root, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	if create {
		err = root.Mkdir("scripts", 0755)
		if err != nil && !errors.Is(err, fs.ErrExist) {
			root.Close()
			return nil, err
		}
	}
	st, err := root.Lstat("scripts")
	if err == nil && !st.IsDir() {
		err = errors.New("scripts must be a project folder")
	}
	if err != nil {
		root.Close()
		return nil, err
	}
	return root, nil
}

// EntityScripts lists the project's selectable controller files.
func EntityScripts(dir string) ([]string, error) {
	root, err := scriptRoot(dir, false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), "scripts")
	if err != nil {
		return nil, err
	}
	var files []string
	for _, entry := range entries {
		file := "scripts/" + entry.Name()
		if entry.Type().IsRegular() && validScript(file) {
			files = append(files, file)
		}
	}
	return files, nil
}

// CreateEntityScript writes a new, editable controller without replacing a
// file already in the project. The lift is relative to its authored height.
func CreateEntityScript(dir, name string) (string, error) {
	name = strings.TrimSuffix(strings.TrimSpace(name), ".tmod")
	file := "scripts/" + name + ".tmod"
	if name == "" || !validScript(file) {
		return "", errors.New("give the script a file name without a folder")
	}
	root, err := scriptRoot(dir, true)
	if err != nil {
		return "", err
	}
	defer root.Close()
	if err := createFile(root, filepath.FromSlash(file), liftSource); err != nil {
		return "", err
	}
	return file, nil
}

//go:embed template/lift/scripts/lift.tmod
var liftSource []byte

// EntityScriptSource reads a bounded controller file from scripts/ using
// the same path rules in the Inspector, the game and the build pipeline.
func EntityScriptSource(dir, file string) ([]byte, error) {
	if !validScript(file) {
		return nil, fmt.Errorf("expected scripts/name.tmod, got %q", file)
	}
	root, err := scriptRoot(dir, false)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	defer root.Close()
	name := filepath.FromSlash(file)
	st, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s must be a regular file", file)
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	source, err := io.ReadAll(io.LimitReader(f, scripting.MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(source) > scripting.MaxBytes {
		return nil, fmt.Errorf("%s exceeds 16 KiB", file)
	}
	return source, nil
}

// ReadEntityScript compiles one controller. Nothing is run while reading.
func ReadEntityScript(dir, file string) (*scripting.EntityScript, error) {
	source, err := EntityScriptSource(dir, file)
	if err != nil {
		return nil, err
	}
	script, err := scripting.CompileEntity(source)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	return script, nil
}

type sceneScript struct {
	id      uuid.UUID
	file    string
	program *scripting.EntityScript
}

// ScriptLoadError identifies the link that prevented a scene from starting.
// Initializing is true when the file compiled but attaching the instance failed.
type ScriptLoadError struct {
	Entity       uuid.UUID
	File         string
	Initializing bool
	Err          error
}

func (e *ScriptLoadError) Error() string {
	return fmt.Sprintf("entity %s: %v", e.Entity, e.Err)
}

func (e *ScriptLoadError) Unwrap() error { return e.Err }

// Collect after prefab expansion. Each file is read once per scene load,
// so two instances always see the same program, with independent variables.
func readSceneScripts(dir string, st world.Store) ([]sceneScript, error) {
	if _, ok := st.Types().ByID(gameplay.ScriptComponentID); !ok {
		return nil, nil
	}
	cache := map[string]*scripting.EntityScript{}
	var scripts []sceneScript
	for i := range st.Len() {
		h := st.At(i)
		link, ok := st.Get(h, gameplay.ScriptComponentID).(*gameplay.Script)
		if !ok {
			continue
		}
		id, file := st.ID(h), link.File.String()
		if !st.Has(h, world.TransformComponentID) {
			return nil, &ScriptLoadError{Entity: id, File: file, Err: fmt.Errorf("%s needs a transform", file)}
		}
		if cache[file] == nil {
			p, err := ReadEntityScript(dir, file)
			if err != nil {
				return nil, &ScriptLoadError{Entity: id, File: file, Err: err}
			}
			cache[file] = p
		}
		scripts = append(scripts, sceneScript{id, file, cache[file]})
	}
	return scripts, nil
}

func bindScripts(b *scripting.Bindings, scripts []sceneScript) error {
	for _, s := range scripts {
		if err := b.Attach(s.id, s.program); err != nil {
			return &ScriptLoadError{Entity: s.id, File: s.file, Initializing: true, Err: fmt.Errorf("%s: %w", s.file, err)}
		}
	}
	return nil
}
