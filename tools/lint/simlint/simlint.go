// Package simlint defines an analyzer that keeps simulation code
// deterministic (docs/blueprint/03-core-engineering.md, "Banned in
// FixedUpdate", and 04-go-native-strategy.md, section 4.5).
//
// # What it checks
//
// Simulation code is checked. That is:
//
//   - every non-test file of a package marked with the directive
//     //god3:sim above its package clause; and
//   - in any package, the Run function of each system registered for the
//     FixedUpdate stage with a literal core.System or contracts/world.System,
//     as in app.AddSystem(core.FixedUpdate, core.System{..., Run: f}) (or
//     through a local variable defined by such a literal), and every
//     function of the same package that it calls or refers to. Calls into
//     other packages are not followed: mark a helper package //god3:sim to
//     check it.
//
// In simulation code, simlint reports:
//
//   - range over a map, and the iterators maps.All, maps.Keys and
//     maps.Values (unless passed straight to slices.Sorted or its variants);
//   - wall-clock reads and timers: time.Now, time.Since, time.Until,
//     time.Sleep, time.After, time.AfterFunc, time.Tick, time.NewTimer,
//     time.NewTicker;
//   - the global random generator: any package-level function of math/rand
//     or math/rand/v2 other than the constructors (New, NewSource, NewPCG,
//     NewChaCha8, NewZipf), and anything from crypto/rand;
//   - go statements;
//   - channel operations: send, receive, select, range over a channel,
//     close, and len or cap of a channel;
//   - the simd package (an import in a marked package, any use in a
//     FixedUpdate system) and the vector tier of foundation/core/vec: an exported
//     function of foundation/core/vec whose name does not end in "Scalar";
//   - reads of render or UI state: anything from plugins/render, plugins/ui,
//     plugins/window or editor (an import in a marked package, any use in a
//     FixedUpdate system), except graphics/render/scene/camera, whose arithmetic is the
//     same on every processor; anything from contracts/gfx or contracts/ui
//     except components of the world (a type T with a constant TComponentID,
//     such as gfx.SceneLight) and the interpolation state simulation-driven
//     objects keep (gfx.Pose, gfx.Interpolated with its fields, Step and
//     Warp, IdentityPose, NewInterpolated); the presentation fields of
//     core.FrameTime (Frame,
//     Delta, Alpha, Ticks); and the methods core.Clock.Alpha,
//     core.App.Rendering, core.App.AppState and world.Store.Previous (the
//     pose rendering blends from; Teleport, which only writes it, is
//     allowed);
//   - a floating-point product used as an operand of + or - (including
//     += and -=) without an explicit conversion: x*y + z may compile to a
//     fused multiply-add in one binary and not in another, so it must be
//     written float32(x*y) + z (blueprint section 3, "Determinism scope");
//   - ordering on runtime entity handles: <, <=, >, >=, cmp.Compare,
//     cmp.Less, min and max on an Entity (from Ark's ecs package,
//     contracts/world or plugins/world) or on a value one of its methods
//     returns, and slices.Sort, slices.Min, slices.Max, slices.BinarySearch
//     and slices.IsSorted on a slice of them (blueprint section 15.2).
//
// There is no escape hatch: a feature that cannot be deterministic belongs
// on the presentation side (blueprint section 3, "Determinism budget rule").
package simlint

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"strings"

	"github.com/trogonengine/trogon/tools/lint/internal/check"
	"golang.org/x/tools/go/analysis"
)

// Analyzer is the simlint analyzer.
var Analyzer = &analysis.Analyzer{
	Name: "simlint",
	Doc:  "report non-deterministic code in simulation packages and FixedUpdate systems",
	URL:  "https://github.com/trogonengine/trogon/blob/main/docs/blueprint/04-go-native-strategy.md",
	Run:  run,
}

const (
	corePkg = check.Core
	vecPkg  = corePkg + "/vec"
	// worldPkgs hold the world store: the contract and the plugin.
	worldContract = corePkg + "/contracts/world"
	worldPlugin   = corePkg + "/store"
)

// presentationPkgs hold render or UI state; simulation code never reads
// them, except the few names in simData.
var presentationPkgs = []string{
	gfxPkg,
	corePkg + "/contracts/ui",
	check.Engine + "graphics/render",
	check.Engine + "authoring/editor",
	check.Engine + "authoring/agents/proposal",
	check.Engine + "testing/playtest/experiment",
}

