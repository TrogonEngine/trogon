package usd

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

type parser struct {
	ctx                                   context.Context
	layer                                 *Layer
	src, tok                              string
	pos, tokens, fields, numbers, strings int
	kind                                  byte
	comma                                 bool
	err                                   error
}

func (p *parser) fail(msg string) {
	if p.err == nil {
		p.err = errors.New(msg)
	}
	p.kind = 0
	p.tok = ""
}
func (p *parser) next() {
	p.kind = 0
	p.tok = ""
	p.comma = false
	if p.err != nil {
		return
	}
	p.tokens++
	if p.tokens%4096 == 0 {
		if p.err = p.ctx.Err(); p.err != nil {
			return
		}
	}
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		switch c {
		case ' ', '\n', '\r', '\t', ',', ';':
			p.comma = p.comma || c == ','
			p.pos++
			continue
		case '#':
			for p.pos < len(p.src) && p.src[p.pos] != '\n' {
				p.pos++
			}
			continue
		}
		start := p.pos
		p.pos++
		p.kind = c
		switch c {
		case '{', '}', '(', ')', '[', ']', '=', ':':
			p.tok = p.src[start:p.pos]
		case '"', '\'', '@', '<':
			end := c
			if c == '<' {
				end = '>'
			}
			delim := string(end)
			if (c == '"' || c == '\'' || c == '@') && strings.HasPrefix(p.src[start:], strings.Repeat(delim, 3)) {
				delim = strings.Repeat(delim, 3)
				p.pos += 2
			}
			start = p.pos
			for p.pos < len(p.src) {
				if strings.HasPrefix(p.src[p.pos:], delim) {
					p.tok = p.src[start:p.pos]
					p.pos += len(delim)
					if c == '"' && len(delim) == 1 && strings.Contains(p.tok, "\\") {
						if s, e := strconv.Unquote("\"" + p.tok + "\""); e == nil {
							p.tok = s
						}
					}
					return
				}
				if p.src[p.pos] == '\\' && (c == '"' || c == '\'') {
					p.pos++
				}
				p.pos++
			}
			p.fail("unterminated string or path")
		default:
			p.kind = 'w'
			for p.pos < len(p.src) {
				a := p.src[p.pos]
				if a <= ' ' || strings.IndexByte("()[]{}=,;#@<>\"'", a) >= 0 || a == ':' && isNumber(c) {
					break
				}
				p.pos++
			}
			p.tok = p.src[start:p.pos]
		}
		return
	}
}
func isNumber(c byte) bool { return c >= '0' && c <= '9' || c == '+' || c == '-' || c == '.' }
func (p *parser) take(kind byte) bool {
	if p.kind != kind {
		return false
	}
	p.next()
	return true
}
func (p *parser) expect(kind byte) {
	if !p.take(kind) {
		p.fail(fmt.Sprintf("expected %c, found %.60q", kind, p.tok))
	}
}
func (p *parser) word() string {
	name := p.tok
	if p.kind != 'w' && p.kind != '"' && p.kind != '\'' {
		p.fail("expected identifier")
		return ""
	}
	p.next()
	return name
}
func (p *parser) number() float64 {
	n, err := strconv.ParseFloat(p.tok, 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) || math.Abs(n) > math.MaxFloat32 {
		p.fail("invalid number")
		return 0
	}
	p.next()
	return n
}
func (p *parser) skip(depth int) {
	if depth > 128 {
		p.fail("excessive nesting")
		return
	}
	var end byte
	switch p.kind {
	case '(':
		end = ')'
	case '[':
		end = ']'
	case '{':
		end = '}'
	}
	p.next()
	if end != 0 {
		for p.kind != 0 && p.kind != end {
			p.skip(depth + 1)
		}
		p.expect(end)
	}
}
func (p *parser) value(v *Value, depth int) {
	if depth > 16 || p.numbers >= 20000000 || p.strings >= 1000000 {
		p.fail("value budget exceeded")
		return
	}
	switch p.kind {
	case '(', '[':
		end := p.kind + 1
		if p.kind == '[' {
			end = ']'
		}
		p.next()
		for p.kind != 0 && p.kind != end {
			p.value(v, depth+1)
		}
		p.expect(end)
	case '{':
		p.skip(0) // dictionaries such as customData
	case 'w', '"', '\'', '<', '@':
		if p.kind == 'w' && isNumber(p.tok[0]) {
			p.numbers++
			v.Numbers = append(v.Numbers, p.number())
			return
		}
		file := p.kind == '@'
		s := p.tok
		p.next()
		if file && p.kind == '<' {
			s += "#" + p.tok
			p.next()
		}
		v.Strings = append(v.Strings, s)
		p.strings++
	default:
		p.fail("expected attribute value")
	}
}
func (p *parser) fieldValue(name string, v *Value) {
	if name != "ids" && name != "invisibleIds" && name != "inactiveIds" {
		p.value(v, 0)
		return
	}
	if !p.take('[') {
		p.fail("expected an array of IDs")
		return
	}
	for p.kind != 0 && p.kind != ']' {
		id, err := strconv.ParseInt(p.tok, 10, 64)
		if err != nil || p.kind != 'w' || p.numbers >= 20000000 {
			p.fail("invalid or excessive IDs")
			return
		}
		v.IDs = append(v.IDs, id)
		p.numbers++
		p.next()
	}
	p.expect(']')
}

