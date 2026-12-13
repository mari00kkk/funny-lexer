// генератор условий корректности (VC) по логике Хоара и wp
// (правила и вывод вручную — docs/hw6.md). Подмножество: int-переменные, присваивания,
// if/while с invariant, assert/assume, формулы. Функции с массивами и вызовами
// помечаются как непроверяемые.
//
// Что доказывается: частичная корректность {requires} тело {ensures} в математических
// целых. Опция Overflow добавляет обязательства «каждая арифметическая операция
// помещается в 32-битный int», после чего результат верен и для JVM. Завершение
// циклов не проверяется: в Funny нет синтаксиса для функции завершения.
package vc

import (
	"fmt"
	"strconv"
	"strings"

	"funny-lexer/internal/ast"
	"funny-lexer/internal/compiler"
	"funny-lexer/internal/semantic"
	"funny-lexer/internal/smt"
)

type Options struct {
	Overflow bool // доказывать отсутствие переполнения int32
	Timeout  int  // секунд на одну цель (по умолчанию 10)
}

type Status string

const (
	Proved         Status = "proved"
	Counterexample Status = "counterexample"
	Unknown        Status = "unknown"
)

// одна проверяемая формула
type Goal struct {
	Function string
	Label    string
	Line     int
	Status   Status
	Model    map[string]int64 // значения переменных контрпримера
	Script   string           // SMT-LIB скрипт (для --smt-dir)
}

type Skipped struct {
	Function string
	Reason   string
}

type Result struct {
	Goals   []Goal
	Skipped []Skipped
}

// все проверенные цели доказаны и нет пропущенных функций
func (r *Result) AllProved() bool {
	for _, g := range r.Goals {
		if g.Status != Proved {
			return false
		}
	}
	return true
}

const (
	minInt = -2147483648
	maxInt = 2147483647
)

func v(name string) smt.Term { return smt.A("|" + name + "|") }

type pending struct {
	label string
	line  int
	hyps  smt.Term
	goal  smt.Term
}

type gen struct {
	opts     Options
	formulas map[string]*ast.Formula
	fresh    int
	depth    int
	goals    []pending
	err      error
}

func (g *gen) fail(pos ast.Pos, format string, a ...any) smt.Term {
	if g.err == nil {
		g.err = fmt.Errorf("%s: %s", pos, fmt.Sprintf(format, a...))
	}
	return smt.True
}

// ---------- выражения ----------

func inRange(t smt.Term) smt.Term {
	return smt.And(smt.Op("<=", smt.Int(minInt), t), smt.Op("<=", t, smt.Int(maxInt)))
}

// expr возвращает терм значения и условие определённости (деление, переполнение)
func (g *gen) expr(e ast.Expr, env map[string]smt.Term) (val, def smt.Term) {
	switch x := e.(type) {
	case *ast.NumberExpr:
		n, err := strconv.ParseInt(x.Value, 10, 64)
		if err != nil {
			return smt.Int(0), g.fail(x.Pos, "bad literal %q", x.Value)
		}
		return smt.Int(n), smt.True
	case *ast.VariableExpr:
		if t, ok := env[x.Name]; ok {
			return t, smt.True
		}
		return v(x.Name), smt.True
	case *ast.UnaryExpr:
		a, d := g.expr(x.X, env)
		r := smt.Op("-", a)
		if g.opts.Overflow {
			d = smt.And(d, inRange(r))
		}
		return r, d
	case *ast.BinaryExpr:
		a, da := g.expr(x.Left, env)
		b, db := g.expr(x.Right, env)
		d := smt.And(da, db)
		var r smt.Term
		switch x.Op {
		case "+", "-", "*":
			r = smt.Op(x.Op, a, b)
		case "/":
			r = smt.Op("tdiv", a, b)
			d = smt.And(d, smt.Not(smt.Op("=", b, smt.Int(0))))
		default:
			return smt.Int(0), g.fail(x.Pos, "operator %q is not supported by verify", x.Op)
		}
		if g.opts.Overflow {
			d = smt.And(d, inRange(r))
		}
		return r, d
	default:
		return smt.Int(0), g.fail(e.Position(), "expression %T is not supported by verify", e)
	}
}

