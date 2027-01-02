package source

import (
	"fmt"
	"go/ast"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/foundation/core"
)

// Declaration describes a component before code generation. Defaults are
// expressions from the component's world.Define call, indexed by field ID.
// Callers can inspect literals without evaluating arbitrary Go functions.
type Declaration struct {
	Type     string
	Groups   map[core.FieldID]string
	Schema   core.ComponentSchema
	Defaults map[core.FieldID]ast.Expr
}

// Declarations returns the schemas in generator order. Only direct, keyed
// initializers are unambiguous without compiling the package.
func (p *Package) Declarations() ([]Declaration, error) {
	var out []Declaration
	for _, c := range p.comps {
		d := Declaration{Type: c.goName, Schema: c.schema, Defaults: make(map[core.FieldID]ast.Expr)}
		for _, field := range c.fields {
			if end := strings.LastIndexByte(field.goName, '.'); end >= 0 {
				if d.Groups == nil {
					d.Groups = make(map[core.FieldID]string)
				}
				d.Groups[field.schema.ID] = field.goName[:end]
			}
		}
		var reason error
		for _, f := range p.files {
			imports := fileImports(f)
			ast.Inspect(f, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok || len(call.Args) != 1 {
					return true
				}
				target := call.Fun
				var explicit string
				if generic, ok := target.(*ast.IndexExpr); ok {
					explicit = exprString(generic.Index)
					target = generic.X
				}
				sel, ok := target.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "Define" || imports[exprString(sel.X)] != "github.com/trogonengine/trogon/foundation/core/contracts/world" {
					return true
				}
				lit, ok := call.Args[0].(*ast.CompositeLit)
				if !ok || exprString(lit.Type) != c.goName {
					if explicit == c.goName && reason == nil {
						reason = fmt.Errorf("%s: use a keyed struct literal in world.Define so Studio can read defaults", c.goName)
					}
					return true
				}
				if reason == nil {
					reason = readDefaults(&d, c.fields, lit, "")
				}
				return false
			})
			if reason != nil {
				return nil, reason
			}
		}
		out = append(out, d)
	}
	return out, nil
}

// Plugin reports whether the package provides a parameterless New constructor.
func (p *Package) Plugin() bool {
	for _, file := range p.files {
		for _, decl := range file.Decls {
			f, ok := decl.(*ast.FuncDecl)
			if ok && f.Recv == nil && f.Name.Name == "New" && f.Type.Params.NumFields() == 0 && f.Type.Results.NumFields() == 1 {
				return true
			}
		}
	}
	return false
}

// readDefaults follows struct fields and array designators to the same
// leaf paths the generator writes in GetField and SetField.
func readDefaults(d *Declaration, fields []field, lit *ast.CompositeLit, prefix string) error {
	array := false
	if prefix != "" {
		for _, f := range fields {
			if strings.HasPrefix(f.goName, prefix+"[") {
				array = true
				break
			}
		}
	}
	index := 0
	for _, item := range lit.Elts {
		pair, keyed := item.(*ast.KeyValueExpr)
		var name string
		if array {
			if keyed {
				n, err := strconv.ParseUint(exprString(pair.Key), 0, 32)
				if err != nil {
					return fmt.Errorf("%s: use a literal array index", d.Type)
				}
				index = int(n)
				item = pair.Value
			}
			name = fmt.Sprintf("%s[%d]", prefix, index)
			index++
		} else {
			if !keyed {
				return fmt.Errorf("%s: use named fields in world.Define", d.Type)
			}
			name = exprString(pair.Key)
			if prefix != "" {
				name = prefix + "." + name
			}
			item = pair.Value
		}
		found := false
		for _, f := range fields {
			if f.goName == name {
				if d.Defaults[f.schema.ID] != nil {
					return fmt.Errorf("%s: ambiguous default for %s", d.Type, name)
				}
				d.Defaults[f.schema.ID] = item
				found = true
				break
			}
			if strings.HasPrefix(f.goName, name+".") || strings.HasPrefix(f.goName, name+"[") {
				child, ok := item.(*ast.CompositeLit)
				if !ok {
					return fmt.Errorf("%s: use a literal record for %s", d.Type, name)
				}
				if err := readDefaults(d, fields, child, name); err != nil {
					return err
				}
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%s: unknown field %s in world.Define", d.Type, name)
		}
	}
	return nil
}
