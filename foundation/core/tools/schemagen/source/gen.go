package source

import (
	"bytes"
	"fmt"
	"go/format"
	"maps"
	"slices"
	"strconv"

	"github.com/trogonengine/trogon/foundation/core"
)

// kindNames maps a kind to its Value constructor, accessor and constant.
func kindNames(k core.ValueKind) (ctor, acc, konst string) {
	switch k {
	case core.KindBool:
		return "BoolValue", "Bool", "KindBool"
	case core.KindInt:
		return "IntValue", "Int", "KindInt"
	case core.KindUint:
		return "UintValue", "Uint", "KindUint"
	case core.KindFloat32:
		return "Float32Value", "Float32", "KindFloat32"
	case core.KindFloat64:
		return "Float64Value", "Float64", "KindFloat64"
	case core.KindVec2:
		return "Vec2Value", "Vec2", "KindVec2"
	case core.KindVec3:
		return "Vec3Value", "Vec3", "KindVec3"
	case core.KindVec4:
		return "Vec4Value", "Vec4", "KindVec4"
	case core.KindQuat:
		return "QuatValue", "Quat", "KindQuat"
	case core.KindUUID:
		return "UUIDValue", "UUID", "KindUUID"
	case core.KindText:
		return "TextValue", "Text", "KindText"
	case core.KindArray:
		return "ArrayValue", "Array", "KindArray"
	}
	panic("unknown kind " + k.String())
}

func className(c core.PersistenceClass) string {
	switch c {
	case core.Authored:
		return "core.Authored"
	case core.Editor:
		return "core.Editor"
	case core.Runtime:
		return "core.Runtime"
	}
	return "core.Derived"
}

// getter returns the expression that reads field f of *c as a core.Value.
func (f *field) getter() string {
	ctor, _, _ := kindNames(f.schema.Kind)
	if f.conv == convMglQuat {
		return fmt.Sprintf("core.QuatValue([4]float32{c.%[1]s.V[0], c.%[1]s.V[1], c.%[1]s.V[2], c.%[1]s.W})", f.goName)
	}
	if f.conv == convArray {
		_, _, elem := kindNames(f.schema.Element)
		x := "c." + f.goName
		if f.goType != f.base {
			x = "core.Array(" + x + ")"
		}
		return fmt.Sprintf("core.ArrayValue(%s(%s, core.%s))", typedArrayFunc, x, elem)
	}
	if f.goType == f.base {
		return fmt.Sprintf("core.%s(c.%s)", ctor, f.goName)
	}
	return fmt.Sprintf("core.%s(%s(c.%s))", ctor, f.base, f.goName)
}

func floatLit(x float64) string { return strconv.FormatFloat(x, 'g', -1, 64) }

// typedArrayFunc names the helper that gives a zero core.Array its field's
// typed empty value, so a new component's array fields are valid.
const typedArrayFunc = "schemagenTypedArray"

// checked reports whether the generated setter validates the whole value
// against the field schema: arrays (element kind, length, each element)
// and the enum and flags choices of an integer.
func (f *field) checked() bool {
	return f.conv == convArray || f.schema.Enum != "" || f.schema.Flags != ""
}