func cmp(op string, a, b smt.Term) smt.Term {
	switch op {
	case "==":
		return smt.Op("=", a, b)
	case "!=":
		return smt.Not(smt.Op("=", a, b))
	}
	return smt.Op(op, a, b)
}

// cond: исполняемое условие -> формула и определённость
func (g *gen) cond(c ast.Condition) (val, def smt.Term) {
	switch x := c.(type) {
	case *ast.BoolCondition:
		if x.Value {
			return smt.True, smt.True
		}
		return smt.False, smt.True
	case *ast.Comparison:
		a, da := g.expr(x.Left, nil)
		b, db := g.expr(x.Right, nil)
		return cmp(x.Op, a, b), smt.And(da, db)
	case *ast.NotCondition:
		a, d := g.cond(x.X)
		return smt.Not(a), d
	case *ast.BinaryCondition:
		a, da := g.cond(x.Left)
		b, db := g.cond(x.Right)
		// вычисление ленивое: правый операнд определён, только если он вычисляется
		switch x.Op {
		case "and":
			return smt.And(a, b), smt.And(da, smt.Implies(a, db))
		case "or":
			return smt.Or(a, b), smt.And(da, smt.Implies(smt.Not(a), db))
		case "->":
			return smt.Implies(a, b), smt.And(da, smt.Implies(a, db))
		}
		return smt.True, g.fail(x.Pos, "operator %q is not supported by verify", x.Op)
	default:
		return smt.True, g.fail(c.Position(), "condition %T is not supported by verify", c)
	}
}

// pred: предикат спецификации. Определённость в спецификациях не требуется
// (tdiv на нуле — произвольное значение), поэтому возвращается только формула
func (g *gen) pred(p ast.Predicate, env map[string]smt.Term) smt.Term {
	switch x := p.(type) {
	case *ast.BoolPredicate:
		if x.Value {
			return smt.True
		}
		return smt.False
	case *ast.PredicateComparison:
		a, _ := g.expr(x.Left, env)
		b, _ := g.expr(x.Right, env)
		return cmp(x.Op, a, b)
	case *ast.NotPredicate:
		return smt.Not(g.pred(x.X, env))
	case *ast.BinaryPredicate:
		a, b := g.pred(x.Left, env), g.pred(x.Right, env)
		if x.Op == "and" {
			return smt.And(a, b)
		}
		return smt.Or(a, b)
	case *ast.Quantifier:
		if x.Variable.Type != ast.IntType {
			return g.fail(x.Pos, "quantifier over %s is not supported by verify", x.Variable.Type)
		}
		g.fresh++
		bound := fmt.Sprintf("|%s!%d|", x.Variable.Name, g.fresh)
		inner := map[string]smt.Term{}
		for k, t := range env {
			inner[k] = t
		}
		inner[x.Variable.Name] = smt.A(bound)
		body := g.pred(x.Predicate, inner)
		return smt.Op(x.Kind, smt.L(smt.L(smt.A(bound), smt.A("Int"))), body)
	case *ast.FormulaRef:
		f, ok := g.formulas[x.Name]
		if !ok {
			return g.fail(x.Pos, "undefined formula %q", x.Name)
		}
		if g.depth > 16 {
			return g.fail(x.Pos, "formula %q is recursive", x.Name)
		}
		inner := map[string]smt.Term{}
		for i, p := range f.Parameters {
			a, _ := g.expr(x.Args[i], env)
			inner[p.Name] = a
		}
		g.depth++
		defer func() { g.depth-- }()
		return g.pred(f.Body, inner)
	default:
		return g.fail(p.Position(), "predicate %T is not supported by verify", p)
	}
}

