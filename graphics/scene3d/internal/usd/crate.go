package usd

import (
	"bytes"
	"context"
	"fmt"
	"strings"
)

type crate struct {
	ctx                context.Context
	data               []byte
	version            int
	sections           map[string]cursor
	tokens, paths      []string
	strings            []uint32
	fields             []field
	sets               []int32
	remaining, lookups int
}
type field struct {
	name  string
	rep   uint64
	value *Value
}

func (c *crate) at(offset uint64) cursor {
	if offset > uint64(len(c.data)) {
		reject("invalid offset")
	}
	return cursor{c.data, int(offset)}
}
func (c *crate) token(i uint32) string {
	if uint64(i) >= uint64(len(c.tokens)) {
		reject("invalid token")
	}
	return c.tokens[i]
}
func (c *crate) str(i uint32) string {
	if uint64(i) >= uint64(len(c.strings)) {
		reject("invalid string")
	}
	return c.token(c.strings[i])
}
func (c *crate) path(i uint32) string {
	if uint64(i) >= uint64(len(c.paths)) {
		reject("invalid path")
	}
	return c.paths[i]
}
func readCrate(ctx context.Context, b []byte) (layer *Layer, err error) {
	defer func() {
		if e := recover(); e != nil {
			if bad, ok := e.(invalidCrate); ok {
				layer = nil
				err = fmt.Errorf("USDC: %s", bad.message)
			} else {
				panic(e)
			}
		}
	}()
	c := crate{ctx: ctx, data: b, sections: map[string]cursor{}, remaining: 20000000, lookups: 3000000}
	header := c.at(8)
	if header.byte() != 0 {
		reject("unsupported crate major version")
	}
	c.version = int(header.byte())
	if c.version < 4 {
		reject("unsupported crate version before 0.4")
	}
	header.take(6)
	toc := c.at(header.u64())
	for range toc.size(128) {
		name := string(bytes.TrimRight(toc.take(16), "\x00"))
		chunk := c.at(toc.u64())
		c.sections[name] = cursor{data: chunk.take(toc.size(len(b)))}
	}
	r := c.sections["TOKENS"]
	count := r.size(500000)
	size := r.size(16 << 20)
	raw := r.block(size)
	if len(raw) != size {
		reject("truncated token block")
	}
	for range count {
		a, next, ok := bytes.Cut(raw, []byte{0})
		if !ok {
			reject("unterminated token")
		}
		c.tokens = append(c.tokens, string(a))
		raw = next
	}
	if r, ok := c.sections["STRINGS"]; ok {
		c.strings = make([]uint32, r.size(500000))
		for i := range c.strings {
			c.strings[i] = r.u32()
		}
	}
	r = c.sections["FIELDS"]
	count = r.size(1000000)
	names := r.integers(count)
	reps := cursor{data: r.block(count * 8)}
	c.fields = make([]field, count)
	for i := range c.fields {
		c.fields[i] = field{name: c.token(uint32(names[i])), rep: reps.u64()}
	}
	r = c.sections["FIELDSETS"]
	c.sets = r.integers(r.size(3000000))
	c.readPaths()
	return c.scene()
}