// schemaLit returns the field's schema as a Go composite literal. The
// setter's copy leaves out the unit and doc, which validation never reads.
func (f *field) schemaLit(docs bool) string {
	var b bytes.Buffer
	s := f.schema
	_, _, konst := kindNames(s.Kind)
	fmt.Fprintf(&b, "{ID: %d, Name: %q, Kind: core.%s", s.ID, s.Name, konst)
	if s.Kind == core.KindArray {
		_, _, elem := kindNames(s.Element)
		fmt.Fprintf(&b, ", Element: core.%s, MaxItems: %d", elem, s.MaxItems)
	}
	fmt.Fprintf(&b, ", Class: %s", className(s.Class))
	if s.HasMin {
		fmt.Fprintf(&b, ", Min: %s, HasMin: true", floatLit(s.Min))
	}
	if s.HasMax {
		fmt.Fprintf(&b, ", Max: %s, HasMax: true", floatLit(s.Max))
	}
	if s.Bits != 0 {
		fmt.Fprintf(&b, ", Bits: %d", s.Bits)
	}
	if docs && s.Unit != "" {
		fmt.Fprintf(&b, ", Unit: %q", s.Unit)
	}
	if docs && s.Doc != "" {
		fmt.Fprintf(&b, ", Doc: %q", s.Doc)
	}
	if s.Reference != "" {
		fmt.Fprintf(&b, ", Reference: %q", s.Reference)
	}
	if s.Enum != "" {
		fmt.Fprintf(&b, ", Enum: %q", s.Enum)
	}
	if s.Flags != "" {
		fmt.Fprintf(&b, ", Flags: %q", s.Flags)
	}
	if s.Colour {
		b.WriteString(", Colour: true")
	}
	b.WriteString("}")
	return b.String()
}

// generate returns the gofmt-ed generated file for a package.
func generate(info *Package, source string) ([]byte, error) {
	var b bytes.Buffer
	p := func(format string, args ...any) { fmt.Fprintf(&b, format, args...) }

	p("// Component IDs, from the %s lines.\nconst (\n", directive)
	for _, c := range info.comps {
		p("\t%sComponentID core.ComponentID = %d\n", c.goName, c.schema.ID)
	}
	p(")\n\n")
	if info.firstID != 0 {
		p("// FirstComponentID is the first ID of this game's component namespace,\n")
		p("// recorded as first_id in its schema.lock. Pass it to world.RegisterGame.\n")
		p("const FirstComponentID core.ComponentID = %d\n\n", info.firstID)
	}

	if info.firstID != 0 {
		p("// RegisterSchemas registers the schema of every component in this package\n")
		p("// with r as one game batch above FirstComponentID: all or none.\n")
		p("func RegisterSchemas(r *core.SchemaRegistry) error {\n\treturn r.RegisterGame(FirstComponentID,\n")
		for _, c := range info.comps {
			p("\t\t%s{}.Schema(),\n", c.goName)
		}
		p("\t)\n}\n")
	} else {
		p("// RegisterSchemas registers the schema of every component in this package\n")
		p("// with r, in ID order. A plugin calls it from Build.\n")
		p("func RegisterSchemas(r *core.SchemaRegistry) error {\n\tfor _, s := range []core.ComponentSchema{\n")
		for _, c := range info.comps {
			p("\t\t%s{}.Schema(),\n", c.goName)
		}
		p("\t} {\n\t\tif err := r.Register(s); err != nil {\n\t\t\treturn err\n\t\t}\n\t}\n\treturn nil\n}\n")
	}

	for _, c := range info.comps {
		genComponent(&b, &c)
	}
	if slices.ContainsFunc(info.comps, func(c component) bool {
		return slices.ContainsFunc(c.fields, func(f field) bool { return f.conv == convArray })
	}) {
		p("\n// %s returns a, or the typed empty array when a is the zero\n", typedArrayFunc)
		p("// handle, so a component's zero value holds valid empty arrays.\n")
		p("func %s(a core.Array, element core.ValueKind) core.Array {\n", typedArrayFunc)
		p("\tif a == (core.Array{}) {\n\t\ta, _ = core.NewArray(element, nil)\n\t}\n\treturn a\n}\n")
	}

	// Imports go last, so only the packages the code uses are imported.
	var head bytes.Buffer
	fmt.Fprintf(&head, "// Code generated by schemagen from the god3 schema tags in %s. DO NOT EDIT.\n\n", source)
	fmt.Fprintf(&head, "package %s\n\nimport (\n", info.name)
	paths := []string{"github.com/trogonengine/trogon/foundation/core"}
	for _, name := range slices.Sorted(maps.Keys(info.imports)) {
		if bytes.Contains(b.Bytes(), []byte(name+".")) {
			paths = append(paths, info.imports[name])
		}
	}
	slices.Sort(paths)
	for _, path := range slices.Compact(paths) {
		fmt.Fprintf(&head, "\t%q\n", path)
	}
	head.WriteString(")\n\n")
	head.Write(b.Bytes())

	out, err := format.Source(head.Bytes())
	if err != nil {
		return nil, fmt.Errorf("generated code does not parse: %w\n%s", err, head.Bytes())
	}
	return out, nil
}