// cameraPkg lies among the presentation packages, but it is made for
// simulations that move their camera.
const cameraPkg = check.Engine + "graphics/render/scene/camera"

const gfxPkg = corePkg + "/contracts/gfx"

// simData names what simulation code may use from a presentation package:
// the interpolation state that simulation-driven objects keep, their pose
// at the previous and the current tick (blueprint section 3, "Render
// interpolation"). The fields of a listed type are allowed; its methods
// only if listed. Blending (Interpolated.Pose, LerpPose) is presentation
// work and stays out.
var simData = map[string]bool{
	gfxPkg + ".Pose":              true,
	gfxPkg + ".IdentityPose":      true,
	gfxPkg + ".Interpolated":      true,
	gfxPkg + ".NewInterpolated":   true,
	gfxPkg + ".Interpolated.Step": true,
	gfxPkg + ".Interpolated.Warp": true,
}

// isContract reports whether path is a contracts package: one whose plain
// data types simulation code may use if simData lists them.
func isContract(path string) bool {
	return check.Under(path, corePkg+"/contracts")
}

// isComponent reports whether name is a component of a contracts package, or
// the constant with its ID. The world stores, hashes and saves components, so
// simulation code may use them, whatever they are for.
func isComponent(pkg *types.Package, name string) bool {
	_, ok := pkg.Scope().Lookup(strings.TrimSuffix(name, "ComponentID") + "ComponentID").(*types.Const)
	return ok && isContract(pkg.Path())
}

// entityPkgs define a runtime entity handle named Entity.
var entityPkgs = []string{
	"github.com/mlange-42/ark/ecs",
	worldContract,
	worldPlugin,
}

func run(pass *analysis.Pass) (any, error) {
	c := &checker{
		pass:   pass,
		decls:  map[*types.Func]*ast.FuncDecl{},
		done:   map[ast.Node]bool{},
		sorted: map[*ast.Ident]bool{},
	}
	files := check.SourceFiles(pass)
	for _, f := range files {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil {
				if fn, ok := pass.TypesInfo.Defs[fd.Name].(*types.Func); ok {
					c.decls[fn] = fd
				}
			}
		}
	}

	if check.HasMarker(pass, "sim") {
		for _, f := range files {
			c.checkImports(f)
			c.check(f)
		}
		return nil, nil
	}

	// Not a simulation package: check FixedUpdate systems only.
	c.roots = true
	for _, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			var ft *ast.FuncType
			var body *ast.BlockStmt
			switch fn := n.(type) {
			case *ast.FuncLit:
				ft, body = fn.Type, fn.Body
			case *ast.FuncDecl:
				ft, body = fn.Type, fn.Body
			}
			if ft != nil && body != nil {
				for _, p := range ft.Params.List {
					typ := pass.TypesInfo.TypeOf(p.Type)
					if ptr, ok := types.Unalias(typ).(*types.Pointer); ok {
						if named, ok := types.Unalias(ptr.Elem()).(*types.Named); ok && named.Obj().Name() == "Ctx" && named.Obj().Pkg() != nil && named.Obj().Pkg().Path() == corePkg+"/script" {
							c.suffix = " (in gameplay script)"
							c.check(body)
							c.suffix = ""
						}
					}
				}
			}
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if run := c.fixedUpdateRun(call); run != nil {
				c.suffix = fmt.Sprintf(" (in FixedUpdate system registered at %s)", c.shortPos(call.Pos()))
				c.checkFunc(run)
			}
			return true
		})
	}
	return nil, nil
}

type checker struct {
	pass   *analysis.Pass
	decls  map[*types.Func]*ast.FuncDecl // functions declared in this package
	done   map[ast.Node]bool             // function bodies already checked
	suffix string                        // appended to each message
	roots  bool                          // checking FixedUpdate systems, not a marked package
	sorted map[*ast.Ident]bool           // maps.Keys and maps.Values passed straight to slices.Sorted
}

func (c *checker) shortPos(p token.Pos) string {
	pos := c.pass.Fset.Position(p)
	name := pos.Filename
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	return fmt.Sprintf("%s:%d", name, pos.Line)
}

func (c *checker) report(n ast.Node, format string, args ...any) {
	c.pass.Reportf(n.Pos(), "simlint: "+format+"%s", append(args, c.suffix)...)
}