func (c *crate) readPaths() {
	r := c.sections["PATHS"]
	c.paths = make([]string, r.size(600000))
	n := r.size(len(c.paths))
	ids, names, jumps := r.integers(n), r.integers(n), r.integers(n)
	var stack []string
	// Depth-first path encoding. A positive jump points just beyond
	// the subtree to a sibling. -1 is a last child with descendants.
	var stops []int
	bytesLeft := 32 << 20
	for i, id := range ids {
		for len(stops) > 0 && i >= stops[len(stops)-1] {
			stack = stack[:len(stack)-1]
			stops = stops[:len(stops)-1]
		}
		if id < 0 || int(id) >= len(c.paths) || c.paths[id] != "" {
			reject("invalid path table index")
		}
		path := "/"
		if i != 0 {
			if len(stack) == 0 {
				reject("missing parent")
			}
			parent := stack[len(stack)-1]
			name := names[i]
			if name < 0 {
				path = parent + "." + c.token(uint32(-name))
			} else {
				path = strings.TrimSuffix(parent, "/") + "/" + c.token(uint32(name))
			}
		}
		bytesLeft -= len(path)
		if bytesLeft < 0 || len(path) > 4096 {
			reject("path budget exceeded")
		}
		c.paths[id] = path
		if j := int(jumps[i]); j > 0 || j == -1 {
			end := n
			if len(stops) > 0 {
				end = stops[len(stops)-1]
			}
			if j > 0 {
				if j > end-i {
					reject("invalid path jump")
				}
				end = i + j
			}
			if len(stack) > 128 {
				reject("path tree too deep")
			}
			stack = append(stack, path)
			stops = append(stops, end)
		}
	}
}
func (c *crate) scene() (*Layer, error) {
	r := c.sections["SPECS"]
	n := r.size(500000)
	paths, sets, types := r.integers(n), r.integers(n), r.integers(n)
	l := newLayer()
	// Specs need not be stored in parent-first order.
	var ensure func(string) *Prim
	ensure = func(path string) *Prim {
		if p := l.Paths[path]; p != nil {
			return p
		}
		slash := strings.LastIndexByte(path, '/')
		if slash < 0 || strings.Count(path, "/") > 128 {
			reject("invalid prim hierarchy")
		}
		parent := ensure(path[:max(1, slash)])
		child, err := l.add(parent, path[slash+1:], "")
		if err != nil {
			reject(err.Error())
		}
		return child
	}
	for i, kind := range types {
		if err := c.ctx.Err(); err != nil {
			return nil, err
		}
		if kind != 1 && kind != 6 && kind != 7 && kind != 8 && kind != 10 {
			continue
		}
		path := c.path(uint32(paths[i]))
		if strings.ContainsAny(path, "[]") {
			continue
		}
		base, name, _ := strings.Cut(path, ".")
		p := ensure(base)
		var attr Value
		if kind == 8 {
			attr.Type = "rel"
		}
		for k := int(sets[i]); ; k++ {
			c.lookups--
			if c.lookups < 0 || k < 0 || k >= len(c.sets) {
				reject("invalid field set")
			}
			id := int(c.sets[k])
			if id == -1 {
				break
			}
			if id < 0 || id >= len(c.fields) {
				reject("invalid field")
			}
			f := &c.fields[id]
			switch f.name {
			case "typeName", "default", "interpolation", "elementSize", "weight", "bindMaterialAs", "targetPaths", "connectionPaths", "timeSamples",
				"upAxis", "metersPerUnit", "defaultPrim", "displayName", "references", "active", "timeCodesPerSecond", "startTimeCode", "endTimeCode", "subLayers", "specifier", "inactiveIds", "primChildren",
				"subLayerOffsets", "payload", "inheritPaths", "specializes", "variantSelection", "variantSetNames", "framesPerSecond", "clips", "clipSets", "propertyOrder", "apiSchemas", "kind":
			default:
				continue
			}
			if f.value == nil {
				v := c.value(f.rep, 0)
				f.value = &v
			}
			v := *f.value
			if name == "" {
				key := f.name
				v.Authored = true
				switch key {
				case "inheritPaths":
					key = "inherits"
				case "variantSetNames":
					key = "variantSets"
				case "variantSelection":
					for j := 0; j+1 < len(v.Strings); j += 2 {
						p.Fields["variant:"+v.Strings[j]] = Value{Strings: []string{v.Strings[j+1]}, Authored: true}
					}
					continue
				case "specifier":
					if len(v.Numbers) != 1 || v.Numbers[0] < 0 || v.Numbers[0] > 2 {
						reject("invalid specifier")
					}
					p.Specifier = [...]string{"def", "over", "class"}[int(v.Numbers[0])]
					continue
				}
				p.Fields[key] = v
				if key == "typeName" {
					p.Kind = p.Text(key)
				}
			} else {
				switch f.name {
				case "typeName":
					if len(v.Strings) != 0 {
						attr.Type = v.Strings[0]
					}
				case "default", "targetPaths":
					attr.Authored = true
					attr.HasDefault = f.name == "default" && byte(f.rep>>48) != tValueBlock
					attr.Numbers, attr.Strings, attr.IDs, attr.Edits = v.Numbers, v.Strings, v.IDs, v.Edits
				case "timeSamples":
					attr.Authored = true
					attr.Samples = v.Samples
				case "connectionPaths":
					v.Authored = true
					p.Fields[name+".connect"] = v
				case "interpolation", "elementSize", "weight", "bindMaterialAs":
					if err := attr.attributeMetadata(f.name, v); err != nil {
						return nil, err
					}
				}
			}
		}
		if name != "" {
			if len(attr.IDs) == 0 && len(attr.Samples) > 0 {
				attr.IDs = attr.Samples[0].IDs
			}
			if len(attr.Numbers) == 0 && len(attr.Samples) > 0 {
				attr.Numbers = attr.Samples[0].Numbers
			}
			p.Fields[name] = attr
		}
	}
	// SPECS may be sorted by path or storage index. Restore the explicit
	// namespace order so both layer encodings traverse the same children.
	for _, p := range l.Paths {
		order := p.Fields["primChildren"].Strings
		if len(order) < 2 || len(order) != len(p.Children) {
			continue
		}
		byName := make(map[string]*Prim, len(order))
		for _, child := range p.Children {
			byName[child.Name] = child
		}
		for i, name := range order {
			child := byName[name]
			if child == nil {
				reject("inconsistent primChildren names")
			}
			p.Children[i] = child
			delete(byName, name)
		}
	}
	return l, nil
}