// ---------- wp ----------

func assigned(s ast.Statement, set map[string]bool) {
	switch x := s.(type) {
	case *ast.Block:
		for _, st := range x.Statements {
			assigned(st, set)
		}
	case *ast.Assignment:
		for _, t := range x.Variables {
			if ve, ok := t.(*ast.VariableExpr); ok {
				set[ve.Name] = true
			}
		}
	case *ast.If:
		assigned(x.Then, set)
		if x.HasElse {
			assigned(x.Else, set)
		}
	case *ast.While:
		assigned(x.Body, set)
	}
}

// wp вычисляет слабейшее предусловие; условия корректности циклов уходят в g.goals
// ctx — гипотезы функции (requires; параметры неизменяемы, поэтому они верны в любой точке)
func (g *gen) wp(s ast.Statement, q smt.Term, ctx smt.Term) smt.Term {
	switch x := s.(type) {
	case nil:
		return q
	case *ast.Block:
		for i := len(x.Statements) - 1; i >= 0; i-- {
			q = g.wp(x.Statements[i], q, ctx)
		}
		return q
	case *ast.Assignment:
		if len(x.Variables) != 1 || len(x.Value) != 1 {
			return g.fail(x.Pos, "tuple assignment is not supported by verify")
		}
		target, ok := x.Variables[0].(*ast.VariableExpr)
		if !ok {
			return g.fail(x.Pos, "array assignment is not supported by verify")
		}
		val, def := g.expr(x.Value[0], nil)
		return smt.And(def, smt.Subst(q, map[string]smt.Term{"|" + target.Name + "|": val}))
	case *ast.If:
		c, def := g.cond(x.Condition)
		thenQ := g.wp(x.Then, q, ctx)
		elseQ := q
		if x.HasElse {
			elseQ = g.wp(x.Else, q, ctx)
		}
		return smt.And(def, smt.Implies(c, thenQ), smt.Implies(smt.Not(c), elseQ))
	case *ast.While:
		inv := smt.True
		label := "инвариант"
		if x.Invariant != nil {
			inv = g.pred(*x.Invariant, nil)
		} else {
			label = "инвариант не задан (true)"
		}
		c, def := g.cond(x.Condition)
		body := g.wp(x.Body, inv, ctx)
		line := x.Pos.Line
		hyp := smt.And(ctx, inv)
		g.goals = append(g.goals,
			pending{label + " сохраняется телом цикла", line, smt.And(hyp, c), body},
			pending{label + " и выход из цикла дают продолжение", line, hyp,
				smt.And(def, smt.Implies(smt.Not(c), q))})
		return inv
	case *ast.Assert:
		return smt.And(g.pred(x.Predicate, nil), q)
	case *ast.Assume:
		return smt.Implies(g.pred(x.Predicate, nil), q)
	default:
		return g.fail(s.Position(), "statement %T is not supported by verify", s)
	}
}

// ---------- запуск ----------

const prelude = `(set-option :produce-models true)
; деление как в JVM: округление к нулю (div в SMT-LIB округляет к -inf или +inf по знаку делителя)
(define-fun tdiv ((a Int) (b Int)) Int
  (ite (= (< a 0) (< b 0)) (div (abs a) (abs b)) (- (div (abs a) (abs b)))))
`

func script(hyps, goal smt.Term, overflow bool) (string, []string) {
	all := smt.And(hyps, smt.Not(goal))
	vars := smt.FreeAtoms(all)
	var b strings.Builder
	b.WriteString(prelude)
	for _, n := range vars {
		fmt.Fprintf(&b, "(declare-const %s Int)\n", n)
	}
	if overflow {
		// все переменные программы — 32-битные int (это обеспечивают сами обязательства)
		for _, n := range vars {
			fmt.Fprintf(&b, "(assert %s)\n", inRange(smt.A(n)))
		}
	}
	fmt.Fprintf(&b, "(assert %s)\n", hyps)
	fmt.Fprintf(&b, "(assert (not %s))\n", goal)
	return b.String(), vars
}

