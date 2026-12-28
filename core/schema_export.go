package core

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// JSONSchemaDialect is the JSON Schema version [SchemaRegistry.ExportJSONSchema]
// writes.
const JSONSchemaDialect = "https://json-schema.org/draft/2020-12/schema"

// jsonSchemaDoc is the exported document. Struct fields marshal in
// declaration order and maps in sorted key order, so the output is the same
// bytes for the same registry.
type jsonSchemaDoc struct {
	Schema     string                   `json:"$schema"`
	ID         string                   `json:"$id"`
	Title      string                   `json:"title"`
	SchemaHash string                   `json:"x-god3-schema-hash"`
	Defs       map[string]jsonComponent `json:"$defs"`
}

type jsonComponent struct {
	Type                 string                  `json:"type"`
	Description          string                  `json:"description,omitempty"`
	ID                   uint32                  `json:"x-god3-id"`
	Version              uint32                  `json:"x-god3-version"`
	AdditionalProperties bool                    `json:"additionalProperties"`
	Properties           map[string]jsonProperty `json:"properties"`
}

type jsonProperty struct {
	Type        string   `json:"type"`
	Format      string   `json:"format,omitempty"`
	Description string   `json:"description,omitempty"`
	Minimum     *float64 `json:"minimum,omitempty"`
	Maximum     any      `json:"maximum,omitempty"` // float64, or an exact uint64 flag mask
	Enum        []int    `json:"enum,omitempty"`
	Items       any      `json:"items,omitempty"`
	MinItems    int      `json:"minItems,omitempty"`
	MaxItems    int      `json:"maxItems,omitempty"`
	MaxLength   int      `json:"maxLength,omitempty"`
	ReadOnly    bool     `json:"readOnly,omitempty"`
	ID          uint32   `json:"x-god3-id,omitempty"`
	Kind        string   `json:"x-god3-kind"`
	Class       string   `json:"x-god3-class,omitempty"`
	Unit        string   `json:"x-god3-unit,omitempty"`
	Reference   string   `json:"x-god3-reference,omitempty"`
	EnumNames   []string `json:"x-god3-enum,omitempty"`
	FlagNames   []string `json:"x-god3-flags,omitempty"`
	Colour      bool     `json:"x-god3-colour,omitempty"`
}

type jsonNumber struct {
	Type    string   `json:"type"`
	Minimum *float64 `json:"minimum,omitempty"`
	Maximum *float64 `json:"maximum,omitempty"`
}

// ExportJSONSchema returns every registered component as a JSON Schema
// (draft 2020-12) document, the form agents read through schema.components
// (blueprint §10). Each component is one entry of "$defs", keyed by its
// stable name: an object whose properties are its fields, keyed by stable
// field name, with their kinds, ranges and units. Extension keywords carry
// what JSON Schema has no word for: "x-god3-id" (component or field ID),
// "x-god3-version", "x-god3-kind", "x-god3-class" (persistence class),
// "x-god3-unit", and the registry's "x-god3-schema-hash" (see
// [SchemaRegistry.Hash]). Derived fields are marked readOnly: nothing may
// set them.
//
// Vectors are arrays of 2 to 4 numbers and quaternions arrays of 4 (x, y,
// z, w). A UUID is a string in the standard form. "x-god3-reference"
// identifies its target type. "x-god3-colour" marks a linear colour.
// "x-god3-enum" and "x-god3-flags" list names by value and bit index
// respectively, starting at zero.
//
// The output is canonical: the same registry always gives the same bytes,
// indented with two spaces and ending in a newline.
func (r *SchemaRegistry) ExportJSONSchema() ([]byte, error) {
	doc := jsonSchemaDoc{
		Schema:     JSONSchemaDialect,
		ID:         "god3:schema/components",
		Title:      "god3 components",
		SchemaHash: fmt.Sprintf("%016x", r.Hash()),
		Defs:       make(map[string]jsonComponent, len(r.comps)),
	}
	for i := range r.comps {
		c := &r.comps[i]
		jc := jsonComponent{
			Type:        "object",
			Description: c.Doc,
			ID:          uint32(c.ID),
			Version:     c.Version,
			Properties:  make(map[string]jsonProperty, len(c.Fields)),
		}
		for j := range c.Fields {
			jc.Properties[c.Fields[j].Name] = jsonFieldProperty(&c.Fields[j])
		}
		doc.Defs[c.Name] = jc
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("core: export JSON schema: %w", err)
	}
	return append(out, '\n'), nil
}

func jsonFieldProperty(f *FieldSchema) jsonProperty {
	p := jsonProperty{
		Description: f.Doc,
		ReadOnly:    f.Class == Derived,
		ID:          uint32(f.ID),
		Kind:        f.Kind.String(),
		Class:       f.Class.String(),
		Unit:        f.Unit,
		Reference:   f.Reference,
		Colour:      f.Colour,
	}
	var lo, hi *float64
	if f.HasMin {
		lo = new(f.Min)
	}
	if f.HasMax {
		hi = new(f.Max)
	}
	if f.Bits != 0 && f.Enum == "" && f.Flags == "" { // those are narrower still
		least, most := 0.0, math.Ldexp(1, int(f.Bits))-1
		if f.Kind == KindInt {
			least, most = -math.Ldexp(1, int(f.Bits)-1), math.Ldexp(1, int(f.Bits)-1)-1
		}
		if lo == nil || *lo < least {
			lo = &least
		}
		if hi == nil || *hi > most {
			hi = &most
		}
	}
	switch f.Kind {
	case KindArray:
		elem := f.ElementSchema()
		item := jsonFieldProperty(&elem)
		// Only the parent field has an ID, class, unit and description.
		item.ID, item.Class, item.Unit, item.Description, item.ReadOnly = 0, "", "", "", false
		p.Reference, p.Colour = "", false
		p.Type, p.MaxItems, p.Items = "array", int(f.MaxItems), item
	case KindBool:
		p.Type = "boolean"
	case KindInt, KindUint, KindFloat32, KindFloat64:
		p.Type, p.Minimum = "integer", lo
		if f.Kind == KindFloat32 || f.Kind == KindFloat64 {
			p.Type = "number"
		}
		if hi != nil {
			p.Maximum = *hi
		}
		if f.Kind == KindUint && (lo == nil || *lo < 0) {
			p.Minimum = new(0.0)
		}
		if f.Enum != "" {
			p.EnumNames = strings.Split(f.Enum, "|")
			p.Enum = make([]int, len(p.EnumNames))
			for i := range p.Enum {
				p.Enum[i] = i
			}
		}
		if f.Flags != "" {
			p.FlagNames = strings.Split(f.Flags, "|")
			mask := uint64(1)<<len(p.FlagNames) - 1
			if hi == nil || *hi >= float64(mask) {
				p.Maximum = mask
			}
		}
	case KindUUID:
		p.Type, p.Format = "string", "uuid"
	case KindText:
		// maxLength counts characters and the limit is in bytes, so this is
		// an upper bound: the engine rejects text over MaxTextLen bytes.
		p.Type, p.MaxLength = "string", MaxTextLen
	default: // vectors and quaternions
		n := f.Kind.float32Lanes()
		p.Type, p.MinItems, p.MaxItems = "array", n, n
		p.Items = &jsonNumber{Type: "number", Minimum: lo, Maximum: hi}
	}
	return p
}
