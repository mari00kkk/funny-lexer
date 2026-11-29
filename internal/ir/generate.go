package ir

import (
	"fmt"
	"strconv"
	"strings"

	"funny-lexer/internal/ast"
)

// Семантика IR (важно для оптимизаций и бэкенда):
//   - все значения — 32-битные int (результаты сравнений в IR не материализуются,
//     они живут только в паре «сравнение + условный переход»);
//   - массивы неизменяемы: store a[i] = v означает a = a.with(i, v), то есть
//     является ОПРЕДЕЛЕНИЕМ переменной a;
//   - условия and/or/-> вычисляются лениво (short-circuit) и раскрываются в переходы.

type generator struct {
	fn          Function
	temp, label int
}

func (g *generator) tmp() string  { g.temp++; return fmt.Sprintf("%%t%d", g.temp) }
func (g *generator) lab() string  { g.label++; return fmt.Sprintf("L%d", g.label) }
func (g *generator) emit(i Instr) { g.fn.Instructions = append(g.fn.Instructions, i) }
func (g *generator) label_(l string) {
	g.emit(Instr{Op: OpLabel, Target: l})
}
func (g *generator) jump(l string) { g.emit(Instr{Op: OpJump, Target: l}) }

// Generate строит IR; типы выведенных локальных переменных неизвестны (считаются int).
func Generate(p *ast.Program) (*Program, error) { return GenerateWithTypes(p, nil) }

// GenerateWithTypes строит IR; vars — таблица «функция -> переменная -> тип»,
// полученная семантическим анализатором (semantic.Result.FunctionVars).
func GenerateWithTypes(p *ast.Program, vars map[string]map[string]string) (*Program, error) {
	if p == nil {
		return nil, fmt.Errorf("nil AST")
	}
	out := &Program{}
	for _, f := range p.Functions {
		g := &generator{}
		g.fn.Name = f.Name
		for _, v := range f.Parameters {
			g.fn.Parameters = append(g.fn.Parameters, v.Name)
			g.fn.ParameterTypes = append(g.fn.ParameterTypes, string(v.Type))
		}
		for _, v := range f.Returns {
			g.fn.Returns = append(g.fn.Returns, v.Name)
			g.fn.ReturnTypes = append(g.fn.ReturnTypes, string(v.Type))
		}
		g.fn.LocalTypes = make(map[string]string)
		for _, v := range f.Uses {
			t := string(v.Type)
			if known, ok := vars[f.Name][v.Name]; ok && known != "" && known != "<unknown>" {
				t = known
			}
			g.fn.LocalTypes[v.Name] = t
			g.fn.Locals = append(g.fn.Locals, v.Name)
		}

		if err := g.stmt(f.Body); err != nil {
			return nil, fmt.Errorf("function %s: %w", f.Name, err)
		}
		args := append([]string(nil), g.fn.Returns...)
		g.emit(Instr{Op: OpReturn, Args: args})
		g.collectLocals()
		for _, n := range g.fn.Locals {
			if t, ok := g.fn.LocalTypes[n]; ok && t != "" {
				continue
			}
			if t, ok := vars[f.Name][n]; ok && t != "" && t != "<unknown>" {
				g.fn.LocalTypes[n] = t
			} else {
				g.fn.LocalTypes[n] = string(ast.IntType)
			}
		}
		out.Functions = append(out.Functions, g.fn)
	}
	return out, nil
}

func (g *generator) collectLocals() {
	seen := map[string]bool{}
	for _, n := range g.fn.Parameters {
		seen[n] = true
	}
	for _, n := range g.fn.Returns {
		seen[n] = true
	}
	for _, n := range g.fn.Locals {
		seen[n] = true
	}
	add := func(n string) {
		if n == "" || strings.HasPrefix(n, "%") {
			return
		}
		if _, err := strconv.ParseInt(n, 10, 64); err == nil {
			return
		}
		if !seen[n] {
			seen[n] = true
			g.fn.Locals = append(g.fn.Locals, n)
		}
	}
	for _, in := range g.fn.Instructions {
		switch in.Op {
		case OpMove:
			add(in.Dest)
			add(in.Arg1)
		case OpBin:
			add(in.Arg1)
			add(in.Arg2)
		case OpUnary, OpBranch, OpLength:
			add(in.Arg1)
		case OpLoad:
			add(in.Arg1)
			add(in.Arg2)
		case OpStore:
			add(in.Arg1)
			add(in.Arg2)
			add(in.Dest)
		case OpCall:
			for _, d := range in.Dests {
				add(d)
			}
			for _, a := range in.Args {
				add(a)
			}
		case OpReturn:
			for _, a := range in.Args {
				add(a)
			}
		}
	}
}

