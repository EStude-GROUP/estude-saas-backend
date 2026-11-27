package ailearning

import (
	"errors"
	"math"
	"strconv"
	"strings"
)

// parseExpr compiles a tiny, closed grammar for y = f(x): numbers, x, pi, e,
// + - * / ^, parentheses and a few named functions. Nothing else is accepted.
// The client implements the same grammar (lib/figure-expr.ts); keep them aligned.
func parseExpr(src string) (func(float64) float64, error) {
	p := &exprParser{s: strings.ReplaceAll(strings.ReplaceAll(src, " ", ""), "−", "-")}
	node, err := p.sum()
	if err != nil {
		return nil, err
	}
	if p.i != len(p.s) {
		return nil, errors.New("trailing input")
	}
	return node, nil
}

type exprParser struct {
	s     string
	i     int
	depth int
}

var exprFuncs = map[string]func(float64) float64{
	"sin": math.Sin, "cos": math.Cos, "tan": math.Tan, "sqrt": math.Sqrt, "abs": math.Abs,
	"ln": math.Log, "log": math.Log10, "exp": math.Exp,
}

func (p *exprParser) peek() byte {
	if p.i < len(p.s) {
		return p.s[p.i]
	}
	return 0
}
func (p *exprParser) sum() (func(float64) float64, error) {
	left, err := p.product()
	if err != nil {
		return nil, err
	}
	for p.peek() == '+' || p.peek() == '-' {
		op := p.s[p.i]
		p.i++
		right, err := p.product()
		if err != nil {
			return nil, err
		}
		l, r := left, right
		if op == '+' {
			left = func(x float64) float64 { return l(x) + r(x) }
		} else {
			left = func(x float64) float64 { return l(x) - r(x) }
		}
	}
	return left, nil
}
func (p *exprParser) product() (func(float64) float64, error) {
	left, err := p.unary()
	if err != nil {
		return nil, err
	}
	for {
		c := p.peek()
		implicit := c == 'x' || c == '(' || (c >= 'a' && c <= 'z')
		if c != '*' && c != '/' && !implicit {
			return left, nil
		}
		div := c == '/'
		if c == '*' || c == '/' {
			p.i++
		}
		right, err := p.unary()
		if err != nil {
			return nil, err
		}
		l, r := left, right
		if div {
			left = func(x float64) float64 { return l(x) / r(x) }
		} else {
			left = func(x float64) float64 { return l(x) * r(x) }
		}
	}
}
func (p *exprParser) unary() (func(float64) float64, error) {
	if p.peek() == '-' || p.peek() == '+' {
		neg := p.s[p.i] == '-'
		p.i++
		inner, err := p.unary()
		if err != nil {
			return nil, err
		}
		if neg {
			return func(x float64) float64 { return -inner(x) }, nil
		}
		return inner, nil
	}
	return p.power()
}
func (p *exprParser) power() (func(float64) float64, error) {
	base, err := p.atom()
	if err != nil {
		return nil, err
	}
	if p.peek() == '^' {
		p.i++
		exp, err := p.unary()
		if err != nil {
			return nil, err
		}
		return func(x float64) float64 { return math.Pow(base(x), exp(x)) }, nil
	}
	return base, nil
}
func (p *exprParser) atom() (func(float64) float64, error) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > 24 {
		return nil, errors.New("too deep")
	}
	c := p.peek()
	switch {
	case c == '(':
		p.i++
		inner, err := p.sum()
		if err != nil || p.peek() != ')' {
			return nil, errors.New("paren")
		}
		p.i++
		return inner, nil
	case (c >= '0' && c <= '9') || c == '.':
		start := p.i
		for (p.peek() >= '0' && p.peek() <= '9') || p.peek() == '.' {
			p.i++
		}
		v, err := strconv.ParseFloat(p.s[start:p.i], 64)
		if err != nil {
			return nil, err
		}
		return func(float64) float64 { return v }, nil
	case c >= 'a' && c <= 'z':
		start := p.i
		for p.peek() >= 'a' && p.peek() <= 'z' {
			p.i++
		}
		name := p.s[start:p.i]
		switch name {
		case "x":
			return func(x float64) float64 { return x }, nil
		case "pi":
			return func(float64) float64 { return math.Pi }, nil
		case "e":
			return func(float64) float64 { return math.E }, nil
		}
		fn, ok := exprFuncs[name]
		if !ok || p.peek() != '(' {
			return nil, errors.New("unknown name")
		}
		p.i++
		inner, err := p.sum()
		if err != nil || p.peek() != ')' {
			return nil, errors.New("paren")
		}
		p.i++
		return func(x float64) float64 { return fn(inner(x)) }, nil
	}
	return nil, errors.New("unexpected")
}