// fixedUpdateRun returns the Run expression of the system call registers
// for the FixedUpdate stage, or nil if call registers nothing for it. Any
// function or method whose two parameters are a core.Stage and a core.System
// or contracts/world.System counts as a registration.
func (c *checker) fixedUpdateRun(call *ast.CallExpr) ast.Expr {
	sig, ok := c.pass.TypesInfo.TypeOf(call.Fun).(*types.Signature)
	if !ok || sig.Params().Len() != 2 || len(call.Args) != 2 {
		return nil
	}
	system := sig.Params().At(1).Type()
	if !check.NamedIs(sig.Params().At(0).Type(), corePkg, "Stage") ||
		!check.NamedIs(system, corePkg, "System") && !check.NamedIs(system, worldContract, "System") {
		return nil
	}
	if !c.isFixedUpdate(call.Args[0]) {
		return nil
	}
	lit := c.systemLiteral(call.Args[1])
	if lit == nil {
		return nil
	}
	for _, e := range lit.Elts {
		kv, ok := e.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		if id, ok := kv.Key.(*ast.Ident); ok && id.Name == "Run" {
			return kv.Value
		}
	}
	return nil
}

// isFixedUpdate reports whether e is a constant equal to core.FixedUpdate.
func (c *checker) isFixedUpdate(e ast.Expr) bool {
	tv, ok := c.pass.TypesInfo.Types[e]
	if !ok || tv.Value == nil || !check.NamedIs(tv.Type, corePkg, "Stage") {
		return false
	}
	core := types.Unalias(tv.Type).(*types.Named).Obj().Pkg()
	fu, ok := core.Scope().Lookup("FixedUpdate").(*types.Const)
	return ok && constant.Compare(tv.Value, token.EQL, fu.Val())
}

// systemLiteral returns the composite literal of a system e is, or the one
// the local variable e was defined with, or nil.
func (c *checker) systemLiteral(e ast.Expr) *ast.CompositeLit {
	e = ast.Unparen(e)
	if lit, ok := e.(*ast.CompositeLit); ok {
		return lit
	}
	id, ok := e.(*ast.Ident)
	if !ok {
		return nil
	}
	obj := c.pass.TypesInfo.Uses[id]
	if obj == nil {
		return nil
	}
	var found *ast.CompositeLit
	for _, f := range check.SourceFiles(c.pass) {
		if obj.Pos() < f.Pos() || obj.Pos() > f.End() {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				for i, l := range n.Lhs {
					if lid, ok := l.(*ast.Ident); ok && c.pass.TypesInfo.Defs[lid] == obj && len(n.Rhs) == len(n.Lhs) {
						found, _ = ast.Unparen(n.Rhs[i]).(*ast.CompositeLit)
					}
				}
			case *ast.ValueSpec:
				for i, name := range n.Names {
					if c.pass.TypesInfo.Defs[name] == obj && i < len(n.Values) {
						found, _ = ast.Unparen(n.Values[i]).(*ast.CompositeLit)
					}
				}
			}
			return found == nil
		})
	}
	return found
}

// checkFunc checks the function e denotes, if its body is in this package,
// and every same-package function it reaches.
func (c *checker) checkFunc(e ast.Expr) {
	switch e := ast.Unparen(e).(type) {
	case *ast.FuncLit:
		c.check(e)
	default:
		if fd := c.declOf(e); fd != nil {
			c.check(fd)
		}
	}
}

// declOf returns the declaration of the same-package function e refers to.
func (c *checker) declOf(e ast.Expr) *ast.FuncDecl {
	switch x := ast.Unparen(e).(type) {
	case *ast.IndexExpr:
		e = x.X
	case *ast.IndexListExpr:
		e = x.X
	}
	var id *ast.Ident
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		id = x
	case *ast.SelectorExpr:
		id = x.Sel
	default:
		return nil
	}
	fn, ok := c.pass.TypesInfo.Uses[id].(*types.Func)
	if !ok {
		return nil
	}
	return c.decls[fn.Origin()]
}

// checkImports reports imports a simulation package may not have.
func (c *checker) checkImports(f *ast.File) {
	for _, spec := range f.Imports {
		path := strings.Trim(spec.Path.Value, `"`)
		switch {
		case path == "simd" || strings.HasPrefix(path, "simd/"):
			c.report(spec, "simulation code may not import %s; SIMD results are not bit-exact", path)
		case isPresentation(path) && !isContract(path):
			c.report(spec, "simulation code may not import %s, which holds render or UI state", path)
		}
	}
}

