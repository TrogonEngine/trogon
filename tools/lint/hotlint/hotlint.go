// Package hotlint defines an analyzer for packages on the frame's hot path
// (docs/blueprint/04-go-native-strategy.md, section 4.5).
//
// # Which packages
//
// A package is hot when one of its non-test files carries the directive
// //god3:hot above its package clause:
//
//	// Package vec holds the engine's batch math kernels.
//	//
//	//god3:hot
//	package vec
//
// Test files are never checked.
//
// # What it reports
//
//   - importing fmt or reflect;
//   - a defer statement inside a for or range loop of the same function;
//   - map access: indexing a map (read or write), range over a map, delete
//     and clear on a map, and any function of package maps;
//   - interface conversions: a non-interface value converted to an
//     interface type, explicitly (any(x)) or implicitly (assignment,
//     variable declaration, call argument including variadic ...any,
//     return value, composite-literal element, channel send, append
//     element, == or != against an interface), and type assertions and
//     type switches.
//
// The value passed to the builtin panic is exempt: a panic is a cold path,
// and a hot package reports programmer errors that way.
package hotlint

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"github.com/trogonengine/trogon/tools/lint/internal/check"
	"golang.org/x/tools/go/analysis"
)

// Analyzer is the hotlint analyzer.
var Analyzer = &analysis.Analyzer{
	Name: "hotlint",
	Doc:  "report fmt, reflect, defer in loops, map access and interface conversions in packages marked //god3:hot",
	URL:  "https://github.com/trogonengine/trogon/blob/main/docs/blueprint/04-go-native-strategy.md",
	Run:  run,
}

func run(pass *analysis.Pass) (any, error) {
	if !check.HasMarker(pass, "hot") {
		return nil, nil
	}
	c := &checker{pass: pass, panicArgs: map[ast.Expr]bool{}}
	for _, f := range check.SourceFiles(pass) {
		for _, spec := range f.Imports {
			switch path := strings.Trim(spec.Path.Value, `"`); path {
			case "fmt", "reflect":
				pass.Reportf(spec.Pos(), "hotlint: hot package imports %s", path)
			}
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Body != nil {
					c.sig = c.pass.TypesInfo.Defs[d.Name].Type().(*types.Signature)
					c.walk(d.Body, 0)
				}
			case *ast.GenDecl:
				c.sig = nil
				c.walk(d, 0)
			}
		}
	}
	return nil, nil
}

type checker struct {
	pass      *analysis.Pass
	sig       *types.Signature // of the function being walked
	panicArgs map[ast.Expr]bool
}

func (c *checker) report(n ast.Node, format string, args ...any) {
	c.pass.Reportf(n.Pos(), "hotlint: "+format, args...)
}

// walk checks n; loops counts the for and range statements around n in the
// current function.
func (c *checker) walk(n ast.Node, loops int) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			saved := c.sig
			c.sig = c.pass.TypesInfo.TypeOf(n).(*types.Signature)
			c.walk(n.Body, 0)
			c.sig = saved
			return false
		case *ast.ForStmt:
			for _, s := range []ast.Node{n.Init, n.Cond, n.Post} {
				if s != nil {
					c.walk(s, loops)
				}
			}
			c.walk(n.Body, loops+1)
			return false
		case *ast.RangeStmt:
			if check.IsMap(c.pass.TypesInfo.TypeOf(n.X)) {
				c.report(n, "range over a map in a hot package")
			}
			c.walk(n.X, loops)
			c.walk(n.Body, loops+1)
			return false
		case *ast.DeferStmt:
			if loops > 0 {
				c.report(n, "defer inside a loop in a hot package")
			}
		case *ast.IndexExpr:
			if check.IsMap(c.pass.TypesInfo.TypeOf(n.X)) {
				c.report(n, "map access in a hot package")
			}
		case *ast.CallExpr:
			c.checkCall(n)
		case *ast.Ident:
			if obj := c.pass.TypesInfo.Uses[n]; obj != nil && obj.Pkg() != nil && obj.Pkg().Path() == "maps" {
				c.report(n, "maps.%s in a hot package", obj.Name())
			}
		case *ast.AssignStmt:
			if n.Tok == token.ASSIGN && len(n.Lhs) == len(n.Rhs) {
				for i, l := range n.Lhs {
					c.convert(c.pass.TypesInfo.TypeOf(l), n.Rhs[i])
				}
			}
		case *ast.ValueSpec:
			if n.Type != nil {
				t := c.pass.TypesInfo.TypeOf(n.Type)
				for _, v := range n.Values {
					c.convert(t, v)
				}
			}
		case *ast.ReturnStmt:
			if c.sig != nil && len(n.Results) == c.sig.Results().Len() {
				for i, r := range n.Results {
					c.convert(c.sig.Results().At(i).Type(), r)
				}
			}
		case *ast.CompositeLit:
			c.checkCompositeLit(n)
		case *ast.SendStmt:
			if ch, ok := c.pass.TypesInfo.TypeOf(n.Chan).Underlying().(*types.Chan); ok {
				c.convert(ch.Elem(), n.Value)
			}
		case *ast.BinaryExpr:
			if n.Op == token.EQL || n.Op == token.NEQ {
				x, y := c.pass.TypesInfo.TypeOf(n.X), c.pass.TypesInfo.TypeOf(n.Y)
				c.convert(y, n.X)
				c.convert(x, n.Y)
			}
		case *ast.TypeAssertExpr:
			if n.Type != nil { // the x.(type) of a type switch is reported there
				c.report(n, "type assertion in a hot package")
			}
		case *ast.TypeSwitchStmt:
			c.report(n, "type switch in a hot package")
		}
		return true
	})
}

