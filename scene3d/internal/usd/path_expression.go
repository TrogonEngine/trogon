package usd

import (
	"errors"
	"fmt"
	"path"
	"strings"
)

// A path expression is evaluated only against prims. Property paths never
// select a mesh, even when a collection also includes properties.
type pathExpression struct {
	op          byte
	left, right *pathExpression
	steps       []pathStep
}
type pathStep struct {
	name      string
	descend   bool
	predicate func(*Prim) bool
}
type expressionParser struct {
	*materialResolver
	author           opinion
	owner            string
	text             string
	weaker           *pathExpression
	depth, remaining int
}

func (r *materialResolver) membershipExpression(owner *Prim, key string, depth int) (*pathExpression, error) {
	specs := r.expressionSpecs[owner]
	if err := r.spend(len(specs)); err != nil {
		return nil, err
	}
	// Only read weaker opinions through an explicit %_ reference.
	var sources group
	for _, s := range specs {
		if !s.prim.Fields[key].Authored {
			continue
		}
		sources = append(sources, s)
		if !strings.Contains(s.prim.Text(key), "%_") {
			break
		}
	}
	if len(sources) > 64 {
		return nil, errors.New("excessive weaker collection expressions")
	}
	var prev *pathExpression
	for i := len(sources) - 1; i >= 0; i-- {
		s := sources[i]
		text := strings.TrimSpace(s.prim.Text(key))
		if len(text) > 16384 {
			return nil, errors.New("oversized collection expression")
		}
		if err := r.spend(len(text)); err != nil {
			return nil, err
		}
		if text == "" {
			prev = nil
			continue
		}
		q := expressionParser{materialResolver: r, author: s, owner: owner.Path, text: text, weaker: prev, depth: depth, remaining: 256}
		expr, err := q.parse(1)
		if err != nil {
			return nil, err
		}
		if q.text != "" {
			return nil, errors.New("unbalanced collection expression")
		}
		prev = expr
	}
	return prev, nil
}

func (q *expressionParser) take() byte {
	op := q.text[0]
	q.text = strings.TrimSpace(q.text[1:])
	return op
}

// Weakest to strongest: difference, intersection, explicit union, implied
// union and complement. Parentheses can group any expression.
func (q *expressionParser) parse(minimum int) (*pathExpression, error) {
	q.remaining--
	if len(q.text) == 0 || q.remaining < 0 {
		return nil, errors.New("empty or excessive path expression")
	}
	var left *pathExpression
	switch q.text[0] {
	case '~':
		q.take()
		x, err := q.parse(5)
		if err != nil {
			return nil, err
		}
		left = &pathExpression{op: '~', left: x}
	case '(':
		q.take()
		x, err := q.parse(1)
		if err != nil {
			return nil, err
		}
		if q.text == "" || q.take() != ')' {
			return nil, errors.New("missing collection expression parenthesis")
		}
		left = x
	default:
		n := 0
		for n < len(q.text) {
			if q.text[n] == '{' {
				end := strings.IndexByte(q.text[n:], '}')
				if end < 0 {
					return nil, errors.New("unterminated collection predicate")
				}
				n += end + 1
				continue
			}
			if q.text[n] == '[' {
				end := strings.IndexByte(q.text[n:], ']')
				if end < 0 {
					return nil, errors.New("unterminated character class")
				}
				n += end + 1
				continue
			}
			if strings.IndexByte(" \n\t\r()+&-~", q.text[n]) >= 0 {
				break
			}
			n++
		}
		if n == 0 {
			return nil, errors.New("missing collection path")
		}
		x, err := q.atom(q.text[:n])
		if err != nil {
			return nil, err
		}
		left = x
		q.text = strings.TrimSpace(q.text[n:])
	}
	for len(q.text) > 0 && q.text[0] != ')' {
		op := q.text[0]
		prec := strings.IndexByte("-&+", op) + 1
		if prec == 0 {
			prec = 4
			op = '+'
		}
		if prec < minimum {
			break
		}
		if prec != 4 {
			q.take()
		}
		right, err := q.parse(prec + 1)
		if err != nil {
			return nil, err
		}
		left = &pathExpression{op: op, left: left, right: right}
	}
	return left, nil
}

