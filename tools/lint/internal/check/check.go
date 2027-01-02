// Package check holds helpers shared by the project analyzers.
package check

import (
	"go/ast"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/analysis"
)

// Import paths used for type identity and project boundaries. The
// organization also hosts independent forks, which are not the project.
const (
	Org    = "github.com/trogonengine/"
	Engine = Org + "trogon/"
	Core   = Engine + "core"
)

// folders are the engine folders with a layout of their own: a rule for
// "cmd" covers editor/cmd as well as cmd.
var folders = []string{
	"agents", "animation", "assets", "characters", "core", "diagnostics", "editor", "effects",
	"mixer", "mods", "navigation", "physics", "playtest", "procedural", "render", "text", "ui", "worlds",
}

// InProject checks first-party import paths by whole module and directory
// names. Pass "" for the entire project. Generated test mains are excluded.
func InProject(path, dir string) bool {
	if !strings.HasPrefix(path, Org) || strings.HasSuffix(path, ".test") {
		return false
	}
	mod, rel, _ := strings.Cut(strings.TrimPrefix(path, Org), "/")
	if mod != "trogon" && mod != "waterworks" {
		return false
	}
	if folder, rest, _ := strings.Cut(rel, "/"); mod == "trogon" && slices.Contains(folders, folder) {
		mod, rel = folder, rest
	}
	if dir == "" || Under(rel, dir) {
		return true
	}
	if dir != "plugins" {
		return false
	}
	// Plugin rules follow the implementation, including helpers below
	// the plugin root. The SDK reference scene, generators and commands
	// stay outside this category when hosted alongside a plugin.
	// The embedded typefaces moved from SDK assets/fonts to text/fonts.
	// They are assets, not a plugin, and still belong to the project.
	if mod == "text" && rel == "fonts" {
		return false
	}
	if mod == "render" && (Under(rel, "testscene") || Under(rel, "shapes") || Under(rel, "film")) || mod == "mixer" && Under(rel, "audio3d") {
		return false
	}
	switch mod {
	case "assets", "render", "physics", "animation", "navigation", "mixer", "diagnostics", "effects", "text":
		return !Under(rel, "tools") && !Under(rel, "cmd")
	case "core":
		return Under(rel, "store")
	case "agents":
		return Under(rel, "agentapi")
	case "editor":
		return Under(rel, "ui")
	}
	return false
}

// IsTestFile reports whether f is a _test.go file. The analyzers skip test
// files: tests may use fmt, channels, wall-clock time and package-level
// tables freely.
func IsTestFile(pass *analysis.Pass, f *ast.File) bool {
	return strings.HasSuffix(pass.Fset.File(f.Pos()).Name(), "_test.go")
}

// SourceFiles returns the package's files that are not test files.
func SourceFiles(pass *analysis.Pass) []*ast.File {
	var out []*ast.File
	for _, f := range pass.Files {
		if !IsTestFile(pass, f) {
			out = append(out, f)
		}
	}
	return out
}

// HasMarker reports whether a non-test file of the package carries the
// directive comment //god3:<name> above its package clause, on a line of
// its own. Directives are not part of the package documentation, so the
// marker can sit at the end of the package comment without showing up in
// it:
//
//	// Package vec holds the engine's batch math kernels.
//	//
//	//god3:hot
//	package vec
func HasMarker(pass *analysis.Pass, name string) bool {
	want := "//god3:" + name
	for _, f := range SourceFiles(pass) {
		for _, cg := range f.Comments {
			if cg.Pos() > f.Package {
				break
			}
			for _, c := range cg.List {
				if c.Text == want || strings.HasPrefix(c.Text, want+" ") {
					return true
				}
			}
		}
	}
	return false
}

// Under reports whether path is dir or inside it, by whole path elements.
func Under(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, dir+"/")
}

// IsPkgFunc reports whether obj is a package-level function of package pkg
// with one of the given names, or with any name if none are given.
func IsPkgFunc(obj types.Object, pkg string, names ...string) bool {
	fn, ok := obj.(*types.Func)
	if !ok || fn == nil || fn.Pkg() == nil || fn.Pkg().Path() != pkg {
		return false
	}
	if fn.Type().(*types.Signature).Recv() != nil {
		return false
	}
	for _, n := range names {
		if fn.Name() == n {
			return true
		}
	}
	return len(names) == 0
}

// NamedIs reports whether t, after removing aliases and one level of
// pointer, is the named type pkg.name.
func NamedIs(t types.Type, pkg, name string) bool {
	t = types.Unalias(t)
	if p, ok := t.(*types.Pointer); ok {
		t = types.Unalias(p.Elem())
	}
	n, ok := t.(*types.Named)
	if !ok {
		return false
	}
	o := n.Obj()
	return o.Name() == name && o.Pkg() != nil && o.Pkg().Path() == pkg
}

// Builtin returns the name of the builtin function call calls, or "".
func Builtin(info *types.Info, call *ast.CallExpr) string {
	id, ok := ast.Unparen(call.Fun).(*ast.Ident)
	if !ok {
		return ""
	}
	if b, ok := info.Uses[id].(*types.Builtin); ok {
		return b.Name()
	}
	return ""
}

// IsMap reports whether t's underlying type is a map.
func IsMap(t types.Type) bool {
	if t == nil {
		return false
	}
	_, ok := t.Underlying().(*types.Map)
	return ok
}

// IsChan reports whether t's underlying type is a channel.
func IsChan(t types.Type) bool {
	if t == nil {
		return false
	}
	_, ok := t.Underlying().(*types.Chan)
	return ok
}