func (g *generator) stmt(s ast.Statement) error {
	if s == nil {
		return nil
	}
	switch x := s.(type) {
	case ast.Block:
		for _, s := range x.Statements {
			if e := g.stmt(s); e != nil {
				return e
			}
		}
	case *ast.Block:
		if x != nil {
			return g.stmt(*x)
		}
	case ast.Assignment:
		return g.assign(&x)
	case *ast.Assignment:
		return g.assign(x)
	case ast.If:
		return g.ifStmt(&x)
	case *ast.If:
		return g.ifStmt(x)
	case ast.While:
		return g.whileStmt(&x)
	case *ast.While:
		return g.whileStmt(x)
	case ast.Assert, *ast.Assert, ast.Assume, *ast.Assume:
		// спецификационные конструкции в исполняемый код не попадают
	default:
		return fmt.Errorf("unsupported statement %T", s)
	}
	return nil
}

func (g *generator) assign(a *ast.Assignment) error {
	if len(a.Value) == 1 && len(a.Variables) > 1 {
		var call *ast.CallExpr
		switch c := a.Value[0].(type) {
		case *ast.CallExpr:
			call = c
		case ast.CallExpr:
			call = &c
		}
		if call != nil {
			args, e := g.exprs(call.Args)
			if e != nil {
				return e
			}
			ds := make([]string, 0, len(a.Variables))
			for _, v := range a.Variables {
				switch t := v.(type) {
				case ast.VariableExpr:
					ds = append(ds, t.Name)
				case *ast.VariableExpr:
					ds = append(ds, t.Name)
				default:
					return fmt.Errorf("multi-return target must be variable")
				}
			}
			g.emit(Instr{Op: OpCall, Dests: ds, Arg1: call.Name, Args: args})
			return nil
		}
	}
	if len(a.Variables) != len(a.Value) {
		return fmt.Errorf("assignment target/value count mismatch: %d/%d", len(a.Variables), len(a.Value))
	}
	for i, v := range a.Value {
		val, e := g.expr(v)
		if e != nil {
			return e
		}
		switch t := a.Variables[i].(type) {
		case ast.VariableExpr:
			g.emit(Instr{Op: OpMove, Dest: t.Name, Arg1: val})
		case *ast.VariableExpr:
			g.emit(Instr{Op: OpMove, Dest: t.Name, Arg1: val})
		case ast.ArrayAccessExpr:
			idx, e := g.expr(t.Index)
			if e != nil {
				return e
			}
			g.emit(Instr{Op: OpStore, Dest: val, Arg1: t.Array, Arg2: idx})
		case *ast.ArrayAccessExpr:
			idx, e := g.expr(t.Index)
			if e != nil {
				return e
			}
			g.emit(Instr{Op: OpStore, Dest: val, Arg1: t.Array, Arg2: idx})
		default:
			return fmt.Errorf("unsupported assignment target %T", a.Variables[i])
		}
	}
	return nil
}

func (g *generator) ifStmt(x *ast.If) error {
	thenLabel, endLabel := g.lab(), g.lab()
	elseLabel := endLabel
	if x.HasElse {
		elseLabel = g.lab()
	}
	if err := g.cond(x.Condition, thenLabel, elseLabel); err != nil {
		return err
	}
	g.label_(thenLabel)
	if err := g.stmt(x.Then); err != nil {
		return err
	}
	if x.HasElse {
		g.jump(endLabel)
		g.label_(elseLabel)
		if err := g.stmt(x.Else); err != nil {
			return err
		}
	}
	g.label_(endLabel)
	return nil
}

func (g *generator) whileStmt(x *ast.While) error {
	head, body, done := g.lab(), g.lab(), g.lab()
	g.label_(head)
	if err := g.cond(x.Condition, body, done); err != nil {
		return err
	}
	g.label_(body)
	if err := g.stmt(x.Body); err != nil {
		return err
	}
	g.jump(head)
	g.label_(done)
	return nil
}

