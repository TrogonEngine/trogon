package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/core"
)

// directive marks a component struct in its doc comment.
const directive = "//god3:component"

// conv says how a Go field converts to and from a core.Value.
type conv uint8

const (
	convPlain   conv = iota // T(v.Accessor()) and core.XValue(base(c.F))
	convInt                 // integer narrower than 64 bits: range-checked
	convMglQuat             // mgl32.Quat, a struct {W float32; V Vec3}
	convArray               // core.Array, typed empty when zero
)

type field struct {
	goName string
	goType string // the Go type expression, as written
	schema core.FieldSchema
	conv   conv
	base   string // the basic or array type the Go type converts to
	lo, hi string // bounds of a narrow integer, as Go literals
}

type component struct {
	goName string
	schema core.ComponentSchema
	fields []field
	file   string // source file name, for messages
}

// pkgInfo is what the generator learned from a package's source.
type pkgInfo struct {
	name    string
	comps   []component
	imports map[string]string // package name -> import path, of the types fields use; never a local name
	firstID uint32            // first ID of a game namespace, from the lock; 0 for the engine
}

// parseDir parses the non-test, non-generated Go files of dir.
func parseDir(dir, skip string) (*pkgInfo, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	fset := token.NewFileSet()
	var files []*ast.File
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") || n == skip {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, n), nil, parser.ParseComments)
		if err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("no Go files in %s", dir)
	}
	info := &pkgInfo{name: files[0].Name.Name, imports: map[string]string{}}

	// Named non-struct types of the package, for enums and the like, and
	// its constant expressions, for enum=@name and flags=@name.
	named := map[string]namedType{}
	consts := map[string]ast.Expr{}
	for _, f := range files {
		imports := fileImports(f)
		for _, d := range f.Decls {
			if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.CONST {
				for _, s := range g.Specs {
					vs := s.(*ast.ValueSpec)
					for i, n := range vs.Names {
						if i < len(vs.Values) {
							consts[n.Name] = vs.Values[i]
						}
					}
				}
			}
			if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.TYPE {
				for _, s := range g.Specs {
					ts := s.(*ast.TypeSpec)
					if _, isStruct := ts.Type.(*ast.StructType); !isStruct && ts.TypeParams == nil {
						named[ts.Name.Name] = namedType{ts.Type, imports}
					}
				}
			}
		}
	}

	var errs []string
	for _, f := range files {
		fname := filepath.Base(fset.Position(f.Pos()).Filename)
		imports := fileImports(f)
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.TYPE {
				continue
			}
			for _, s := range g.Specs {
				ts := s.(*ast.TypeSpec)
				doc := ts.Doc
				if doc == nil && len(g.Specs) == 1 {
					doc = g.Doc
				}
				line, text := findDirective(doc)
				if line == "" {
					continue
				}
				st, ok := ts.Type.(*ast.StructType)
				if !ok || ts.TypeParams != nil {
					errs = append(errs, fmt.Sprintf("%s: %s: %s must be on a non-generic struct type", fname, ts.Name.Name, directive))
					continue
				}
				c, cerrs := parseComponent(ts.Name.Name, line, text, st, &scope{named, consts, imports, info.imports})
				c.file = fname
				for _, e := range cerrs {
					errs = append(errs, fmt.Sprintf("%s: %s: %s", fname, ts.Name.Name, e))
				}
				info.comps = append(info.comps, c)
			}
		}
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("%s", strings.Join(errs, "\n"))
	}
	slices.SortFunc(info.comps, func(a, b component) int { return int(a.schema.ID) - int(b.schema.ID) })
	return info, nil
}

func fileImports(f *ast.File) map[string]string {
	m := map[string]string{}
	for _, imp := range f.Imports {
		path, _ := strconv.Unquote(imp.Path.Value)
		name := path[strings.LastIndex(path, "/")+1:]
		if imp.Name != nil {
			name = imp.Name.Name
		}
		m[name] = path
	}
	return m
}

// findDirective returns the directive line and the rest of the doc text.
func findDirective(doc *ast.CommentGroup) (line, text string) {
	if doc == nil {
		return "", ""
	}
	var rest []string
	for _, c := range doc.List {
		if strings.HasPrefix(c.Text, directive+" ") || c.Text == directive {
			line = strings.TrimSpace(strings.TrimPrefix(c.Text, directive))
		} else {
			rest = append(rest, strings.TrimSpace(strings.TrimPrefix(c.Text, "//")))
		}
	}
	// The doc is the first paragraph, on one line.
	var para []string
	for _, l := range rest {
		if l == "" {
			if len(para) > 0 {
				break
			}
			continue
		}
		para = append(para, l)
	}
	if line == "" && slices.ContainsFunc(doc.List, func(c *ast.Comment) bool { return c.Text == directive }) {
		line = " " // present but empty: reported as missing keys
	}
	return line, strings.Join(para, " ")
}

