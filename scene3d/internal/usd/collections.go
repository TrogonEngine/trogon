package usd

import (
	"errors"
	"fmt"
	"maps"
	"strings"
)

type membership uint8

const (
	excluded membership = iota + 1
	exact
	descendants
)

type collection struct {
	rules      map[string]membership
	expression *pathExpression
}

// Compile each named collection once. A nil entry is an in-progress
// dependency, allowing both relationship and expression cycles to be caught.
func (r *materialResolver) collection(target string, depth int) (*collection, error) {
	if depth > 64 {
		return nil, errors.New("excessive USD collection depth")
	}
	if cached, seen := r.collections[target]; seen {
		if cached == nil {
			return nil, fmt.Errorf("cyclic USD collection %.128q", target)
		}
		return cached, nil
	}
	r.collections[target] = nil
	owner, field, ok := strings.Cut(target, ".")
	p := r.out.Paths[owner]
	result := &collection{}
	if ok && p != nil && strings.HasPrefix(field, "collection:") {
		if len(field) > 4096 {
			return nil, errors.New("oversized USD collection name")
		}
		if err := r.compileCollection(p, field, result, depth); err != nil {
			return nil, fmt.Errorf("collection %.128s: %w", target, err)
		}
	}
	r.collections[target] = result
	return result, nil
}

func (r *materialResolver) compileCollection(p *Prim, field string, set *collection, depth int) error {
	prefix := field + ":"
	mode := p.Text(prefix + "mode")
	root := p.Bool(prefix + "includeRoot")
	inc, exc := p.Fields[prefix+"includes"], p.Fields[prefix+"excludes"]
	if mode == "expression" || mode != "relationship" && mode != "relationships" && !root && len(inc.Strings) == 0 && len(exc.Strings) == 0 {
		expr, err := r.membershipExpression(p, prefix+"membershipExpression", depth)
		set.expression = expr
		return err
	}
	includes, err := r.forward(inc, nil, 0)
	if err != nil {
		return err
	}
	excludes, err := r.forward(exc, nil, 0)
	if err != nil {
		return err
	}
	set.rules = map[string]membership{}
	rule := descendants
	switch p.Text(prefix + "expansionRule") {
	case "explicitOnly":
		rule = exact
	case "", "expandPrims", "expandPrimsAndProperties":
	default:
		return errors.New("unsupported collection expansion rule")
	}
	if root && rule != exact {
		set.rules["/"] = rule
	}
	for _, target := range includes {
		if strings.Contains(target, ".collection:") {
			nested, err := r.collection(target, depth+1)
			if err != nil {
				return err
			}
			if err = r.spend(len(nested.rules)); err != nil {
				return err
			}
			// Later includes override earlier rules at identical paths. The
			// included set retains its own expansion policy and exclusions.
			maps.Copy(set.rules, nested.rules)
		} else if !strings.Contains(target, ".") {
			set.rules[target] = rule
		}
	}
	for _, target := range excludes {
		if !strings.Contains(target, ".") {
			set.rules[target] = excluded
		}
	}
	return nil
}

func (set *collection) contains(r *materialResolver, p *Prim) (bool, error) {
	if set.expression != nil {
		return set.expression.match(r, p)
	}
	if len(set.rules) == 0 {
		return false, nil
	}
	if err := r.spend(strings.Count(p.Path, "/") + 1); err != nil {
		return false, err
	}
	for name := p.Path; name != ""; {
		switch set.rules[name] {
		case excluded:
			return false, nil
		case descendants:
			return true, nil
		case exact:
			if name == p.Path {
				return true, nil
			}
		}
		name = name[:strings.LastIndexByte(name, '/')]
	}
	return set.rules["/"] == descendants, nil
}
