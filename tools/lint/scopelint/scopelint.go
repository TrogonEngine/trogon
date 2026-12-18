// Package scopelint defines an analyzer that keeps world-scoped data off
// plugins and the App (docs/blueprint/07-world-scenes-serialization.md,
// "Worlds and Scopes"): one process holds several worlds at once, so a
// plugin that keeps one world's entities, clock or physics on itself mixes
// worlds up. World-scoped state lives in world resources, made by the
// plugin's world hooks.
//
// # World-scoped types
//
// A type is world-scoped when its declaration's doc comment carries the
// directive //god3:world on a line of its own:
//
//	// Store is one world's entity storage.
//	//
//	//god3:world
//	type Store interface { ... }
//
// The mark travels to importing packages as an analysis fact.
//
// A type marked //god3:scope is a scope itself (core.App, core.World):
// a reference to one holds no data of its own, so the lint does not look
// inside it.
//
// # What it reports
//
// A field of a plugin, or of core.App, whose type holds a world-scoped
// type: directly, through pointers, slices, arrays, maps and channels, or
// in a field of a struct it holds, at any depth. A plugin is a named
// struct type under plugins/, game/, cmd/ or the editor's studio/ in any
// module (composition roots and their example games define plugins too,
// and Studio is the editor's own plugin) whose pointer has the
// methods ID() string and Build(*core.App) error. Test files are not
// checked.
//
// # Borrowed fields
//
// A field that holds world data only while one of the plugin's systems
// runs, set at its start and cleared before it returns (the physics step's
// scratch state, say), says so with //god3:borrowed in its doc or line
// comment.
//
// # Allowlist
//
// allow.txt, embedded in the analyzer, names the few fields that hold
// world data while the move to world scope is still to come. Each entry
// names a type's field and gives a reason.
package scopelint

import (
	_ "embed"
	"go/ast"
	"go/types"
	"strings"

	"github.com/trogonengine/trogon/tools/lint/internal/check"
	"golang.org/x/tools/go/analysis"
)

// Analyzer is the scope lint analyzer.
var Analyzer = &analysis.Analyzer{
	Name:      "scopelint",
	Doc:       "report world-scoped data held by a plugin or the App",
	URL:       "https://github.com/trogonengine/trogon/blob/main/docs/blueprint/07-world-scenes-serialization.md",
	Run:       run,
	FactTypes: []analysis.Fact{new(WorldScoped), new(Scope)},
}

// WorldScoped is the fact that a type is world-scoped.
type WorldScoped struct{}

// AFact implements analysis.Fact.
func (*WorldScoped) AFact() {}

func (*WorldScoped) String() string { return "world-scoped" }

// Scope is the fact that a type is a scope (see the package comment).
type Scope struct{}

// AFact implements analysis.Fact.
func (*Scope) AFact() {}

func (*Scope) String() string { return "scope" }

//go:embed allow.txt
var allowText string

// allowed reports whether allow.txt lists field of type typ of package pkg.
func allowed(pkg, typ, field string) bool {
	want := typ + "." + field
	for line := range strings.Lines(allowText) {
		f := strings.Fields(line)
		if len(f) >= 3 && !strings.HasPrefix(f[0], "#") && f[0] == pkg && f[1] == want {
			return true
		}
	}
	return false
}

// InScope reports whether the plugins of the package with import path path
// are checked.
func InScope(path string) bool {
	return check.InProject(path, "plugins") || check.InProject(path, "game") || check.InProject(path, "cmd") || check.InProject(path, "studio")
}

const corePath = check.Core

func run(pass *analysis.Pass) (any, error) {
	files := check.SourceFiles(pass)
	exportMarks(pass, files)

	for _, f := range files {
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gd.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				named, ok := pass.TypesInfo.Defs[ts.Name].Type().(*types.Named)
				if !ok {
					continue
				}
				if (pass.Pkg.Path() == corePath && ts.Name.Name == "App") || (InScope(pass.Pkg.Path()) && isPlugin(named)) {
					checkHolder(pass, ts, named)
				}
			}
		}
	}
	return nil, nil
}

// exportMarks exports the WorldScoped fact for every type of the package
// whose doc comment carries //god3:world.
func exportMarks(pass *analysis.Pass, files []*ast.File) {
	for _, f := range files {
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gd.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				doc := ts.Doc
				if doc == nil && len(gd.Specs) == 1 {
					doc = gd.Doc
				}
				if hasDirective(doc, "world") {
					pass.ExportObjectFact(pass.TypesInfo.Defs[ts.Name], &WorldScoped{})
				}
				if hasDirective(doc, "scope") {
					pass.ExportObjectFact(pass.TypesInfo.Defs[ts.Name], &Scope{})
				}
			}
		}
	}
}