// namedType is what a type of the package stands for, with the imports of the
// file that says so.
type namedType struct {
	expr    ast.Expr
	imports map[string]string
}

// scope is what a field's type and tag may refer to in its package.
type scope struct {
	named   map[string]namedType // named non-struct types
	consts  map[string]ast.Expr  // constant expressions
	imports map[string]string    // of the field's file
	used    map[string]string    // imports the generated code needs
}

// imported returns the import path and the real name of the package that a
// file with these imports calls name. The generated code imports every package
// under its real name.
func imported(imports map[string]string, name string) (importPath, real string) {
	importPath = imports[name]
	return importPath, path.Base(importPath)
}

// constString evaluates a package-level string constant made of string
// literals, + and other such constants.
func (sc *scope) constString(e ast.Expr, depth int) (string, bool) {
	if depth > 16 {
		return "", false
	}
	switch t := e.(type) {
	case *ast.BasicLit:
		if t.Kind != token.STRING {
			return "", false
		}
		v, err := strconv.Unquote(t.Value)
		return v, err == nil
	case *ast.ParenExpr:
		return sc.constString(t.X, depth+1)
	case *ast.Ident:
		if x, ok := sc.consts[t.Name]; ok {
			return sc.constString(x, depth+1)
		}
	case *ast.BinaryExpr:
		if t.Op == token.ADD {
			a, ok := sc.constString(t.X, depth+1)
			b, ok2 := sc.constString(t.Y, depth+1)
			return a + b, ok && ok2
		}
	}
	return "", false
}

// choices returns the names of an enum= or flags= tag value: names
// separated by |, or @name for a string constant of the package.
func (sc *scope) choices(v string) (string, error) {
	name, ok := strings.CutPrefix(v, "@")
	if !ok {
		return v, nil
	}
	x, found := sc.consts[name]
	if !found {
		return "", fmt.Errorf("@%s is not a constant of this package", name)
	}
	s, ok := sc.constString(x, 0)
	if !ok {
		return "", fmt.Errorf("@%s is not a string constant", name)
	}
	return s, nil
}

// parseKV parses "k=v,k=v" or "k=v k=v" into a map, in order.
func parseKV(s string, sep string) (map[string]string, []string, error) {
	m := map[string]string{}
	var keys []string
	for _, part := range strings.Split(s, sep) {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		if !ok || k == "" {
			return nil, nil, fmt.Errorf("%q is not key=value", part)
		}
		if _, dup := m[k]; dup {
			return nil, nil, fmt.Errorf("key %q given twice", k)
		}
		m[k] = v
		keys = append(keys, k)
	}
	return m, keys, nil
}

func parseUint32(s, what string) (uint32, error) {
	n, err := strconv.ParseUint(s, 10, 32)
	if err != nil || n == 0 {
		return 0, fmt.Errorf("%s %q must be a whole number from 1", what, s)
	}
	return uint32(n), nil
}

func parseComponent(goName, line, doc string, st *ast.StructType, sc *scope) (component, []string) {
	c := component{goName: goName}
	c.schema.Doc = doc
	var errs []string
	kv, keys, err := parseKV(line, " ")
	if err != nil {
		return c, []string{directive + ": " + err.Error()}
	}
	for _, k := range keys {
		if k != "name" && k != "id" && k != "version" {
			errs = append(errs, fmt.Sprintf("%s: unknown key %q", directive, k))
		}
	}
	c.schema.Name = kv["name"]
	if c.schema.Name == "" {
		errs = append(errs, directive+": missing name=")
	}
	id, err := parseUint32(kv["id"], "component id")
	if err != nil {
		errs = append(errs, directive+": "+err.Error())
	}
	c.schema.ID = core.ComponentID(id)
	ver, err := parseUint32(kv["version"], "version")
	if err != nil {
		errs = append(errs, directive+": "+err.Error())
	}
	c.schema.Version = ver

	for _, fl := range st.Fields.List {
		if len(fl.Names) != 1 {
			errs = append(errs, "every component field needs its own line with one name (embedded fields are not supported)")
			continue
		}
		f, err := parseField(fl, sc)
		if err != nil {
			errs = append(errs, fmt.Sprintf("field %s: %v", fl.Names[0].Name, err))
			continue
		}
		c.fields = append(c.fields, f)
	}
	slices.SortFunc(c.fields, func(a, b field) int { return int(a.schema.ID) - int(b.schema.ID) })
	for _, f := range c.fields {
		c.schema.Fields = append(c.schema.Fields, f.schema)
	}
	return c, errs
}