func (q *expressionParser) atom(term string) (*pathExpression, error) {
	if term == "%_" {
		return q.weaker, nil
	}
	if strings.HasPrefix(term, "%") {
		owner, name, ok := strings.Cut(term[1:], ":")
		if !ok || name == "" {
			return nil, errors.New("invalid collection reference")
		}
		if owner == "" {
			owner = q.owner
		} else {
			var err error
			owner, err = q.author.target(owner)
			if err != nil {
				return nil, err
			}
		}
		ref, err := q.collection(owner+".collection:"+name, q.depth+1)
		if err != nil {
			return nil, err
		}
		return ref.expression, nil
	}
	if strings.HasPrefix(term, "{") {
		term = "//" + term
	}
	if !strings.HasPrefix(term, "/") {
		base := q.owner
		for strings.HasPrefix(term, "../") {
			base = path.Dir(base)
			term = term[3:]
		}
		term = strings.TrimPrefix(term, "./")
		switch term {
		case ".":
			term = base
		case "..":
			term = path.Dir(base)
		default:
			term = strings.TrimSuffix(base, "/") + "/" + term
		}
	} else if from := q.author.from; from != "" && (term == from || strings.HasPrefix(term, from+"/") || strings.HasPrefix(term, from+"{")) {
		term = q.author.to + term[len(from):]
	}
	if term == "/" {
		return nil, nil
	}
	expr := &pathExpression{}
	for term != "" {
		if len(expr.steps) >= 256 {
			return nil, errors.New("excessive path pattern depth")
		}
		if strings.HasPrefix(term, "//") {
			expr.steps = append(expr.steps, pathStep{descend: true})
			term = term[2:]
			continue
		}
		term = strings.TrimPrefix(term, "/")
		end := strings.IndexByte(term, '/')
		if end < 0 {
			end = len(term)
		}
		part := term[:end]
		term = term[end:]
		if part == "" {
			return nil, errors.New("empty path component")
		}
		name, test, hasTest := strings.Cut(part, "{")
		step := pathStep{name: name}
		if hasTest {
			if !strings.HasSuffix(test, "}") {
				return nil, errors.New("invalid collection predicate")
			}
			if name == "" {
				step.name = "*"
			}
			fn, err := compilePredicate(test[:len(test)-1], 0)
			if err != nil {
				return nil, err
			}
			step.predicate = fn
		}
		if _, err := path.Match(step.name, ""); err != nil {
			return nil, fmt.Errorf("invalid collection pattern: %w", err)
		}
		expr.steps = append(expr.steps, step)
	}
	return expr, nil
}

func (e *pathExpression) match(r *materialResolver, p *Prim) (bool, error) {
	if e == nil {
		return false, nil
	}
	if err := r.spend(1); err != nil {
		return false, err
	}
	if e.op != 0 {
		left, err := e.left.match(r, p)
		if err != nil {
			return false, err
		}
		if e.op == '~' {
			return !left, nil
		}
		if left == (e.op == '+') {
			return left, nil
		}
		right, err := e.right.match(r, p)
		if e.op == '-' {
			right = !right
		}
		return right, err
	}
	// Match paths by component with a dynamic program. Multiple // stretches
	// do not backtrack or enumerate descendant subtrees.
	n := strings.Count(p.Path, "/")
	if err := r.spend((n + 1) * len(e.steps)); err != nil {
		return false, err
	}
	var chain [128]*Prim
	if n >= len(chain) {
		return false, errors.New("excessive match depth")
	}
	name := p.Path
	for i := n; i > 0; i-- {
		chain[i] = r.out.Paths[name]
		name = name[:strings.LastIndexByte(name, '/')]
	}
	var state [128]bool
	state[0] = true
	for _, step := range e.steps {
		if step.descend {
			for i := 1; i <= n; i++ {
				state[i] = state[i] || state[i-1]
			}
			continue
		}
		for i := n; i > 0; i-- {
			state[i] = false
			if !state[i-1] {
				continue
			}
			node := chain[i]
			matches, _ := path.Match(step.name, node.Name)
			if matches && step.predicate != nil {
				if err := r.spend(1 + len(node.Fields["apiSchemas"].Strings)); err != nil {
					return false, err
				}
				matches = step.predicate(node)
			}
			state[i] = matches
		}
		state[0] = false
	}
	return state[n], nil
}