func hasDirective(cg *ast.CommentGroup, name string) bool {
	if cg == nil {
		return false
	}
	want := "//god3:" + name
	for _, c := range cg.List {
		if c.Text == want || strings.HasPrefix(c.Text, want+" ") {
			return true
		}
	}
	return false
}

// isPlugin reports whether *named has ID() string and Build(*core.App)
// error.
func isPlugin(named *types.Named) bool {
	if _, ok := named.Underlying().(*types.Struct); !ok {
		return false
	}
	ms := types.NewMethodSet(types.NewPointer(named))
	id, build := false, false
	for i := range ms.Len() {
		fn, ok := ms.At(i).Obj().(*types.Func)
		if !ok {
			continue
		}
		sig := fn.Type().(*types.Signature)
		switch fn.Name() {
		case "ID":
			id = sig.Params().Len() == 0 && sig.Results().Len() == 1 && types.Identical(sig.Results().At(0).Type(), types.Typ[types.String])
		case "Build":
			build = sig.Params().Len() == 1 && sig.Results().Len() == 1 && isCoreApp(sig.Params().At(0).Type())
		}
	}
	return id && build
}

func isCoreApp(t types.Type) bool {
	p, ok := t.(*types.Pointer)
	if !ok {
		return false
	}
	n, ok := p.Elem().(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == corePath && n.Obj().Name() == "App"
}

// checkHolder reports the fields of the plugin or App ts that hold
// world-scoped data.
func checkHolder(pass *analysis.Pass, ts *ast.TypeSpec, named *types.Named) {
	st, ok := ts.Type.(*ast.StructType)
	if !ok {
		return
	}
	for _, field := range st.Fields.List {
		if hasDirective(field.Doc, "borrowed") || hasDirective(field.Comment, "borrowed") {
			continue
		}
		t := pass.TypesInfo.TypeOf(field.Type)
		path, found := worldPath(pass, t, map[types.Type]bool{})
		if !found {
			continue
		}
		names := []string{}
		for _, n := range field.Names {
			names = append(names, n.Name)
		}
		if len(names) == 0 { // embedded
			names = append(names, embeddedName(t))
		}
		for _, n := range names {
			if allowed(pass.Pkg.Path(), ts.Name.Name, n) {
				continue
			}
			pass.Reportf(field.Pos(),
				"scopelint: %s.%s holds world-scoped %s; keep world state in a world resource made by the plugin's world hooks, or mark a field set only while a system runs //god3:borrowed",
				named.Obj().Name(), n, path)
		}
	}
}

func embeddedName(t types.Type) string {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	if n, ok := t.(*types.Named); ok {
		return n.Obj().Name()
	}
	return t.String()
}

// worldPath reports whether t holds a world-scoped type, and returns it
// with the struct fields that lead to it, as "frameState.clock: core.Clock".
func worldPath(pass *analysis.Pass, t types.Type, seen map[types.Type]bool) (string, bool) {
	if t == nil || seen[t] {
		return "", false
	}
	seen[t] = true
	switch x := t.(type) {
	case *types.Alias:
		return worldPath(pass, types.Unalias(x), seen)
	case *types.Named:
		obj := x.Origin().Obj()
		if pass.ImportObjectFact(obj, new(WorldScoped)) {
			if obj.Pkg() != nil {
				return obj.Pkg().Name() + "." + obj.Name(), true
			}
			return obj.Name(), true
		}
		if pass.ImportObjectFact(obj, new(Scope)) {
			return "", false
		}
		if st, ok := x.Underlying().(*types.Struct); ok {
			for f := range st.Fields() {
				if p, ok := worldPath(pass, f.Type(), seen); ok {
					return obj.Name() + "." + f.Name() + ": " + p, true
				}
			}
			return "", false
		}
		return worldPath(pass, x.Underlying(), seen)
	case *types.Pointer:
		return worldPath(pass, x.Elem(), seen)
	case *types.Slice:
		return worldPath(pass, x.Elem(), seen)
	case *types.Array:
		return worldPath(pass, x.Elem(), seen)
	case *types.Chan:
		return worldPath(pass, x.Elem(), seen)
	case *types.Map:
		if p, ok := worldPath(pass, x.Key(), seen); ok {
			return p, true
		}
		return worldPath(pass, x.Elem(), seen)
	case *types.Struct:
		for f := range x.Fields() {
			if p, ok := worldPath(pass, f.Type(), seen); ok {
				return "struct{" + f.Name() + "}: " + p, true
			}
		}
	}
	return "", false
}
