// Package inspector handles editor field values independently of the UI.
package inspector

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

const MaxInput = 64

// Number accepts decimal arithmetic with either decimal separator.
// The length bound also caps parser recursion for nested expressions.
func Number(text string, lo, hi float32, unit string) (float32, error) {
	v, err := number64(text, float64(lo), float64(hi), unit)
	return float32(v), err
}
func number64(text string, lo, hi float64, unit string) (float64, error) {
	if len(text) > MaxInput {
		return 0, fmt.Errorf("expression exceeds %d characters", MaxInput)
	}
	p := parser{strings.ReplaceAll(text, ",", ".")}
	n := p.expr(0)
	if p.peek() != 0 || len(p.rest) > 0 || math.IsNaN(n) || math.IsInf(n, 0) || n < lo || n > hi {
		return 0, fmt.Errorf("expected a number in [%g, %g] %s", lo, hi, unit)
	}
	return n, nil
}

// Float is Number without limits and with all the digits of a float64.
func Float(text string) (float64, error) {
	return number64(text, -math.MaxFloat64, math.MaxFloat64, "")
}

type parser struct{ rest string }

func (p *parser) peek() byte {
	p.rest = strings.TrimLeft(p.rest, " \t")
	if len(p.rest) == 0 {
		return 0
	}
	return p.rest[0]
}
func (p *parser) expr(minimum int) float64 {
	a := p.primary()
	for {
		op := p.peek()
		prec := 0
		switch op {
		case '+', '-':
			prec = 1
		case '*', '/':
			prec = 2
		default:
			return a
		}
		if prec < minimum {
			return a
		}
		p.rest = p.rest[1:]
		b := p.expr(prec + 1)
		switch op {
		case '+':
			a += b
		case '-':
			a -= b
		case '*':
			a *= b
		case '/':
			a /= b
		}
		if math.IsInf(a, 0) {
			return math.NaN()
		}
	}
}
func (p *parser) primary() float64 {
	switch p.peek() {
	case '-':
		p.rest = p.rest[1:]
		return -p.primary()
	case '+':
		p.rest = p.rest[1:]
		return p.primary()
	case '(':
		p.rest = p.rest[1:]
		n := p.expr(0)
		if p.peek() != ')' {
			return math.NaN()
		}
		p.rest = p.rest[1:]
		return n
	}
	i := 0
	for i < len(p.rest) {
		c := p.rest[i]
		if c == 'e' || c == 'E' {
			i++
			if i < len(p.rest) && (p.rest[i] == '-' || p.rest[i] == '+') {
				i++
			}
			continue
		}
		if (c < '0' || c > '9') && c != '.' {
			break
		}
		i++
	}
	v, err := strconv.ParseFloat(p.rest[:i], 64)
	if err != nil {
		return math.NaN()
	}
	p.rest = p.rest[i:]
	return v
}
