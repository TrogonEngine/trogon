// Command schemagen generates component schemas, field accessors, state
// hashers and serializers from schema tags, and keeps schema.lock (blueprint
// §4.1, §7). Nothing in the engine reflects over components at run time:
// everything it needs comes from this tool's output, which is checked in.
//
// Run it with go generate from the package that defines components:
//
//	//go:generate go run github.com/trogonengine/trogon/tools/schemagen
//
// A component is a struct whose doc comment has a directive line, and each
// of whose fields has a god3 tag:
//
//	// Door is a door that opens and closes.
//	//
//	//god3:component name=example.door id=1 version=1
//	type Door struct {
//	    Position mgl32.Vec3 `god3:"id=1,name=position,class=authored,unit=m"`
//	    Open     float32    `god3:"id=2,name=open,class=runtime,min=0,max=1"`
//	}
//
// Directive keys: name (stable dotted name), id (stable component ID),
// version (bumped whenever a persisted field changes). Tag keys: id (stable
// field ID), name (stable snake_case name), class (authored, editor,
// runtime or derived), and optionally min, max, unit, and kind=quat for a
// [4]float32 quaternion. Field types: bool, sized integers, float32,
// float64, [2|3|4]float32, mgl32.Vec2/Vec3/Vec4/Quat, uuid.UUID, and named
// types of the package over any of these.
//
// For each component the tool writes, into schema_gen.go: an ID constant, a
// Schema method, GetField and SetField (what the command bus uses through
// the world plugin), HashState (the generated state hasher), and
// AppendState and DecodeState (the one serializer, with persistence classes
// enforced), plus RegisterSchemas for the package.
//
// It then updates schema.lock, by default at the module root, and fails
// without writing anything if an ID is reused or a persisted layout changed
// without a version bump (see package schemalock).
//
// Flags:
//
//	-lock path   the lock file (default: schema.lock at the module root)
//	-out name    the generated file (default: schema_gen.go)
//	-dir path    the package directory (default: the current directory)
package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/tools/schemagen/schemalock"
)

func main() {
	lock := flag.String("lock", "", "schema.lock path (default: at the module root)")
	out := flag.String("out", "schema_gen.go", "generated file name, in the package directory")
	dir := flag.String("dir", ".", "package directory")
	flag.Parse()
	if err := run(*dir, *lock, *out); err != nil {
		fmt.Fprintln(os.Stderr, "schemagen:", err)
		os.Exit(1)
	}
}

// run generates the package in dir and updates the lock.
func run(dir, lockPath, out string) error {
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

	info, err := parseDir(dir, out)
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
	if err := lf.Update(pkg, srcs); err != nil {
		return fmt.Errorf("%s: schema.lock (%s) refuses this change:\n%w", pkg, lockPath, err)
	}

	src, err := generate(info, describeSource(info))
	if err != nil {
		return err
	}
	if err := writeIfChanged(filepath.Join(dir, out), src); err != nil {
		return err
	}
	return writeIfChanged(lockPath, lf.Marshal())
}

func describeSource(info *pkgInfo) string {
	seen := map[string]bool{}
	var files []string
	for _, c := range info.comps {
		if !seen[c.file] {
			seen[c.file] = true
			files = append(files, c.file)
		}
	}
	return strings.Join(files, ", ")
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
