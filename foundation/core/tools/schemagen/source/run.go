package source

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/tools/schemagen/schemalock"
)

// Run generates the package and updates its lock. A nonzero first ID
// reserves the game namespace. Zero keeps the namespace in the lock.
func Run(dir, lockPath, out string, first uint32) error {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	root, module, err := findModule(dir)
	if err != nil {
		return err
	}
	if lockPath == "" {
		lockPath = filepath.Join(root, "schema.lock")
	} else if !filepath.IsAbs(lockPath) {
		lockPath = filepath.Join(dir, lockPath)
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return err
	}
	pkg := path.Join(module, filepath.ToSlash(rel))

	info, err := Parse(os.DirFS(dir), out)
	if err != nil {
		return err
	}
	if len(info.comps) == 0 {
		return fmt.Errorf("%s: no %s structs found", pkg, directive)
	}

	// The registry runs every check a schema gets at run time.
	var reg core.SchemaRegistry
	var errs []error
	srcs := make([]schemalock.Source, 0, len(info.comps))
	for _, c := range info.comps {
		if err := reg.Register(c.schema); err != nil {
			errs = append(errs, fmt.Errorf("%s: %s: %w", c.file, c.goName, err))
		}
		srcs = append(srcs, schemalock.Source{Schema: c.schema, GoType: c.goName})
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}

	lf, err := schemalock.Load(lockPath)
	if err != nil {
		return err
	}
	switch {
	case first == 0:
	case lf.FirstID == 0 && len(lf.Components) > 0:
		return fmt.Errorf("%s: schema.lock (%s) already issues engine IDs; a game namespace needs its own lock", pkg, lockPath)
	case lf.FirstID != 0 && lf.FirstID != first:
		return fmt.Errorf("%s: schema.lock (%s) starts the game namespace at %d; -first %d cannot move it", pkg, lockPath, lf.FirstID, first)
	default:
		lf.FirstID = first
	}
	info.firstID = lf.FirstID
	if info.firstID != 0 {
		// The registry checks the game boundary exactly as at run time.
		reg = core.SchemaRegistry{}
		schemas := make([]core.ComponentSchema, len(info.comps))
		for i, c := range info.comps {
			schemas[i] = c.schema
		}
		if err := reg.RegisterGame(core.ComponentID(info.firstID), schemas...); err != nil {
			return fmt.Errorf("%s: %w", pkg, err)
		}
	}
	if err := lf.Update(pkg, srcs); err != nil {
		return fmt.Errorf("%s: schema.lock (%s) refuses this change:\n%w", pkg, lockPath, err)
	}

	src, err := info.Generate()
	if err != nil {
		return err
	}
	if err := writeIfChanged(filepath.Join(dir, out), src); err != nil {
		return err
	}
	return writeIfChanged(lockPath, lf.Marshal())
}

// Generate returns the same Go source used by the command line generator.
func (info *Package) Generate() ([]byte, error) {
	seen := map[string]bool{}
	var files []string
	for _, c := range info.comps {
		if !seen[c.file] {
			seen[c.file] = true
			files = append(files, c.file)
		}
	}
	return generate(info, strings.Join(files, ", "))
}

// findModule walks up from dir to go.mod and returns its directory and
// module path.
func findModule(dir string) (root, module string, err error) {
	for d := dir; ; d = filepath.Dir(d) {
		b, err := os.ReadFile(filepath.Join(d, "go.mod"))
		if err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				if m, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
					return d, strings.Trim(strings.TrimSpace(m), `"`), nil
				}
			}
			return "", "", fmt.Errorf("%s/go.mod has no module line", d)
		}
		if filepath.Dir(d) == d {
			return "", "", fmt.Errorf("no go.mod above %s", dir)
		}
	}
}

func writeIfChanged(name string, b []byte) error {
	old, err := os.ReadFile(name)
	if err == nil && bytes.Equal(old, b) {
		return nil
	}
	return os.WriteFile(name, b, 0o644)
}