func isPresentation(path string) bool {
	if path == cameraPkg {
		return false
	}
	for _, p := range presentationPkgs {
		if check.Under(path, p) {
			return true
		}
	}
	return false
}

// check walks n and reports every banned construct in it, following
// references to same-package functions when checking FixedUpdate systems.
func (c *checker) check(n ast.Node) {
	if c.done[n] {
		return
	}
	c.done[n] = true
	info := c.pass.TypesInfo
	var visit func(ast.Node) bool
	visit = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.RangeStmt:
			t := info.TypeOf(n.X)
			switch {
			case check.IsMap(t):
				c.report(n, "range over a map; map order is random (iterate sorted keys or a slice)")
			case check.IsChan(t):
				c.report(n, "range over a channel; channels are not allowed in simulation code")
			}
		case *ast.GoStmt:
			c.report(n, "go statement; simulation code uses the scheduler, script and async APIs, never its own goroutines")
		case *ast.SendStmt:
			c.report(n, "channel send; channels are not allowed in simulation code")
		case *ast.UnaryExpr:
			if n.Op == token.ARROW {
				c.report(n, "channel receive; channels are not allowed in simulation code")
			}
		case *ast.SelectStmt:
			// One report for the select; the bodies of its cases are
			// still checked.
			c.report(n, "select statement; channels are not allowed in simulation code")
			for _, cl := range n.Body.List {
				for _, s := range cl.(*ast.CommClause).Body {
					ast.Inspect(s, visit)
				}
			}
			return false
		case *ast.BinaryExpr:
			c.checkBinary(n)
		case *ast.AssignStmt:
			if (n.Tok == token.ADD_ASSIGN || n.Tok == token.SUB_ASSIGN) && len(n.Rhs) == 1 {
				if p := c.unroundedProduct(n.Rhs[0]); p != nil {
					c.report(p, "floating-point product in %s may be fused into a multiply-add; write float32(...) around the product", n.Tok)
				}
			}
		case *ast.CallExpr:
			c.checkCall(n)
		case *ast.SelectorExpr:
			c.checkSelector(n)
		case *ast.Ident:
			c.checkIdent(n)
		}
		return true
	}
	ast.Inspect(n, visit)
}

// checkBinary reports unrounded products feeding + or -, and ordering on
// entity handles.
func (c *checker) checkBinary(n *ast.BinaryExpr) {
	switch n.Op {
	case token.ADD, token.SUB:
		if tv, ok := c.pass.TypesInfo.Types[n]; ok && tv.Value == nil && isFloat(tv.Type) {
			for _, op := range []ast.Expr{n.X, n.Y} {
				if p := c.unroundedProduct(op); p != nil {
					c.report(p, "floating-point product feeding %s may be fused into a multiply-add; write float32(...) around the product", n.Op)
				}
			}
		}
	case token.LSS, token.LEQ, token.GTR, token.GEQ:
		if c.entityDerived(n.X) || c.entityDerived(n.Y) {
			c.report(n, "ordering on a runtime entity handle; only stable IDs may order or break ties")
		}
	}
}

// unroundedProduct returns the floating-point product e is, after
// parentheses and unary signs, or nil.
func (c *checker) unroundedProduct(e ast.Expr) *ast.BinaryExpr {
	for {
		if p, ok := e.(*ast.ParenExpr); ok {
			e = p.X
			continue
		}
		if u, ok := e.(*ast.UnaryExpr); ok && (u.Op == token.SUB || u.Op == token.ADD) {
			e = u.X
			continue
		}
		break
	}
	b, ok := e.(*ast.BinaryExpr)
	if !ok || b.Op != token.MUL {
		return nil
	}
	tv, ok := c.pass.TypesInfo.Types[b]
	if !ok || tv.Value != nil || !isFloat(tv.Type) {
		return nil
	}
	return b
}

func isFloat(t types.Type) bool {
	if t == nil {
		return false
	}
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsFloat != 0
}

// isEntity reports whether t is a runtime entity handle type.
func isEntity(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok || n.Obj().Name() != "Entity" || n.Obj().Pkg() == nil {
		return false
	}
	for _, p := range entityPkgs {
		if check.Under(n.Obj().Pkg().Path(), p) {
			return true
		}
	}
	return false
}