func genComponent(b *bytes.Buffer, c *component) {
	p := func(format string, args ...any) { fmt.Fprintf(b, format, args...) }
	name := strconv.Quote(c.schema.Name)
	g := c.goName

	p("\n// Schema returns the schema of %s.\n", g)
	p("func (%s) Schema() core.ComponentSchema {\n\treturn core.ComponentSchema{\n", g)
	p("\t\tID: %d, Name: %s, Version: %d,\n", c.schema.ID, name, c.schema.Version)
	if c.schema.Doc != "" {
		p("\t\tDoc: %s,\n", strconv.Quote(c.schema.Doc))
	}
	p("\t\tFields: []core.FieldSchema{\n")
	for _, f := range c.fields {
		p("\t\t\t%s,\n", f.schemaLit(true))
	}
	p("\t\t},\n\t}\n}\n")

	p("\n// GetField returns the value of the field with the given ID, and false\n// if %s has no such field.\n", g)
	p("func (c *%s) GetField(id core.FieldID) (core.Value, bool) {\n\tswitch id {\n", g)
	for _, f := range c.fields {
		p("\tcase %d:\n\t\treturn %s, true\n", f.schema.ID, f.getter())
	}
	p("\t}\n\treturn core.Value{}, false\n}\n")

	p("\n// SetField sets the field with the given ID. It fails if %s has no such\n// field, if v is of another kind, or if v does not fit the Go field.\n", g)
	p("func (c *%s) SetField(id core.FieldID, v core.Value) error {\n\tswitch id {\n", g)
	for _, f := range c.fields {
		_, acc, konst := kindNames(f.schema.Kind)
		p("\tcase %d:\n", f.schema.ID)
		p("\t\tif v.Kind() != core.%s {\n\t\t\treturn core.KindMismatch(%s, id, core.%s, v)\n\t\t}\n", konst, name, konst)
		if f.checked() {
			p("\t\tf := core.FieldSchema%s\n\t\tif err := f.ValidateValue(v); err != nil {\n\t\t\treturn err\n\t\t}\n", f.schemaLit(false))
		}
		switch f.conv {
		case convMglQuat:
			lit := "mgl32.Quat{W: q[3], V: mgl32.Vec3{q[0], q[1], q[2]}}"
			if f.goType != f.base {
				lit = f.goType + "(" + lit + ")"
			}
			p("\t\tq := v.Quat()\n\t\tc.%s = %s\n", f.goName, lit)
		case convInt:
			p("\t\tn := v.%s()\n", acc)
			switch {
			case f.lo != "":
				p("\t\tif n < %s || n > %s {\n", f.lo, f.hi)
			default:
				p("\t\tif n > %s {\n", f.hi)
			}
			p("\t\t\treturn core.IntOverflow(%s, id, v)\n\t\t}\n\t\tc.%s = %s(n)\n", name, f.goName, f.goType)
		default:
			if f.goType == f.base {
				p("\t\tc.%s = v.%s()\n", f.goName, acc)
			} else {
				p("\t\tc.%s = %s(v.%s())\n", f.goName, f.goType, acc)
			}
		}
		p("\t\treturn nil\n")
	}
	p("\t}\n\treturn core.UnknownField(%s, id)\n}\n", name)

	if slices.ContainsFunc(c.fields, func(f field) bool { return f.checked() }) {
		p("\n// RestoreField puts back a value that GetField returned for the field. Unlike\n// SetField it takes enum values, flags and arrays the schema does not allow,\n// which code that writes the struct itself can leave there.\n")
		p("func (c *%s) RestoreField(id core.FieldID, v core.Value) error {\n\tswitch id {\n", g)
		for _, f := range c.fields {
			if !f.checked() {
				continue
			}
			_, acc, konst := kindNames(f.schema.Kind)
			p("\tcase %d:\n", f.schema.ID)
			p("\t\tif v.Kind() != core.%s {\n\t\t\treturn core.KindMismatch(%s, id, core.%s, v)\n\t\t}\n", konst, name, konst)
			if f.goType == f.base && f.conv != convInt {
				p("\t\tc.%s = v.%s()\n", f.goName, acc)
			} else {
				p("\t\tc.%s = %s(v.%s())\n", f.goName, f.goType, acc)
			}
			p("\t\treturn nil\n")
		}
		p("\t}\n\treturn c.SetField(id, v)\n}\n")
	}

	p("\n// HashState feeds the authored and runtime fields of %s to h in field ID\n// order, after the component ID. Editor and derived fields are not\n// simulation state and are left out.\n", g)
	p("func (c *%s) HashState(h *core.StateHasher) {\n\th.Uint32(%d)\n", g, c.schema.ID)
	for _, f := range c.fields {
		if core.HashedClasses.Has(f.schema.Class) {
			p("\th.Value(%s)\n", f.getter())
		}
	}
	p("}\n")

	p("\n// AppendState appends the fields of %s whose class is in classes to dst,\n// in the binary field encoding (see core.AppendField). Derived fields are\n// never written.\n", g)
	p("func (c *%s) AppendState(dst []byte, classes core.ClassMask) []byte {\n", g)
	for _, f := range c.fields {
		if f.schema.Class == core.Derived {
			continue
		}
		p("\tif classes.Has(%s) {\n\t\tdst = core.AppendField(dst, %d, %s)\n\t}\n", className(f.schema.Class), f.schema.ID, f.getter())
	}
	p("\treturn dst\n}\n")

	p("\n// DecodeState sets the fields held in src, written by AppendState. A field\n// whose class is not in classes, or a derived field, is an error wrapping\n// core.ErrPersistClass: data for one use never carries another use's\n// fields. Unknown field IDs, such as retired fields in old data, are\n// skipped. Fields not in src keep their values.\n")
	p("func (c *%s) DecodeState(src []byte, classes core.ClassMask) error {\n", g)
	p("\td := core.NewFieldDecoder(src)\n\tfor d.Next() {\n\t\tvar class core.PersistenceClass\n\t\tswitch d.Field() {\n")
	byClass := map[core.PersistenceClass][]string{}
	for _, f := range c.fields {
		byClass[f.schema.Class] = append(byClass[f.schema.Class], strconv.Itoa(int(f.schema.ID)))
	}
	for cl := core.Authored; cl <= core.Derived; cl++ {
		if ids := byClass[cl]; len(ids) > 0 {
			p("\t\tcase %s:\n\t\t\tclass = %s\n", joinComma(ids), className(cl))
		}
	}
	p("\t\tdefault:\n\t\t\tcontinue\n\t\t}\n")
	p("\t\tif class == core.Derived || !classes.Has(class) {\n\t\t\treturn core.ClassNotStored(%s, d.Field(), class)\n\t\t}\n", name)
	p("\t\tif err := c.SetField(d.Field(), d.Value()); err != nil {\n\t\t\treturn err\n\t\t}\n\t}\n\treturn d.Err()\n}\n")
}

func joinComma(s []string) string {
	out := ""
	for i, x := range s {
		if i > 0 {
			out += ", "
		}
		out += x
	}
	return out
}