func parseField(fl *ast.Field, sc *scope) (field, error) {
	f := field{goName: fl.Names[0].Name}
	if !ast.IsExported(f.goName) {
		return f, fmt.Errorf("component fields must be exported")
	}
	if fl.Tag == nil {
		return f, fmt.Errorf(`missing god3:"id=...,name=...,class=..." tag; every component field needs a persistence class`)
	}
	raw, _ := strconv.Unquote(fl.Tag.Value)
	tag, ok := reflect.StructTag(raw).Lookup("god3")
	if !ok {
		return f, fmt.Errorf(`missing god3:"..." tag; every component field needs a persistence class`)
	}
	// colour is the one key that takes no value.
	parts := strings.Split(tag, ",")
	for i, part := range parts {
		if strings.TrimSpace(part) == "colour" {
			parts[i] = "colour=linear"
		}
	}
	kv, keys, err := parseKV(strings.Join(parts, ","), ",")
	if err != nil {
		return f, err
	}
	for _, k := range keys {
		if !slices.Contains([]string{"id", "name", "class", "kind", "min", "max", "unit",
			"element", "items", "enum", "flags", "ref", "colour"}, k) {
			return f, fmt.Errorf("unknown tag key %q", k)
		}
	}
	id, err := parseUint32(kv["id"], "field id")
	if err != nil {
		return f, err
	}
	s := &f.schema
	s.ID, s.Name, s.Unit = core.FieldID(id), kv["name"], kv["unit"]
	if s.Name == "" {
		return f, fmt.Errorf("missing name=")
	}
	cls, ok := core.ParsePersistenceClass(kv["class"])
	if !ok {
		return f, fmt.Errorf("class=%q must be authored, editor, runtime or derived", kv["class"])
	}
	s.Class = cls
	for key, dst := range map[string]*float64{"min": &s.Min, "max": &s.Max} {
		if v, ok := kv[key]; ok {
			x, err := strconv.ParseFloat(v, 64)
			if err != nil {
				return f, fmt.Errorf("%s=%q is not a number", key, v)
			}
			*dst = x
		}
	}
	_, s.HasMin = kv["min"]
	_, s.HasMax = kv["max"]
	if fl.Doc != nil {
		s.Doc = strings.TrimSpace(strings.SplitN(fl.Doc.Text(), "\n", 2)[0])
	} else if fl.Comment != nil {
		s.Doc = strings.TrimSpace(fl.Comment.Text())
	}

	if v, ok := kv["colour"]; ok {
		if v != "linear" {
			return f, fmt.Errorf("colour=%q: a colour is always stored linear; write colour", v)
		}
		s.Colour = true
	}
	s.Reference = kv["ref"]
	if _, ok := kv["ref"]; ok && s.Reference == "" {
		return f, fmt.Errorf("ref= must be entity or asset:<type>")
	}
	for key, dst := range map[string]*string{"enum": &s.Enum, "flags": &s.Flags} {
		if v, ok := kv[key]; ok {
			names, err := sc.choices(v)
			if err != nil {
				return f, fmt.Errorf("%s=%s: %v", key, v, err)
			}
			if names == "" {
				return f, fmt.Errorf("%s= needs at least one name", key)
			}
			*dst = names
		}
	}

	f.goType = exprString(fl.Type)
	if sel, ok := fl.Type.(*ast.SelectorExpr); ok {
		if p, real := imported(sc.imports, exprString(sel.X)); p != "" {
			f.goType = real + "." + sel.Sel.Name
		}
	}
	if err := resolveType(&f, fl.Type, kv["kind"], sc); err != nil {
		return f, err
	}
	if s.Kind == core.KindArray {
		elem, ok := core.ParseValueKind(kv["element"])
		if !ok || elem == core.KindArray {
			return f, fmt.Errorf("a core.Array field needs element= naming a non-array kind, such as element=vec3")
		}
		items, err := parseUint32(kv["items"], "items")
		if err != nil {
			return f, fmt.Errorf("a core.Array field needs items= (its maximum length): %v", err)
		}
		s.Element, s.MaxItems = elem, items
	} else if kv["element"] != "" || kv["items"] != "" {
		return f, fmt.Errorf("element= and items= apply only to a core.Array field")
	}
	return f, nil
}

func exprString(e ast.Expr) string {
	switch t := e.(type) {
	case *ast.Ident:
		return t.Name
	case *ast.SelectorExpr:
		return exprString(t.X) + "." + t.Sel.Name
	case *ast.ArrayType:
		if t.Len == nil {
			return "[]" + exprString(t.Elt)
		}
		return "[" + exprString(t.Len) + "]" + exprString(t.Elt)
	case *ast.BasicLit:
		return t.Value
	case *ast.StarExpr:
		return "*" + exprString(t.X)
	}
	return fmt.Sprintf("%T", e)
}