func (g *generator) expr(e ast.Expr) (string, error) {
	if e == nil {
		return "", fmt.Errorf("nil expression")
	}
	switch x := e.(type) {
	case ast.NumberExpr:
		v, err := strconv.ParseInt(x.Value, 10, 64)
		if err != nil {
			return "", err
		}
		t := g.tmp()
		// значение приводится к 32-битному int (2147483648 под унарным минусом -> MinInt32)
		g.emit(Instr{Op: OpConst, Dest: t, Arg1: strconv.FormatInt(int64(int32(v)), 10)})
		return t, nil
	case *ast.NumberExpr:
		return g.expr(*x)
	case ast.VariableExpr:
		return x.Name, nil
	case *ast.VariableExpr:
		return x.Name, nil
	case ast.UnaryExpr:
		v, e := g.expr(x.X)
		if e != nil {
			return "", e
		}
		t := g.tmp()
		g.emit(Instr{Op: OpUnary, Dest: t, Arg1: v, Operator: x.Op})
		return t, nil
	case *ast.UnaryExpr:
		return g.expr(*x)
	case ast.BinaryExpr:
		l, e := g.expr(x.Left)
		if e != nil {
			return "", e
		}
		r, e := g.expr(x.Right)
		if e != nil {
			return "", e
		}
		t := g.tmp()
		g.emit(Instr{Op: OpBin, Dest: t, Arg1: l, Arg2: r, Operator: x.Op})
		return t, nil
	case *ast.BinaryExpr:
		return g.expr(*x)
	case ast.ArrayAccessExpr:
		i, e := g.expr(x.Index)
		if e != nil {
			return "", e
		}
		t := g.tmp()
		g.emit(Instr{Op: OpLoad, Dest: t, Arg1: x.Array, Arg2: i})
		return t, nil
	case *ast.ArrayAccessExpr:
		return g.expr(*x)
	case ast.CallExpr:
		a, e := g.exprs(x.Args)
		if e != nil {
			return "", e
		}
		t := g.tmp()
		if x.Name == "length" && len(a) == 1 {
			g.emit(Instr{Op: OpLength, Dest: t, Arg1: a[0]})
			return t, nil
		}
		g.emit(Instr{Op: OpCall, Dest: t, Arg1: x.Name, Args: a})
		return t, nil
	case *ast.CallExpr:
		return g.expr(*x)
	default:
		return "", fmt.Errorf("unsupported expression %T", e)
	}
}

func (g *generator) exprs(es []ast.Expr) ([]string, error) {
	a := make([]string, 0, len(es))
	for _, e := range es {
		v, err := g.expr(e)
		if err != nil {
			return nil, err
		}
		a = append(a, v)
	}
	return a, nil
}

// cond генерирует код условия, который всегда заканчивается переходом
// на tl (условие истинно) или fl (ложно). and/or/-> вычисляются лениво.
func (g *generator) cond(c ast.Condition, tl, fl string) error {
	if c == nil {
		return fmt.Errorf("nil condition")
	}
	switch x := c.(type) {
	case ast.BoolCondition:
		if x.Value {
			g.jump(tl)
		} else {
			g.jump(fl)
		}
		return nil
	case *ast.BoolCondition:
		return g.cond(*x, tl, fl)
	case ast.Comparison:
		l, e := g.expr(x.Left)
		if e != nil {
			return e
		}
		r, e := g.expr(x.Right)
		if e != nil {
			return e
		}
		t := g.tmp()
		g.emit(Instr{Op: OpBin, Dest: t, Arg1: l, Arg2: r, Operator: x.Op})
		g.emit(Instr{Op: OpBranch, Arg1: t, Target: tl})
		g.jump(fl)
		return nil
	case *ast.Comparison:
		return g.cond(*x, tl, fl)
	case ast.NotCondition:
		return g.cond(x.X, fl, tl)
	case *ast.NotCondition:
		return g.cond(*x, tl, fl)
	case ast.BinaryCondition:
		mid := g.lab()
		switch x.Op {
		case "and":
			if err := g.cond(x.Left, mid, fl); err != nil {
				return err
			}
		case "or":
			if err := g.cond(x.Left, tl, mid); err != nil {
				return err
			}
		case "->":
			if err := g.cond(x.Left, mid, tl); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported logical operator %q", x.Op)
		}
		g.label_(mid)
		return g.cond(x.Right, tl, fl)
	case *ast.BinaryCondition:
		return g.cond(*x, tl, fl)
	default:
		return fmt.Errorf("unsupported condition %T", c)
	}
}