// entityDerived reports whether e is an entity handle, a value returned by
// one of its methods (such as e.ID()), or a conversion of either.
func (c *checker) entityDerived(e ast.Expr) bool {
	info := c.pass.TypesInfo
	e = ast.Unparen(e)
	if isEntity(info.TypeOf(e)) {
		return true
	}
	call, ok := e.(*ast.CallExpr)
	if !ok {
		return false
	}
	if tv, ok := info.Types[call.Fun]; ok && tv.IsType() && len(call.Args) == 1 {
		return c.entityDerived(call.Args[0])
	}
	if sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok {
		if s, ok := info.Selections[sel]; ok && s.Kind() == types.MethodVal {
			return isEntity(derefType(s.Recv()))
		}
	}
	return false
}

func derefType(t types.Type) types.Type {
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		return p.Elem()
	}
	return t
}

// checkCall reports banned calls.
func (c *checker) checkCall(call *ast.CallExpr) {
	info := c.pass.TypesInfo
	switch b := check.Builtin(info, call); b {
	case "recover":
		c.report(call, "bare recover can swallow script cancellation; let the scheduler unwind the script")
		return
	case "close", "len", "cap":
		if len(call.Args) == 1 && check.IsChan(info.TypeOf(call.Args[0])) {
			c.report(call, "%s on a channel; channels are not allowed in simulation code", b)
		}
		return
	case "min", "max":
		for _, a := range call.Args {
			if c.entityDerived(a) {
				c.report(call, "%s on a runtime entity handle; only stable IDs may order or break ties", b)
				break
			}
		}
		return
	}

	callee := staticCallee(info, call)
	switch {
	case check.IsPkgFunc(callee, "slices", "Sorted", "SortedFunc", "SortedStableFunc"):
		// slices.Sorted(maps.Keys(m)) is the deterministic way to walk a
		// map, so the iterator passed straight to it is allowed.
		for _, a := range call.Args {
			if inner, ok := ast.Unparen(a).(*ast.CallExpr); ok &&
				check.IsPkgFunc(staticCallee(info, inner), "maps", "Keys", "Values") {
				c.sorted[calleeIdent(inner)] = true
			}
		}
	case check.IsPkgFunc(callee, "cmp", "Compare", "Less"):
		for _, a := range call.Args {
			if c.entityDerived(a) {
				c.report(call, "cmp.%s on a runtime entity handle; only stable IDs may order or break ties", callee.Name())
				break
			}
		}
	case check.IsPkgFunc(callee, "slices", "Sort", "Min", "Max", "BinarySearch", "IsSorted"):
		if len(call.Args) > 0 {
			if s, ok := info.TypeOf(call.Args[0]).Underlying().(*types.Slice); ok && isEntity(s.Elem()) {
				c.report(call, "slices.%s on runtime entity handles; only stable IDs may order or break ties", callee.Name())
			}
		}
	}
}

// checkSelector reports reads of presentation fields of core.FrameTime and
// of fields and methods of presentation types.
func (c *checker) checkSelector(sel *ast.SelectorExpr) {
	s, ok := c.pass.TypesInfo.Selections[sel]
	if !ok {
		return
	}
	if s.Kind() == types.FieldVal && check.NamedIs(s.Recv(), corePkg, "FrameTime") {
		switch sel.Sel.Name {
		case "Frame", "Delta", "Alpha", "Ticks":
			c.report(sel, "core.FrameTime.%s is presentation data; simulation code reads only Tick and TickRate", sel.Sel.Name)
		}
		return
	}
	n, ok := types.Unalias(derefType(s.Recv())).(*types.Named)
	if !ok || n.Obj().Pkg() == nil {
		return
	}
	path := n.Obj().Pkg().Path()
	if !isPresentation(path) || !(c.roots || isContract(path)) {
		return
	}
	typ := path + "." + n.Obj().Name()
	if isComponent(n.Obj().Pkg(), n.Obj().Name()) || s.Kind() == types.FieldVal && simData[typ] || simData[typ+"."+sel.Sel.Name] {
		return
	}
	c.report(sel, "simulation code may not read %s.%s.%s, which is render or UI state",
		n.Obj().Pkg().Name(), n.Obj().Name(), sel.Sel.Name)
}

