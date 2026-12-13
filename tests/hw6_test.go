// HW6: проверка спецификаций из examples/hw6/hoare.fun на конкретных входах.
// requires/invariant/ensures берутся из AST, здесь заданы только входы и функции
// завершения (в Funny для них нет синтаксиса). Доказательства — в docs/hw6.md
package tests

import (
	"math"
	"os"
	"strconv"
	"testing"

	"funny-lexer/internal/ast"
	"funny-lexer/internal/compiler"
)

type hw6Env map[string]int64

type hw6Run struct {
	t       *testing.T
	env     hw6Env
	variant func(hw6Env) int64
}

// exec == true для исполняемого кода: там значения обязаны помещаться в int32.
// Спецификации вычисляются в математических целых (int64 здесь достаточно)
func (r *hw6Run) expr(e ast.Expr, exec bool) int64 {
	var v int64
	switch x := e.(type) {
	case *ast.NumberExpr:
		n, err := strconv.ParseInt(x.Value, 10, 64)
		if err != nil {
			r.t.Fatal(err)
		}
		v = n
	case *ast.VariableExpr:
		v = r.env[x.Name]
	case *ast.UnaryExpr:
		v = -r.expr(x.X, exec)
	case *ast.BinaryExpr:
		a, b := r.expr(x.Left, exec), r.expr(x.Right, exec)
		switch x.Op {
		case "+":
			v = a + b
		case "-":
			v = a - b
		case "*":
			v = a * b
		case "/":
			v = a / b // как на JVM: округление к нулю
		default:
			r.t.Fatalf("operator %q", x.Op)
		}
	default:
		r.t.Fatalf("unsupported expression %T", e)
	}
	if exec && (v < math.MinInt32 || v > math.MaxInt32) {
		r.t.Fatalf("%s: int32 overflow: %d", e.Position(), v)
	}
	return v
}

func (r *hw6Run) compare(op string, a, b int64) bool {
	switch op {
	case "==":
		return a == b
	case "!=":
		return a != b
	case "<":
		return a < b
	case "<=":
		return a <= b
	case ">":
		return a > b
	case ">=":
		return a >= b
	}
	r.t.Fatalf("comparison %q", op)
	return false
}

func (r *hw6Run) cond(c ast.Condition) bool {
	switch x := c.(type) {
	case *ast.Comparison:
		return r.compare(x.Op, r.expr(x.Left, true), r.expr(x.Right, true))
	default:
		r.t.Fatalf("unsupported condition %T", c)
		return false
	}
}

func (r *hw6Run) pred(p ast.Predicate) bool {
	switch x := p.(type) {
	case *ast.BoolPredicate:
		return x.Value
	case *ast.PredicateComparison:
		return r.compare(x.Op, r.expr(x.Left, false), r.expr(x.Right, false))
	case *ast.NotPredicate:
		return !r.pred(x.X)
	case *ast.BinaryPredicate:
		if x.Op == "and" {
			return r.pred(x.Left) && r.pred(x.Right)
		}
		return r.pred(x.Left) || r.pred(x.Right)
	default:
		r.t.Fatalf("unsupported predicate %T", p)
		return false
	}
}

func (r *hw6Run) stmt(s ast.Statement) {
	switch x := s.(type) {
	case *ast.Block:
		for _, st := range x.Statements {
			r.stmt(st)
		}
	case *ast.Assignment:
		r.env[x.Variables[0].(*ast.VariableExpr).Name] = r.expr(x.Value[0], true)
	case *ast.If:
		if r.cond(x.Condition) {
			r.stmt(x.Then)
		} else if x.HasElse {
			r.stmt(x.Else)
		}
	case *ast.While:
		for {
			if !r.pred(*x.Invariant) {
				r.t.Fatalf("%s: invariant violated: %v", x.Pos, r.env)
			}
			if !r.cond(x.Condition) {
				return
			}
			before := r.variant(r.env)
			r.stmt(x.Body)
			if after := r.variant(r.env); after < 0 || after >= before {
				r.t.Fatalf("%s: variant %d -> %d", x.Pos, before, after)
			}
		}
	default:
		r.t.Fatalf("unsupported statement %T", s)
	}
}

func TestHW6Specifications(t *testing.T) {
	src, err := os.ReadFile("../examples/hw6/hoare.fun")
	if err != nil {
		t.Fatal(err)
	}
	res := compiler.Check(string(src), compiler.Options{})
	if !res.OK() {
		t.Fatal(res.Diagnostics)
	}

	var max3, sum, div, mul [][]int64
	for a := int64(-2); a <= 2; a++ {
		for b := int64(-2); b <= 2; b++ {
			for c := int64(-2); c <= 2; c++ {
				max3 = append(max3, []int64{a, b, c})
			}
		}
	}
	max3 = append(max3, []int64{math.MinInt32, 0, math.MaxInt32})
	for n := int64(0); n <= 50; n++ {
		sum = append(sum, []int64{n})
	}
	sum = append(sum, []int64{65535})
	for a := int64(0); a <= 30; a++ {
		for b := int64(1); b <= 7; b++ {
			div = append(div, []int64{a, b})
		}
	}
	div = append(div, []int64{math.MaxInt32, math.MaxInt32}, []int64{math.MaxInt32, 100000})
	for a := int64(-12); a <= 12; a++ {
		for b := int64(0); b <= 12; b++ {
			mul = append(mul, []int64{a, b})
		}
	}
	mul = append(mul, []int64{32767, 32767}, []int64{-32767, 32767}, []int64{32767, 16384})

	cases := map[string]struct {
		inputs  [][]int64
		variant func(hw6Env) int64
	}{
		"max3":   {max3, nil},
		"sum_to": {sum, func(e hw6Env) int64 { return e["n"] - e["i"] }},
		"divide": {div, func(e hw6Env) int64 { return e["r"] }},
		"mul":    {mul, func(e hw6Env) int64 { return e["k"] }},
	}
	if len(res.AST.Functions) != len(cases) {
		t.Fatalf("functions: %d, cases: %d", len(res.AST.Functions), len(cases))
	}

	for _, f := range res.AST.Functions {
		c, ok := cases[f.Name]
		if !ok {
			t.Fatalf("no inputs for %q", f.Name)
		}
		t.Run(f.Name, func(t *testing.T) {
			for _, in := range c.inputs {
				r := &hw6Run{t: t, env: hw6Env{}, variant: c.variant}
				for i, p := range f.Parameters {
					r.env[p.Name] = in[i]
				}
				if !r.pred(*f.Requires) {
					t.Fatalf("input %v violates requires", in)
				}
				r.stmt(f.Body)
				if !r.pred(*f.Ensures) {
					t.Fatalf("input %v violates ensures: %v", in, r.env)
				}
			}
		})
	}
}
