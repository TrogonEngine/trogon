package project

import (
	"errors"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/tools/schemagen/source"
)

// ComponentSet is a static snapshot. Reading project sources never runs
// package initializers, go generate, a compiler or a user-provided command.
type ComponentSet struct {
	definitions []world.EditorComponent
	packages    []componentPackage
	groups      map[core.ComponentID]map[core.FieldID]string
}

type componentPackage struct {
	dir    string
	source *source.Package
	names  []string
}

// FieldGroup returns the enclosing Go record path for a nested field.
func (c ComponentSet) FieldGroup(id core.ComponentID, f core.FieldID) string { return c.groups[id][f] }

func (c ComponentSet) Len() int { return len(c.definitions) }
func (c ComponentSet) Register(a *core.App) error {
	return world.RegisterEditorComponents(a, firstGameID, c.definitions)
}

// ScanComponents discovers tagged components under components/, including
// hand-written packages. It ignores tests, generated output and symlinks.
func ScanComponents(dir string) (ComponentSet, error) {
	var set ComponentSet
	root, err := os.OpenRoot(dir)
	if err != nil {
		return set, err
	}
	defer root.Close()
	info, err := root.Lstat(ComponentDir)
	if errors.Is(err, fs.ErrNotExist) {
		return set, nil
	}
	if err != nil {
		return set, err
	}
	if !info.IsDir() {
		return set, fmt.Errorf("%s must be a project directory", ComponentDir)
	}
	files := root.FS()
	var folders []string
	seen := 0
	err = fs.WalkDir(files, ComponentDir, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), "_") || slices.Contains([]string{"vendor", "node_modules", "testdata"}, d.Name()) {
				return fs.SkipDir
			}
			if _, err := fs.Stat(files, path.Join(name, "go.mod")); err == nil {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || d.Name() == "schema_gen.go" {
			return nil
		}
		seen++
		info, err := d.Info()
		if err != nil {
			return err
		}
		if seen > maxGoFiles || info.Size() > maxGoFileBytes {
			return fmt.Errorf("%s exceeds Go source scan limits", name)
		}
		folders = append(folders, path.Dir(name))
		return nil
	})
	if err != nil {
		return ComponentSet{}, err
	}
	slices.Sort(folders)
	var reg core.SchemaRegistry
	for _, folder := range slices.Compact(folders) {
		sub, err := fs.Sub(files, folder)
		if err != nil {
			return ComponentSet{}, err
		}
		pkg, err := source.Parse(sub, "schema_gen.go")
		if err != nil {
			return ComponentSet{}, fmt.Errorf("%s: %w", folder, err)
		}
		defs, err := pkg.Declarations()
		if err != nil {
			return ComponentSet{}, fmt.Errorf("%s: %w", folder, err)
		}
		if len(defs) == 0 {
			continue
		}
		part := componentPackage{dir: folder, source: pkg}
		for _, d := range defs {
			part.names = append(part.names, d.Type)
			if err := reg.RegisterGame(firstGameID, d.Schema); err != nil {
				return ComponentSet{}, fmt.Errorf("%s: %w", folder, err)
			}
			if len(d.Groups) > 0 {
				if set.groups == nil {
					set.groups = make(map[core.ComponentID]map[core.FieldID]string)
				}
				set.groups[d.Schema.ID] = d.Groups
			}
			rec := world.EditorComponent{Schema: d.Schema}
			for i := range d.Schema.Fields {
				f := &d.Schema.Fields[i]
				v, err := componentDefault(f, d.Defaults[f.ID])
				if err == nil {
					err = f.ValidateValue(v)
				}
				if err != nil {
					return ComponentSet{}, fmt.Errorf("%s: %s.%s default: %w", folder, d.Type, f.Name, err)
				}
				rec.Defaults = append(rec.Defaults, v)
			}
			set.definitions = append(set.definitions, rec)
		}
		set.packages = append(set.packages, part)
	}
	return set, nil
}

