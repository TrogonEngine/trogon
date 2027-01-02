package livego

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/preview/gotool"
	"github.com/trogonengine/trogon/content/plugin"
)

type sourceFile struct {
	data      []byte
	set       *token.FileSet
	tree      *ast.File
	functions map[string]*ast.FuncDecl
}

func readSource(file, name string) (*sourceFile, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	set := token.NewFileSet()
	tree, err := parser.ParseFile(set, file, data, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	functions := make(map[string]*ast.FuncDecl)
	for _, d := range tree.Decls {
		if decl, ok := d.(*ast.GenDecl); ok && decl.Tok == token.IMPORT {
			continue
		}
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Body == nil || fn.Name.Name == "main" || fn.Name.Name == "init" || fn.Name.Name == "_" {
			return nil, fmt.Errorf("livego: %s must contain only imports and named functions", file)
		}
		if functions[fn.Name.Name] != nil {
			return nil, fmt.Errorf("livego: duplicate function %s in %s", fn.Name, file)
		}
		functions[fn.Name.Name] = fn
	}
	if functions[name] == nil || functions[name].Type.TypeParams != nil || strings.ContainsAny(file, "\r\n") {
		return nil, fmt.Errorf("livego: expected a non-generic function %s in %s", name, file)
	}
	for _, spec := range tree.Imports {
		if spec.Name != nil && (spec.Name.Name == "." || spec.Name.Name == "_") {
			return nil, fmt.Errorf("livego: use a named import for %s", spec.Path.Value)
		}
	}
	return &sourceFile{data, set, tree, functions}, nil
}

// Only package names are needed for lexical resolution. Go list understands
// module replacements and packages whose names differ from their paths.
type imports map[string]*types.Package

func (m imports) Import(path string) (*types.Package, error) {
	if pkg := m[path]; pkg != nil {
		return pkg, nil
	}
	return nil, fmt.Errorf("livego: unresolved import %q", path)
}

func (f *sourceFile) packages(ctx context.Context, dir string) (imports, gotool.Packages, error) {
	var paths []string
	for _, spec := range f.tree.Imports {
		name, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			return nil, nil, err
		}
		paths = append(paths, name)
	}
	graph, err := gotool.List(ctx, dir, paths...)
	if err != nil {
		return nil, nil, &gotool.Unresolved{Err: err, Inputs: gotool.ResolveMissing(ctx, dir, paths)}
	}
	packages := imports{}
	for _, id := range paths {
		name := path.Base(id)
		if pkg := graph[id]; pkg != nil && pkg.Name != "" {
			name = pkg.Name
		}
		packages[id] = types.NewPackage(id, name)
		packages[id].MarkComplete()
	}
	return packages, graph, nil
}

// Follow references, including functions used as values. A local shadow or
// selector with the same spelling is not a reference to a file-level helper.
// Ignore type errors here. Only the selected worker is compiled and checked
// by Go, so a broken sibling does not invalidate it.
func (f *sourceFile) reachable(name string, packages imports) (map[string]*ast.FuncDecl, map[string]string) {
	info := &types.Info{Uses: make(map[*ast.Ident]types.Object)}
	cfg := types.Config{Importer: packages, Error: func(error) {}}
	pkg, _ := cfg.Check(f.tree.Name.Name, f.set, []*ast.File{f.tree}, info)
	selected := make(map[string]*ast.FuncDecl)
	used := make(map[string]string)
	var visit func(string)
	visit = func(name string) {
		if selected[name] != nil {
			return
		}
		fn := f.functions[name]
		selected[name] = fn
		ast.Inspect(fn, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				switch obj := info.Uses[id].(type) {
				case *types.PkgName:
					used[obj.Name()] = obj.Imported().Path()
				case *types.Func:
					if obj.Parent() == pkg.Scope() && f.functions[obj.Name()] != nil {
						visit(obj.Name())
					}
				}
			}
			return true
		})
	}
	visit(name)
	return selected, used
}

func program(ctx context.Context, file, name string) (plugin.LiveSource, error) {
	f, err := readSource(file, name)
	if err != nil {
		return plugin.LiveSource{}, err
	}
	packages, graph, err := f.packages(ctx, filepath.Dir(file))
	if err != nil {
		return plugin.LiveSource{}, err
	}
	selected, used := f.reachable(name, packages)
	worker := "_trogonWorker"
	for selected[worker] != nil || used[worker] != "" {
		worker += "_"
	}
	var out bytes.Buffer
	fmt.Fprintf(&out, "package main\nimport %s %q\n", worker, "github.com/trogonengine/trogon/content/plugin/livego")
	for _, alias := range slices.Sorted(maps.Keys(used)) {
		fmt.Fprintf(&out, "import %s %q\n", alias, used[alias])
	}
	fmt.Fprintf(&out, "func main() { if err := %s.Serve(%s); err != nil { panic(err) } }\n", worker, name)

	// Preserve real source positions for diagnostics but leave those positions
	// out of the fingerprint. Adding lines in a sibling must not restart us.
	hash := sha256.New()
	hash.Write(out.Bytes())
	for _, id := range slices.Sorted(maps.Keys(selected)) {
		fn := selected[id]
		start := f.set.PositionFor(fn.Pos(), false)
		end := f.set.PositionFor(fn.End(), false)
		body := f.data[start.Offset:end.Offset]
		fmt.Fprintf(&out, "//line %s:%d:%d\n", file, start.Line, start.Column)
		out.Write(body)
		out.WriteByte('\n')
		hash.Write(body)
		hash.Write([]byte{0})
	}
	dirs, err := helperInputs(ctx, hash, graph, slices.Collect(maps.Values(used)), filepath.Dir(file))
	if err != nil {
		return plugin.LiveSource{}, err
	}
	return plugin.LiveSource{Source: out.Bytes(), Fingerprint: [32]byte(hash.Sum(nil)), Packages: dirs}, nil
}