func editOp(s string) bool {
	switch s {
	case "prepend", "append", "delete", "add", "reorder":
		return true
	}
	return false
}

func (p *parser) list(v *Value, op string, tokens bool) {
	e := Edit{Op: op}
	many := p.take('[')
	if !many && p.kind == 'w' && p.tok == "None" {
		p.next()
	} else {
		for p.kind != 0 && (!many || p.kind != ']') {
			p.count()
			item := Item{Scale: 1}
			if tokens {
				item.Target = p.word()
			} else {
				file := p.kind == '@'
				// next skips commas. An asset followed by a comma and an
				// internal reference forms two entries, not an asset target.
				if file {
					item.Asset = p.tok
					p.next()
				}
				if p.kind == '<' && (!file || !p.comma) {
					item.Target = p.tok
					p.next()
				} else if !file {
					p.fail("expected an asset or scene path")
					return
				}
				if file && item.Asset == "" || !file && item.Target == "" {
					p.fail("empty composition path")
					return
				}
				if p.kind == '(' && (file || strings.HasPrefix(item.Target, "/")) {
					// A relationship may have attribute metadata after the target.
					before := *p
					p.next()
					if p.tok == "offset" || p.tok == "scale" || p.tok == "customData" {
						for p.kind != 0 && p.kind != ')' {
							k := p.word()
							p.expect('=')
							switch k {
							case "offset":
								item.Offset = p.number()
							case "scale":
								item.Scale = p.number()
							default:
								p.skip(0)
							}
						}
						p.expect(')')
					} else {
						*p = before
					}
				}
			}
			e.Items = append(e.Items, item)
			if !many {
				break
			}
		}
		if many {
			p.expect(']')
		}
	}
	v.Edits = append(v.Edits, e)
	v.Authored = true
}

// The clips field has a dictionary per clip set with independently
// composable entries. Other metadata dictionaries stay opaque.
func (p *parser) dictionary(depth int) map[string]Value {
	if depth > 2 {
		p.fail("excessive clip dictionary depth")
		return nil
	}
	p.expect('{')
	values := map[string]Value{}
	for p.kind != 0 && p.kind != '}' {
		p.count()
		typ := p.word()
		if p.take('[') {
			p.expect(']')
		}
		key := p.word()
		p.expect('=')
		v := Value{Authored: true, Type: typ}
		if typ == "dictionary" {
			v.Dict = p.dictionary(depth + 1)
		} else {
			p.value(&v, 0)
		}
		values[key] = v
	}
	p.expect('}')
	return values
}