// Read the Go zero value or a literal passed to world.Define. Expressions
// requiring evaluation are diagnosed instead of silently changing defaults.
func componentDefault(f *core.FieldSchema, x ast.Expr) (core.Value, error) {
	if x == nil {
		switch f.Kind {
		case core.KindBool:
			return core.BoolValue(false), nil
		case core.KindInt:
			return core.IntValue(0), nil
		case core.KindUint:
			return core.UintValue(0), nil
		case core.KindFloat32:
			return core.Float32Value(0), nil
		case core.KindFloat64:
			return core.Float64Value(0), nil
		case core.KindVec2:
			return core.Vec2Value([2]float32{}), nil
		case core.KindVec3:
			return core.Vec3Value([3]float32{}), nil
		case core.KindVec4:
			return core.Vec4Value([4]float32{}), nil
		case core.KindQuat:
			return core.QuatValue([4]float32{}), nil
		case core.KindUUID:
			return core.UUIDValue(uuid.UUID{}), nil
		case core.KindText:
			return core.TextValue(0), nil
		case core.KindArray:
			a, err := core.NewArray(f.Element, nil)
			return core.ArrayValue(a), err
		}
	}
	if lit, ok := x.(*ast.CompositeLit); ok {
		if len(lit.Elts) == 0 {
			return componentDefault(f, nil)
		}
		var parts []string
		for _, el := range lit.Elts {
			v, err := literalNumber(el)
			if err != nil {
				return core.Value{}, err
			}
			parts = append(parts, v)
		}
		return world.ParseJSONValue(f, []byte("["+strings.Join(parts, ",")+"]"))
	}
	if id, ok := x.(*ast.Ident); ok && (id.Name == "true" || id.Name == "false") {
		return world.ParseJSONValue(f, []byte(id.Name))
	}
	raw, err := literalNumber(x)
	if err != nil {
		return core.Value{}, err
	}
	return world.ParseJSONValue(f, []byte(raw))
}

func literalNumber(x ast.Expr) (string, error) {
	sign := ""
	if op, ok := x.(*ast.UnaryExpr); ok && (op.Op == token.SUB || op.Op == token.ADD) {
		if op.Op == token.SUB {
			sign = "-"
		}
		x = op.X
	}
	if lit, ok := x.(*ast.BasicLit); ok {
		switch lit.Kind {
		case token.INT:
			n := constant.MakeFromLiteral(lit.Value, token.INT, 0)
			if n.Kind() == constant.Int {
				return sign + n.ExactString(), nil
			}
		case token.FLOAT:
			n, err := strconv.ParseFloat(lit.Value, 64)
			if err == nil {
				return sign + strconv.FormatFloat(n, 'g', -1, 64), nil
			}
		}
	}
	return "", errors.New("use a literal value in world.Define so Studio can read it")
}

// Same compares only what affects the Inspector. Changes to the body of
// a Go rule alone do not invalidate any editor state.
func (c ComponentSet) Same(old ComponentSet) bool {
	return slices.EqualFunc(c.definitions, old.definitions, func(a, b world.EditorComponent) bool {
		x, y := a.Schema, b.Schema
		return x.ID == y.ID && maps.Equal(c.groups[x.ID], old.groups[y.ID]) && x.Name == y.Name && x.Version == y.Version && x.Doc == y.Doc &&
			slices.Equal(x.Fields, y.Fields) && slices.Equal(a.Defaults, b.Defaults)
	})
}

func (c ComponentSet) CheckPresent(old ComponentSet) error {
	for _, d := range old.definitions {
		if !slices.ContainsFunc(c.definitions, func(next world.EditorComponent) bool { return next.Schema.ID == d.Schema.ID }) {
			return fmt.Errorf("%s was removed. Reopen the project to unload it", d.Schema.Name)
		}
	}
	return nil
}