func (c *checker) checkCall(call *ast.CallExpr) {
	info := c.pass.TypesInfo
	switch check.Builtin(info, call) {
	case "panic":
		for _, a := range call.Args {
			c.panicArgs[a] = true
		}
		return
	case "delete":
		c.report(call, "map delete in a hot package")
		return
	case "clear":
		if len(call.Args) == 1 && check.IsMap(info.TypeOf(call.Args[0])) {
			c.report(call, "map clear in a hot package")
		}
		return
	case "append":
		if call.Ellipsis == token.NoPos && len(call.Args) > 1 {
			if s, ok := info.TypeOf(call.Args[0]).Underlying().(*types.Slice); ok {
				for _, a := range call.Args[1:] {
					c.convert(s.Elem(), a)
				}
			}
		}
		return
	case "":
	default:
		return
	}
	if tv, ok := info.Types[call.Fun]; ok && tv.IsType() {
		if len(call.Args) == 1 {
			c.convert(tv.Type, call.Args[0])
		}
		return
	}
	sig, ok := info.TypeOf(call.Fun).Underlying().(*types.Signature)
	if !ok {
		return
	}
	params := sig.Params()
	if len(call.Args) == 1 && params.Len() > 1 {
		return // f(g()) with a multi-value g
	}
	for i, a := range call.Args {
		var t types.Type
		switch {
		case sig.Variadic() && i >= params.Len()-1:
			last := params.At(params.Len() - 1).Type()
			if call.Ellipsis != token.NoPos {
				t = last
			} else {
				t = last.Underlying().(*types.Slice).Elem()
			}
		case i < params.Len():
			t = params.At(i).Type()
		}
		c.convert(t, a)
	}
}

func (c *checker) checkCompositeLit(lit *ast.CompositeLit) {
	t := c.pass.TypesInfo.TypeOf(lit)
	if t == nil {
		return
	}
	if p, ok := t.Underlying().(*types.Pointer); ok {
		t = p.Elem()
	}
	switch u := t.Underlying().(type) {
	case *types.Struct:
		for i, e := range lit.Elts {
			if kv, ok := e.(*ast.KeyValueExpr); ok {
				if obj, ok := c.pass.TypesInfo.Uses[kv.Key.(*ast.Ident)].(*types.Var); ok {
					c.convert(obj.Type(), kv.Value)
				}
			} else if i < u.NumFields() {
				c.convert(u.Field(i).Type(), e)
			}
		}
	case *types.Slice:
		c.elems(lit, nil, u.Elem())
	case *types.Array:
		c.elems(lit, nil, u.Elem())
	case *types.Map:
		c.elems(lit, u.Key(), u.Elem())
	}
}

func (c *checker) elems(lit *ast.CompositeLit, key, elem types.Type) {
	for _, e := range lit.Elts {
		if kv, ok := e.(*ast.KeyValueExpr); ok {
			if key != nil {
				c.convert(key, kv.Key)
			}
			e = kv.Value
		}
		if _, ok := e.(*ast.CompositeLit); ok {
			continue // an elided type: the element has type elem already
		}
		c.convert(elem, e)
	}
}

// convert reports e if assigning it to type dst converts a non-interface
// value to an interface.
func (c *checker) convert(dst types.Type, e ast.Expr) {
	if dst == nil || !isInterface(dst) || c.panicArgs[e] {
		return
	}
	tv, ok := c.pass.TypesInfo.Types[e]
	if !ok || tv.IsNil() || tv.Type == nil || isInterface(tv.Type) {
		return
	}
	c.report(e, "conversion of %s to interface %s in a hot package",
		types.TypeString(tv.Type, types.RelativeTo(c.pass.Pkg)),
		types.TypeString(dst, types.RelativeTo(c.pass.Pkg)))
}

// isInterface reports whether t is an interface type and not a type
// parameter.
func isInterface(t types.Type) bool {
	if _, ok := types.Unalias(t).(*types.TypeParam); ok {
		return false
	}
	return types.IsInterface(t)
}
