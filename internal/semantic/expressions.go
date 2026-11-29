package semantic

import (
	"fmt"
	"strconv"

	"funny-lexer/internal/ast"
)

const (
	maxInt32       = 1<<31 - 1
	minInt32Magnit = 1 << 31
)

// имя встроенной функции длины массива: length(a: int[]) -> int.
const BuiltinLength = "length"

// checkIntLiteral проверяет, что литерал помещается в 32-битный int.
// allowMinMagnitude разрешает 2147483648 (оператор «-» превратит его в MinInt32).
func (a *Analyzer) checkIntLiteral(e *ast.NumberExpr, allowMinMagnitude bool) Type {
	v, err := strconv.ParseInt(e.Value, 10, 64)
	if err != nil {
		a.add(e.Pos, fmt.Sprintf("invalid integer literal %q", e.Value))
		return Invalid
	}
	if v > maxInt32 && !(allowMinMagnitude && v == minInt32Magnit) {
		a.add(e.Pos, fmt.Sprintf("invalid integer literal %q: value does not fit into 32-bit int", e.Value))
		return Invalid
	}
	return Int
}

func (a *Analyzer) checkExpr(x ast.Expr) Type {
	if x == nil {
		return Invalid
	}
	var t Type
	switch e := x.(type) {
	case *ast.NumberExpr:
		t = a.checkIntLiteral(e, false)
	case ast.NumberExpr:
		return a.checkExpr(&e)
	case *ast.VariableExpr:
		s, ok := a.scope.lookup(e.Name)
		if !ok {
			a.add(e.Pos, fmt.Sprintf("undefined variable %q", e.Name))
			t = Invalid
		} else if s.Kind != VariableSymbol {
			a.add(e.Pos, fmt.Sprintf("%q is not a variable", e.Name))
			t = Invalid
		} else {
			t = s.Type
		}
	case ast.VariableExpr:
		return a.checkExpr(&e)
	case *ast.UnaryExpr:
		var v Type
		if num, ok := e.X.(*ast.NumberExpr); ok && e.Op == "-" {
			// -2147483648 — единственный случай, когда допустима величина 2^31
			v = a.checkIntLiteral(num, true)
			a.result.Types[num] = v
		} else {
			v = a.checkExpr(e.X)
		}
		if e.Op != "-" {
			a.add(e.Pos, fmt.Sprintf("unsupported unary operator %q", e.Op))
			t = Invalid
		} else if !compatible(Int, v) {
			a.add(e.Pos, fmt.Sprintf("unary - requires int, got %s", v))
			t = Invalid
		} else {
			t = Int
		}
	case ast.UnaryExpr:
		return a.checkExpr(&e)
	case *ast.BinaryExpr:
		l, r := a.checkExpr(e.Left), a.checkExpr(e.Right)
		if e.Op == "+" || e.Op == "-" || e.Op == "*" || e.Op == "/" {
			if !compatible(Int, l) || !compatible(Int, r) {
				a.add(e.Pos, fmt.Sprintf("operator %s requires int operands, got %s and %s", e.Op, l, r))
				t = Invalid
			} else {
				t = Int
			}
		} else {
			a.add(e.Pos, fmt.Sprintf("unsupported binary operator %q", e.Op))
			t = Invalid
		}
	case ast.BinaryExpr:
		return a.checkExpr(&e)
	case *ast.ArrayAccessExpr:
		s, ok := a.scope.lookup(e.Array)
		if !ok {
			a.add(e.Pos, fmt.Sprintf("undefined array %q", e.Array))
			t = Invalid
		} else if s.Kind != VariableSymbol {
			a.add(e.Pos, fmt.Sprintf("%q is not a variable", e.Array))
			t = Invalid
		} else if s.Type != IntArray && s.Type != Unknown {
			a.add(e.Pos, fmt.Sprintf("%q is %s, not an array", e.Array, s.Type))
			t = Invalid
		} else {
			t = Int
		}
		idx := a.checkExpr(e.Index)
		if !compatible(Int, idx) {
			a.add(e.Index.Position(), fmt.Sprintf("array index must be int, got %s", idx))
			t = Invalid
		}
	case ast.ArrayAccessExpr:
		return a.checkExpr(&e)
	case *ast.CallExpr:
		t = a.checkCall(e)
	case ast.CallExpr:
		return a.checkExpr(&e)
	default:
		a.add(x.Position(), fmt.Sprintf("unsupported expression node %T", x))
		t = Invalid
	}
	a.result.Types[x] = t
	return t
}

// checkArgs проверяет количество и типы аргументов вызова.
func (a *Analyzer) checkArgs(kind, name string, pos ast.Pos, params []Type, args []ast.Expr) {
	if len(args) != len(params) {
		a.add(pos, fmt.Sprintf("call %q expects %d arguments, got %d", name, len(params), len(args)))
	}
	for i, x := range args {
		got := a.checkExpr(x)
		if i < len(params) && !compatible(params[i], got) {
			a.add(x.Position(), fmt.Sprintf("argument %d of %q: expected %s, got %s", i+1, name, params[i], got))
		}
	}
}

func (a *Analyzer) checkCall(e *ast.CallExpr) Type {
	name, args := e.Name, e.Args
	if name == BuiltinLength {
		if len(args) != 1 {
			a.add(e.Pos, fmt.Sprintf("call %q expects 1 argument, got %d", name, len(args)))
			for _, x := range args {
				a.checkExpr(x)
			}
			return Int
		}
		got := a.checkExpr(args[0])
		if !compatible(IntArray, got) {
			a.add(args[0].Position(), fmt.Sprintf("argument 1 of %q: expected %s, got %s", name, IntArray, got))
		}
		return Int
	}
	s, ok := a.global.lookup(name)
	if !ok {
		a.add(e.Pos, fmt.Sprintf("undefined function or formula %q", name))
		for _, x := range args {
			a.checkExpr(x)
		}
		return Invalid
	}
	if s.Kind != FunctionSymbol && s.Kind != FormulaSymbol {
		a.add(e.Pos, fmt.Sprintf("%q is not callable", name))
		return Invalid
	}
	a.checkArgs("call", name, e.Pos, s.Parameters, args)
	if s.Kind == FormulaSymbol {
		if !a.spec {
			a.add(e.Pos, fmt.Sprintf("formula %q cannot be called in executable code (only in predicates)", name))
		}
		return Bool
	}
	if len(s.Returns) == 0 {
		return Unknown
	}
	if len(s.Returns) > 1 {
		a.add(e.Pos, fmt.Sprintf("function %q returns multiple values; use multiple assignment", name))
		return Invalid
	}
	return s.Returns[0]
}