// checkIdent reports uses of banned functions, packages and kernels.
func (c *checker) checkIdent(id *ast.Ident) {
	obj := c.pass.TypesInfo.Uses[id]
	if obj == nil || obj.Pkg() == nil {
		return
	}
	if _, isPkg := obj.(*types.PkgName); isPkg {
		return
	}
	path := obj.Pkg().Path()
	switch {
	case check.IsPkgFunc(obj, "time", "Now", "Since", "Until", "Sleep", "After", "AfterFunc", "Tick", "NewTimer", "NewTicker"):
		c.report(id, "time.%s reads the wall clock; simulation time is the tick counter", obj.Name())
	case check.IsPkgFunc(obj, "math/rand") || check.IsPkgFunc(obj, "math/rand/v2"):
		switch obj.Name() {
		case "New", "NewSource", "NewPCG", "NewChaCha8", "NewZipf":
		default:
			c.report(id, "%s.%s uses the global random generator; derive a PCG from (world seed, tick, system, stable ID)",
				obj.Pkg().Name(), obj.Name())
		}
	case path == "crypto/rand":
		c.report(id, "crypto/rand is not deterministic; derive a PCG from (world seed, tick, system, stable ID)")
	case path == vecPkg:
		if fn, ok := obj.(*types.Func); ok && fn.Exported() &&
			fn.Type().(*types.Signature).Recv() == nil && !strings.HasSuffix(fn.Name(), "Scalar") {
			c.report(id, "vec.%s may run on a vector tier that is not bit-exact; simulation code calls vec.%sScalar",
				fn.Name(), fn.Name())
		}
	case path == corePkg:
		if fn, ok := obj.(*types.Func); ok {
			if r := fn.Type().(*types.Signature).Recv(); r != nil {
				switch {
				case check.NamedIs(r.Type(), corePkg, "Clock") && fn.Name() == "Alpha",
					check.NamedIs(r.Type(), corePkg, "App") && (fn.Name() == "Rendering" || fn.Name() == "AppState"):
					c.report(id, "%s.%s is presentation state; simulation code may not read it",
						types.TypeString(derefType(r.Type()), (*types.Package).Name), fn.Name())
				}
			}
		}
	case path == worldContract || path == worldPlugin:
		if fn, ok := obj.(*types.Func); ok && fn.Name() == "Previous" {
			if r := fn.Type().(*types.Signature).Recv(); r != nil &&
				(check.NamedIs(r.Type(), worldContract, "Store") || check.NamedIs(r.Type(), worldPlugin, "Store")) {
				c.report(id, "world.Store.Previous is presentation state (the pose rendering blends from); simulation code may not read it")
			}
		}
	case c.roots && (path == "simd" || strings.HasPrefix(path, "simd/")):
		c.report(id, "simulation code may not use %s; SIMD results are not bit-exact", path)
	case isPresentation(path) && (c.roots || isContract(path)):
		// Fields and methods are checked with their selector.
		if v, ok := obj.(*types.Var); ok && v.IsField() {
			break
		}
		if fn, ok := obj.(*types.Func); ok && fn.Type().(*types.Signature).Recv() != nil {
			break
		}
		if !simData[path+"."+obj.Name()] && !isComponent(obj.Pkg(), obj.Name()) {
			c.report(id, "simulation code may not read %s.%s, which is render or UI state", obj.Pkg().Name(), obj.Name())
		}
	case check.IsPkgFunc(obj, "maps", "All", "Keys", "Values") && !c.sorted[id]:
		c.report(id, "maps.%s iterates in random order; use slices.Sorted(maps.Keys(m)) or a slice", obj.Name())
	}
	// Same-package functions called or used as values are simulation code
	// too.
	if c.roots {
		if fn, ok := obj.(*types.Func); ok {
			if fd := c.decls[fn.Origin()]; fd != nil {
				c.check(fd)
			}
		}
	}
}

// staticCallee returns the function or method call statically calls, or
// nil.
func staticCallee(info *types.Info, call *ast.CallExpr) *types.Func {
	id := calleeIdent(call)
	if id == nil {
		return nil
	}
	fn, _ := info.Uses[id].(*types.Func)
	return fn
}

// calleeIdent returns the identifier that names call's function, or nil.
func calleeIdent(call *ast.CallExpr) *ast.Ident {
	fun := ast.Unparen(call.Fun)
	switch x := fun.(type) {
	case *ast.IndexExpr:
		fun = x.X
	case *ast.IndexListExpr:
		fun = x.X
	}
	switch x := ast.Unparen(fun).(type) {
	case *ast.Ident:
		return x
	case *ast.SelectorExpr:
		return x.Sel
	}
	return nil
}
