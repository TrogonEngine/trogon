// Package statelint defines an analyzer that keeps package-level mutable
// state out of plugins and game code (docs/blueprint/04-go-native-strategy.md,
// sections 4.5 and 4.7): plugin state lives in its App, so many worlds can
// share one process.
//
// # Which packages
//
// Every package under plugins/ and game/ of the engine or game module, by import
// path. Test files are not checked.
//
// # What it reports
//
// Every package-level variable, except:
//
//   - the blank identifier, as in var _ gfx.Device = (*Device)(nil);
//   - a sentinel error: a variable of type error whose value is a call to
//     errors.New or fmt.Errorf and that the package never assigns, takes
//     the address of, or increments;
//   - a //go:embed variable of type string or embed.FS that the package
//     never assigns or takes the address of.
//
// A table that never changes is still a mutable variable; make it a
// constant, an array returned by a function, or a field of a plugin.
//
// # Allowlist
//
// allow.txt, embedded in the analyzer, names the few variables that are
// process-wide by nature, such as OS handles resolved once per process.
// Each entry names one variable of one package and gives a reason.
package statelint

import (
	_ "embed"
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"github.com/trogonengine/trogon/tools/lint/internal/check"
	"golang.org/x/tools/go/analysis"
)

// Analyzer is the state lint analyzer.
var Analyzer = &analysis.Analyzer{
	Name: "statelint",
	Doc:  "report package-level mutable variables in plugins/ and game/",
	URL:  "https://github.com/trogonengine/trogon/blob/main/docs/blueprint/04-go-native-strategy.md",
	Run:  run,
}

//go:embed allow.txt
var allowText string

// allowed reports whether allow.txt lists the variable name of package pkg.
func allowed(pkg, name string) bool {
	for line := range strings.Lines(allowText) {
		f := strings.Fields(line)
		if len(f) >= 3 && !strings.HasPrefix(f[0], "#") && f[0] == pkg && f[1] == name {
			return true
		}
	}
	return false
}

// InScope reports whether the package with import path path is checked.
func InScope(path string) bool {
	return check.InProject(path, "plugins") || check.InProject(path, "game")
}

func run(pass *analysis.Pass) (any, error) {
	if !InScope(pass.Pkg.Path()) {
		return nil, nil
	}
	files := check.SourceFiles(pass)
	written := writtenVars(pass, files)
	for _, f := range files {
		for _, d := range f.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, spec := range gd.Specs {
				vs := spec.(*ast.ValueSpec)
				embed := hasEmbed(gd.Doc) || hasEmbed(vs.Doc)
				for i, name := range vs.Names {
					if name.Name == "_" {
						continue
					}
					v, ok := pass.TypesInfo.Defs[name].(*types.Var)
					if !ok {
						continue
					}
					var value ast.Expr
					if i < len(vs.Values) && len(vs.Values) == len(vs.Names) {
						value = vs.Values[i]
					}
					if !written[v] && (isSentinel(pass, v, value) || (embed && isEmbedType(v.Type()))) {
						continue
					}
					if allowed(pass.Pkg.Path(), name.Name) {
						continue
					}
					pass.Reportf(name.Pos(),
						"statelint: package-level variable %s in %s; plugin and game state lives in the App, not in package variables",
						name.Name, pass.Pkg.Path())
				}
			}
		}
	}
	return nil, nil
}

// writtenVars returns the package-level variables files assign, increment
// or take the address of outside their declaration.
func writtenVars(pass *analysis.Pass, files []*ast.File) map[*types.Var]bool {
	out := map[*types.Var]bool{}
	mark := func(e ast.Expr) {
		for {
			switch x := e.(type) {
			case *ast.ParenExpr:
				e = x.X
				continue
			case *ast.SelectorExpr:
				if _, isPkg := pass.TypesInfo.Uses[identOf(x.X)].(*types.PkgName); !isPkg {
					e = x.X
					continue
				}
				e = x.Sel
				continue
			case *ast.IndexExpr:
				e = x.X
				continue
			case *ast.StarExpr:
				e = x.X
				continue
			}
			break
		}
		if id, ok := e.(*ast.Ident); ok {
			if v, ok := pass.TypesInfo.Uses[id].(*types.Var); ok && v.Parent() == pass.Pkg.Scope() {
				out[v] = true
			}
		}
	}
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				for _, l := range n.Lhs {
					mark(l)
				}
			case *ast.IncDecStmt:
				mark(n.X)
			case *ast.UnaryExpr:
				if n.Op == token.AND {
					mark(n.X)
				}
			}
			return true
		})
	}
	return out
}

func identOf(e ast.Expr) *ast.Ident {
	id, _ := ast.Unparen(e).(*ast.Ident)
	return id
}

// isSentinel reports whether v is an error variable set by errors.New or
// fmt.Errorf.
func isSentinel(pass *analysis.Pass, v *types.Var, value ast.Expr) bool {
	if !types.Identical(v.Type(), types.Universe.Lookup("error").Type()) || value == nil {
		return false
	}
	call, ok := ast.Unparen(value).(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	obj := pass.TypesInfo.Uses[sel.Sel]
	return check.IsPkgFunc(obj, "errors", "New") || check.IsPkgFunc(obj, "fmt", "Errorf")
}

func hasEmbed(cg *ast.CommentGroup) bool {
	if cg == nil {
		return false
	}
	for _, c := range cg.List {
		if strings.HasPrefix(c.Text, "//go:embed ") {
			return true
		}
	}
	return false
}

func isEmbedType(t types.Type) bool {
	if b, ok := types.Unalias(t).(*types.Basic); ok && b.Kind() == types.String {
		return true
	}
	return check.NamedIs(t, "embed", "FS")
}
