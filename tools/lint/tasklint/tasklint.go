// Package tasklint defines an analyzer that bans naked go statements
// outside core/ (docs/blueprint/05-concurrency.md, section 5.6, rule 1):
// every goroutine starts through a plugin-owned core.TaskGroup, so it is
// named, labelled for pprof, bound to a context, recovers from panics and
// is waited for at shutdown.
//
// # Which packages
//
// Every engine and game package except the runtime kernel and its helpers,
// which implement TaskGroup and the worker pool. The contracts, tools and
// world plugin share the kernel module but remain in scope. Tests may
// start goroutines directly since they never ship.
//
// # Allowlist
//
// allow.txt, embedded in the analyzer, names the functions whose go
// statements are accepted, each with a reason. It is empty today.
package tasklint

import (
	_ "embed"
	"go/ast"
	"strings"

	"github.com/trogonengine/trogon/tools/lint/internal/check"
	"golang.org/x/tools/go/analysis"
)

// Analyzer is the task lint analyzer.
var Analyzer = &analysis.Analyzer{
	Name: "tasklint",
	Doc:  "report go statements outside core/; start goroutines through core.TaskGroup",
	URL:  "https://github.com/trogonengine/trogon/blob/main/docs/blueprint/05-concurrency.md",
	Run:  run,
}

//go:embed allow.txt
var allowText string

// allowed reports whether allow.txt lists function fn of package pkg.
func allowed(pkg, fn string) bool {
	for line := range strings.Lines(allowText) {
		f := strings.Fields(line)
		if len(f) >= 3 && !strings.HasPrefix(f[0], "#") && f[0] == pkg && f[1] == fn {
			return true
		}
	}
	return false
}

// InScope reports whether the package with import path path is checked.
func InScope(path string) bool {
	if !check.InProject(path, "") {
		return false
	}
	if !check.Under(path, check.Core) {
		return true
	}
	return check.Under(path, check.Core+"/contracts") || check.Under(path, check.Core+"/world") ||
		check.Under(path, check.Core+"/tools") || check.Under(path, check.Core+"/cmd")
}

func run(pass *analysis.Pass) (any, error) {
	if !InScope(pass.Pkg.Path()) {
		return nil, nil
	}
	for _, f := range check.SourceFiles(pass) {
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			name := funcName(fd)
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				gs, ok := n.(*ast.GoStmt)
				if !ok || allowed(pass.Pkg.Path(), name) {
					return true
				}
				pass.Reportf(gs.Pos(), "tasklint: go statement in %s; start goroutines through a core.TaskGroup (blueprint section 5.6)", name)
				return true
			})
		}
	}
	return nil, nil
}

// funcName returns fd's name as allow.txt spells it: Func, or Type.Method.
func funcName(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return fd.Name.Name
	}
	t := fd.Recv.List[0].Type
	for {
		switch x := t.(type) {
		case *ast.StarExpr:
			t = x.X
			continue
		case *ast.IndexExpr:
			t = x.X
			continue
		case *ast.IndexListExpr:
			t = x.X
			continue
		case *ast.Ident:
			return x.Name + "." + fd.Name.Name
		}
		return fd.Name.Name
	}
}