// intBounds holds the bounds and the width of the integer types narrower than
// 64 bits.
func intBounds(name string) (lo, hi string, bits uint8, kind core.ValueKind, ok bool) {
	switch name {
	case "int8":
		return "-128", "127", 8, core.KindInt, true
	case "int16":
		return "-32768", "32767", 16, core.KindInt, true
	case "int32":
		return "-2147483648", "2147483647", 32, core.KindInt, true
	case "int64":
		return "", "", 0, core.KindInt, true
	case "uint8", "byte":
		return "", "255", 8, core.KindUint, true
	case "uint16":
		return "", "65535", 16, core.KindUint, true
	case "uint32":
		return "", "4294967295", 32, core.KindUint, true
	case "uint64":
		return "", "", 0, core.KindUint, true
	}
	return "", "", 0, 0, false
}

// resolveType sets the field's kind and conversion from its Go type.
func resolveType(f *field, e ast.Expr, kindTag string, sc *scope) error {
	setKind := func(k core.ValueKind) error {
		if kindTag != "" && kindTag != k.String() && !(kindTag == "quat" && k == core.KindVec4) {
			return fmt.Errorf("kind=%s does not fit Go type %s", kindTag, f.goType)
		}
		if kindTag == "quat" {
			k = core.KindQuat
		}
		f.schema.Kind = k
		return nil
	}
	imports := sc.imports
	for depth := 0; depth < 8; depth++ {
		switch t := e.(type) {
		case *ast.Ident:
			switch t.Name {
			case "bool":
				f.base = "bool"
				return setKind(core.KindBool)
			case "float32", "float64":
				f.base = t.Name
				if t.Name == "float32" {
					return setKind(core.KindFloat32)
				}
				return setKind(core.KindFloat64)
			case "int", "uint", "uintptr":
				return fmt.Errorf("type %s has a platform-dependent size; use a sized integer", t.Name)
			case "string":
				return fmt.Errorf("type string holds a pointer; use core.Text for a text field")
			}
			if lo, hi, bits, k, ok := intBounds(t.Name); ok {
				f.base = map[core.ValueKind]string{core.KindInt: "int64", core.KindUint: "uint64"}[k]
				f.lo, f.hi = lo, hi
				if hi != "" {
					f.conv = convInt
					f.schema.Bits = bits
				}
				return setKind(k)
			}
			if u, ok := sc.named[t.Name]; ok {
				e, imports = u.expr, u.imports
				continue
			}
			return fmt.Errorf("unsupported type %s", t.Name)
		case *ast.ArrayType:
			elt, ok := t.Elt.(*ast.Ident)
			lit, lok := t.Len.(*ast.BasicLit)
			if !ok || !lok || elt.Name != "float32" {
				return fmt.Errorf("unsupported array type %s: only [2|3|4]float32", f.goType)
			}
			f.base = "[" + lit.Value + "]float32"
			switch lit.Value {
			case "2":
				return setKind(core.KindVec2)
			case "3":
				return setKind(core.KindVec3)
			case "4":
				return setKind(core.KindVec4)
			}
			return fmt.Errorf("unsupported array length %s", lit.Value)
		case *ast.SelectorExpr:
			pkg, ok := t.X.(*ast.Ident)
			if !ok {
				return fmt.Errorf("unsupported type %s", f.goType)
			}
			importPath, real := imported(imports, pkg.Name)
			sc.used[real] = importPath
			switch importPath + "." + t.Sel.Name {
			case "github.com/go-gl/mathgl/mgl32.Vec2":
				f.base = "[2]float32"
				return setKind(core.KindVec2)
			case "github.com/go-gl/mathgl/mgl32.Vec3":
				f.base = "[3]float32"
				return setKind(core.KindVec3)
			case "github.com/go-gl/mathgl/mgl32.Vec4":
				f.base = "[4]float32"
				return setKind(core.KindVec4)
			case "github.com/go-gl/mathgl/mgl32.Quat":
				f.conv = convMglQuat
				f.base = "mgl32.Quat"
				return setKind(core.KindQuat)
			case "uuid.UUID":
				f.base = "uuid.UUID"
				return setKind(core.KindUUID)
			case "github.com/trogonengine/trogon/core.Text":
				f.base = "core.Text" // generated files import core as core
				return setKind(core.KindText)
			case "github.com/trogonengine/trogon/core.Array":
				if kindTag != "" {
					return fmt.Errorf("kind= does not apply to core.Array; use element=")
				}
				f.base, f.conv = "core.Array", convArray
				f.schema.Kind = core.KindArray
				return nil
			}
			return fmt.Errorf("unsupported type %s (supported from other packages: mgl32.Vec2/3/4, mgl32.Quat, uuid.UUID, core.Text, core.Array)", f.goType)
		default:
			return fmt.Errorf("unsupported type %s", f.goType)
		}
	}
	return fmt.Errorf("type %s: named types nest too deeply", f.goType)
}
