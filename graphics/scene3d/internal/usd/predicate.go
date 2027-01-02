package usd

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
)

// The reader has no plugin schema registry. Recognize the built-in base
// classes of the geometry, lights and cameras understood by scene3d.
func hasType(p *Prim, name string, strict bool) bool {
	if p.Kind == name {
		return true
	}
	if strict {
		return false
	}
	var gprim, xformable, imageable bool
	switch p.Kind {
	case "Mesh", "Points", "BasisCurves", "NurbsCurves", "NurbsPatch":
		if name == "PointBased" || name == "Curves" && strings.HasSuffix(p.Kind, "Curves") {
			return true
		}
		gprim = true
	case "Cube", "Sphere", "Cone", "Cylinder", "Capsule", "Plane":
		gprim = true
	case "Xform", "Camera", "PointInstancer", "DistantLight", "SphereLight", "RectLight", "DomeLight", "Skeleton", "SkelRoot":
		xformable = true
	case "Scope":
		imageable = true
	case "Material":
		return name == "NodeGraph"
	}
	return name == "Gprim" && gprim || name == "Xformable" && (xformable || gprim) || name == "Imageable" && (imageable || xformable || gprim)
}

func hasKind(p *Prim, name string, strict bool) bool {
	kind := p.Text("kind")
	if strict || name == kind {
		return name == kind
	}
	return name == "group" && kind == "assembly" || name == "model" && (kind == "assembly" || kind == "group" || kind == "component")
}

// Ignore operators in argument lists or nested expressions.
func splitPredicate(s, op string) (string, string, bool) {
	level := 0
	var quote byte
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '"', '\'':
			quote = ch
		case '(':
			level++
		case ')':
			level--
		default:
			if level == 0 && strings.HasPrefix(s[i:], op) {
				return s[:i], s[i+len(op):], true
			}
		}
	}
	return s, "", false
}

func compilePredicate(s string, depth int) (func(*Prim) bool, error) {
	s = strings.TrimSpace(s)
	if len(s) == 0 || len(s) > 1024 || depth > 24 {
		return nil, errors.New("empty or excessive collection predicate")
	}
	for _, op := range []string{" or ", " and "} {
		if a, b, ok := splitPredicate(s, op); ok {
			left, err := compilePredicate(a, depth+1)
			if err != nil {
				return nil, err
			}
			right, err := compilePredicate(b, depth+1)
			if err != nil {
				return nil, err
			}
			if op == " or " {
				return func(p *Prim) bool { return left(p) || right(p) }, nil
			}
			return func(p *Prim) bool { return left(p) && right(p) }, nil
		}
	}
	if s[0] == '(' && s[len(s)-1] == ')' {
		return compilePredicate(s[1:len(s)-1], depth+1)
	}
	if rest, ok := strings.CutPrefix(s, "not "); ok {
		match, err := compilePredicate(rest, depth+1)
		if err != nil {
			return nil, err
		}
		return func(p *Prim) bool { return !match(p) }, nil
	}
	name, args, ok := strings.Cut(s, "(")
	if ok {
		if !strings.HasSuffix(args, ")") {
			return nil, errors.New("unclosed predicate arguments")
		}
		args = args[:len(args)-1]
	} else {
		name, args, _ = strings.Cut(s, ":")
	}
	var values []string
	opts := map[string]string{}
	for args != "" {
		var token string
		token, args, _ = splitPredicate(args, ",")
		key, value, named := strings.Cut(token, "=")
		clean := func(v string) string { return strings.Trim(strings.TrimSpace(v), "\"'") }
		if named {
			opts[strings.TrimSpace(key)] = clean(value)
		} else {
			values = append(values, clean(key))
		}
	}
	flag := func(v string) bool { return v == "true" || v == "1" }
	strict := flag(opts["strict"])
	switch name {
	case "abstract", "defined", "model", "group":
		want := len(values) == 0 || flag(values[0])
		return func(p *Prim) bool {
			switch name {
			case "abstract":
				return (p.Specifier == "class") == want
			case "defined":
				return (p.Specifier == "def" || p.Specifier == "class") == want
			default:
				return hasKind(p, name, false) == want
			}
		}, nil
	case "variant":
		return func(p *Prim) bool {
			for set, pattern := range opts {
				value := p.Text("variant:" + set)
				if ok, _ := path.Match(pattern, value); !ok || value == "" {
					return false
				}
			}
			return len(opts) > 0
		}, nil
	case "specifier":
		return func(p *Prim) bool { return slices.Contains(values, p.Specifier) }, nil
	case "isa", "kind", "hasAPI":
		instance := opts["instanceName"]
		return func(p *Prim) bool {
			for _, value := range values {
				switch name {
				case "isa":
					if hasType(p, value, strict) {
						return true
					}
				case "kind":
					if hasKind(p, value, strict) {
						return true
					}
				case "hasAPI":
					for _, schema := range p.Fields["apiSchemas"].Strings {
						typ, inst, _ := strings.Cut(schema, ":")
						if typ == value && (instance == "" || instance == inst) {
							return true
						}
					}
				}
			}
			return false
		}, nil
	}
	return nil, fmt.Errorf("unsupported collection predicate %.100q", name)
}