func (p *parser) metadata(dst map[string]Value) {
	if !p.take('(') {
		return
	}
	for p.kind != 0 && p.kind != ')' {
		name := p.word()
		op := ""
		if editOp(name) {
			op = name
		}
		for p.kind == 'w' {
			name = p.word()
		}
		if p.take('=') {
			switch name {
			case "clips":
				dst[name] = Value{Dict: p.dictionary(1), Authored: true}
				continue
			case "variants":
				p.expect('{')
				for p.kind != 0 && p.kind != '}' {
					if p.word() != "string" {
						p.fail("expected variant selection")
						return
					}
					set := p.word()
					p.expect('=')
					dst["variant:"+set] = Value{Strings: []string{p.word()}, Authored: true}
					p.count()
				}
				p.expect('}')
				continue
			case "references", "payload", "subLayers", "inherits", "specializes", "variantSets", "clipSets", "apiSchemas":
				v := dst[name]
				p.list(&v, op, name == "variantSets" || name == "clipSets" || name == "apiSchemas")
				dst[name] = v
				continue
			}
			v := Value{Authored: true}
			p.fieldValue(name, &v)
			if p.kind == '(' {
				p.skip(0)
			}
			dst[name] = v
		}
		p.count()
	}
	p.expect(')')
}
func (p *parser) count() {
	p.fields++
	if p.fields > 500000 {
		p.fail("too many fields")
	}
}
func (p *parser) body(node *Prim, depth int) {
	if depth > 128 {
		p.fail("excessive hierarchy depth")
		return
	}
	for p.kind != 0 && p.kind != '}' {
		p.count()
		typ := p.word()
		switch typ {
		case "def", "over", "class":
			kind := ""
			if p.kind == 'w' {
				kind = p.word()
			}
			name := p.word()
			if p.err != nil {
				return
			}
			child, err := p.layer.add(node, name, kind)
			if err != nil {
				p.fail(err.Error())
				return
			}
			child.Specifier = typ
			p.metadata(child.Fields)
			p.expect('{')
			p.body(child, depth+1)
		case "variantSet":
			set := p.word()
			p.expect('=')
			p.expect('{')
			for p.kind != 0 && p.kind != '}' {
				child, err := p.layer.add(node, "{"+set+"="+p.word()+"}", "")
				if err != nil {
					p.fail(err.Error())
					return
				}
				p.metadata(child.Fields)
				p.expect('{')
				p.body(child, depth+1)
			}
			p.expect('}')
		default:
			if typ == "reorder" && (p.tok == "properties" || p.tok == "nameChildren") {
				key := p.word()
				p.expect('=')
				v := Value{Authored: true}
				p.value(&v, 0)
				if key == "properties" {
					node.Fields["propertyOrder"] = v
				}
				continue
			}
			op := ""
			for typ == "custom" || typ == "uniform" || typ == "varying" || editOp(typ) {
				if editOp(typ) {
					op = typ
				}
				typ = p.word()
			}
			if p.take('[') {
				p.expect(']')
			}
			name := p.word()
			key, timed := strings.CutSuffix(name, ".timeSamples")
			v := node.Fields[key]
			v.Type = typ
			if p.take('=') {
				v.Authored = true
				if typ == "rel" || strings.HasSuffix(key, ".connect") {
					p.list(&v, op, false)
				} else if p.kind == 'w' && p.tok == "None" {
					p.next()
					v.Numbers, v.Strings, v.IDs, v.Samples = nil, nil, nil, nil
				} else if timed {
					p.expect('{')
					for p.kind != 0 && p.kind != '}' {
						time := p.number()
						p.expect(':')
						if p.kind == 'w' && p.tok == "None" {
							p.next()
							v.Samples = append(v.Samples, Sample{Time: time, Blocked: true})
						} else {
							var data Value
							p.fieldValue(key, &data)
							v.Samples = append(v.Samples, data.sample(time))
						}
						p.count()
					}
					p.expect('}')
					if err := v.sortSamples(); err != nil {
						p.fail(err.Error())
					}
				} else {
					v.HasDefault = true
					v.Numbers = nil
					v.Strings = nil
					v.IDs = nil
					p.fieldValue(key, &v)
				}
			}
			if p.kind == '(' {
				meta := map[string]Value{}
				p.metadata(meta)
				for name, value := range meta {
					if err := v.attributeMetadata(name, value); err != nil {
						p.fail(err.Error())
					}
				}
			}
			node.Fields[key] = v
		}
	}
	if depth > 0 {
		p.expect('}')
	} else if p.kind != 0 {
		p.fail("unexpected closing brace")
	}
}