func solve(p pending, function string, opts Options) (Goal, error) {
	text, vars := script(p.hyps, p.goal, opts.Overflow)
	status, model, err := smt.Check(text, vars, opts.Timeout)
	if err != nil {
		return Goal{}, err
	}
	out := Goal{Function: function, Label: p.label, Line: p.line, Script: text + "(check-sat)\n"}
	switch status {
	case smt.Unsat:
		out.Status = Proved
	case smt.Sat:
		out.Status = Counterexample
		out.Model = map[string]int64{}
		for name, val := range model {
			if n, ok := smt.ModelInt(val); ok {
				out.Model[strings.Trim(name, "|")] = n
			}
		}
	default:
		out.Status = Unknown
	}
	return out, nil
}

func unsupportedReason(f *ast.Function, vars map[string]semantic.Type) string {
	for name, t := range vars {
		if t == semantic.IntArray {
			return fmt.Sprintf("массив %q", name)
		}
	}
	var found string
	var walkExpr func(ast.Expr)
	walkExpr = func(e ast.Expr) {
		switch x := e.(type) {
		case *ast.CallExpr:
			found = fmt.Sprintf("вызов %q", x.Name)
		case *ast.BinaryExpr:
			walkExpr(x.Left)
			walkExpr(x.Right)
		case *ast.UnaryExpr:
			walkExpr(x.X)
		case *ast.ArrayAccessExpr:
			found = "массив " + fmt.Sprintf("%q", x.Array)
		}
	}
	var walk func(ast.Statement)
	walk = func(s ast.Statement) {
		switch x := s.(type) {
		case *ast.Block:
			for _, st := range x.Statements {
				walk(st)
			}
		case *ast.Assignment:
			if len(x.Variables) > 1 {
				found = "кортежное присваивание"
			}
			for _, e := range x.Value {
				walkExpr(e)
			}
		case *ast.If:
			walk(x.Then)
			if x.HasElse {
				walk(x.Else)
			}
		case *ast.While:
			walk(x.Body)
		}
	}
	walk(f.Body)
	return found
}

// Verify строит и решает условия корректности для всех функций программы
func Verify(prog *ast.Program, sem *semantic.Result, opts Options) (*Result, error) {
	formulas := map[string]*ast.Formula{}
	for i := range prog.Formulas {
		formulas[prog.Formulas[i].Name] = &prog.Formulas[i]
	}
	res := &Result{}
	for i := range prog.Functions {
		f := &prog.Functions[i]
		if reason := unsupportedReason(f, sem.FunctionVars[f.Name]); reason != "" {
			res.Skipped = append(res.Skipped, Skipped{f.Name, reason})
			continue
		}
		g := &gen{opts: opts, formulas: formulas}
		pre, post := smt.True, smt.True
		if f.Requires != nil {
			pre = g.pred(*f.Requires, nil)
		}
		if f.Ensures != nil {
			post = g.pred(*f.Ensures, nil)
		}
		start := g.wp(f.Body, post, pre)
		g.goals = append([]pending{{"постусловие и безопасность операций", f.Line, pre, start}}, g.goals...)
		if g.err != nil {
			res.Skipped = append(res.Skipped, Skipped{f.Name, g.err.Error()})
			continue
		}
		for _, p := range g.goals {
			goal, err := solve(p, f.Name, opts)
			if err != nil {
				return nil, err
			}
			res.Goals = append(res.Goals, goal)
		}
	}
	return res, nil
}

// фронтенд + Verify. Диагностики фронтенда возвращаются отдельно
func VerifySource(src string, opts Options) (*Result, []compiler.Diagnostic, error) {
	r := compiler.Check(src, compiler.Options{})
	if !r.OK() {
		return nil, r.Diagnostics, nil
	}
	res, err := Verify(r.AST, r.Semantic, opts)
	return res, nil, err
}
