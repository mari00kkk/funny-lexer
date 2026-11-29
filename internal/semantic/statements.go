package semantic

import (
	"fmt"

	"funny-lexer/internal/ast"
)

func (a *Analyzer) checkStatement(st ast.Statement) {
	if st == nil {
		return
	}
	switch s := st.(type) {
	case *ast.Block:
		old := a.scope
		a.scope = newScope(old)
		for _, x := range s.Statements {
			a.checkStatement(x)
		}
		a.scope = old
	case ast.Block:
		a.checkStatement(&s)
	case *ast.Assignment:
		a.checkAssignment(s)
	case ast.Assignment:
		a.checkAssignment(&s)
	case *ast.If:
		a.checkCondition(s.Condition)
		a.checkStatement(s.Then)
		if s.HasElse {
			a.checkStatement(s.Else)
		}
	case ast.If:
		a.checkStatement(&s)
	case *ast.While:
		a.checkCondition(s.Condition)
		if s.Invariant != nil {
			a.checkPredicate(*s.Invariant)
		}
		a.checkStatement(s.Body)
	case ast.While:
		a.checkStatement(&s)
	case *ast.Assert:
		a.checkPredicate(s.Predicate)
	case ast.Assert:
		a.checkPredicate(s.Predicate)
	case *ast.Assume:
		a.checkPredicate(s.Predicate)
	case ast.Assume:
		a.checkPredicate(s.Predicate)
	default:
		a.add(st.Position(), fmt.Sprintf("unsupported statement node %T", st))
	}
}

func (a *Analyzer) checkAssignment(s *ast.Assignment) {
	vals := make([]Type, len(s.Value))
	multiReturns := []Type(nil)
	if len(s.Variables) > 1 && len(s.Value) == 1 {
		if call, ok := s.Value[0].(*ast.CallExpr); ok {
			sym, found := a.global.lookup(call.Name)
			if found && sym.Kind == FunctionSymbol {
				a.checkArgs("call", call.Name, call.Pos, sym.Parameters, call.Args)
				multiReturns = sym.Returns
			} else {
				vals[0] = a.checkExpr(s.Value[0])
			}
		} else {
			vals[0] = a.checkExpr(s.Value[0])
		}
	} else {
		for i, v := range s.Value {
			vals[i] = a.checkExpr(v)
		}
	}
	if multiReturns != nil {
		if len(multiReturns) != len(s.Variables) {
			a.add(s.Pos, fmt.Sprintf("function returns %d values, assignment has %d targets", len(multiReturns), len(s.Variables)))
		}
		for i, x := range s.Variables {
			if i < len(multiReturns) {
				a.assignTarget(x, multiReturns[i])
			}
		}
		return
	}
	if len(s.Variables) != len(vals) {
		a.add(s.Pos, fmt.Sprintf("assignment has %d targets and %d values", len(s.Variables), len(vals)))
		return
	}
	for i, x := range s.Variables {
		a.assignTarget(x, vals[i])
	}
}

func (a *Analyzer) assignTarget(target ast.Expr, value Type) {
	switch t := target.(type) {
	case *ast.VariableExpr:
		a.assignVariable(t.Name, value, t.Pos)

		if s, ok := a.scope.lookup(t.Name); ok {
			a.result.Types[target] = s.Type
		}

	case ast.VariableExpr:
		a.assignTarget(&t, value)

	case *ast.ArrayAccessExpr:
		s, ok := a.scope.lookup(t.Array)
		switch {
		case !ok:
			a.add(t.Pos, fmt.Sprintf("undefined array %q", t.Array))
		case s.Kind != VariableSymbol:
			a.add(t.Pos, fmt.Sprintf("%q is not assignable", t.Array))
		case s.Type != IntArray && s.Type != Unknown:
			a.add(t.Pos, fmt.Sprintf("cannot index non-array %q of type %s", t.Array, s.Type))
		case s.Param:
			// массивы неизменяемы (ImmutableIntArray); a[i] = v означает «a = a.with(i, v)»,
			// то есть запись в переменную — а параметры доступны только для чтения
			a.add(t.Pos, fmt.Sprintf("cannot modify element of parameter array %q: parameters are read-only", t.Array))
		}

		idx := a.checkExpr(t.Index)
		if !compatible(Int, idx) {
			a.add(t.Index.Position(), fmt.Sprintf("array index must be int, got %s", idx))
		}

		if !compatible(Int, value) {
			a.add(t.Pos, fmt.Sprintf("array element assignment expects int, got %s", value))
		}

	case ast.ArrayAccessExpr:
		a.assignTarget(&t, value)

	default:
		a.add(target.Position(), fmt.Sprintf("invalid assignment target %T", target))
	}
}

func (a *Analyzer) assignVariable(name string, value Type, pos ast.Pos) {
	if name == "" {
		return
	}

	s, ok := a.scope.lookup(name)

	if !ok {
		// нельзя вывести тип из ошибочного выражения
		inferredType := value
		if value == Invalid || value == Unknown {
			inferredType = Unknown
		}
		if inferredType == Bool {
			a.add(pos, fmt.Sprintf("cannot assign bool to %q: variables hold int or int[]", name))
			inferredType = Unknown
		}

		a.scope.Symbols[name] = Symbol{
			Name:     name,
			Kind:     VariableSymbol,
			Type:     inferredType,
			Inferred: true,
		}
		a.recordVar(name, inferredType, pos)
		return
	}

	if s.Kind != VariableSymbol {
		a.add(pos, fmt.Sprintf("%q is not assignable", name))
		return
	}

	if s.Param {
		a.add(pos, fmt.Sprintf("cannot assign to parameter %q: parameters are read-only", name))
		return
	}

	if s.Type == Unknown {
		// выводим тип только из корректного выражения,
		// тип которого действительно известен
		if value == Unknown || value == Invalid {
			return
		}
		if value == Bool {
			a.add(pos, fmt.Sprintf("cannot assign bool to %q: variables hold int or int[]", name))
			return
		}

		s.Type = value
		s.Inferred = true

		for cur := a.scope; cur != nil; cur = cur.Parent {
			if old, exists := cur.Symbols[name]; exists &&
				old.Kind == VariableSymbol {
				cur.Symbols[name] = s
				break
			}
		}
		a.recordVar(name, value, pos)

		return
	}

	if !compatible(s.Type, value) {
		a.add(pos, fmt.Sprintf(
			"cannot assign %s to %q of type %s",
			value, name, s.Type,
		))
	}
}

// operandsAreInt проверяет операнды сравнения в исполняемом условии.
func (a *Analyzer) checkComparison(op string, left, right ast.Expr, pos ast.Pos, strictOperands bool) {
	l, r := a.checkExpr(left), a.checkExpr(right)
	if !compatible(l, r) {
		a.add(pos, fmt.Sprintf("comparison %s has incompatible operands %s and %s", op, l, r))
	}
	isOrder := op == "<" || op == "<=" || op == ">" || op == ">="
	if isOrder && (l != Int || r != Int) {
		a.add(pos, fmt.Sprintf("operator %s requires int operands", op))
	} else if strictOperands && compatible(l, r) && (l == IntArray || r == IntArray || l == Bool || r == Bool) {
		// в исполняемом коде сравниваются только целые числа
		a.add(pos, fmt.Sprintf("comparison %s in executable code requires int operands, got %s and %s", op, l, r))
	}
}

func (a *Analyzer) checkCondition(c ast.Condition) Type {
	if c == nil {
		return Invalid
	}
	switch x := c.(type) {
	case *ast.BoolCondition:
		return Bool
	case ast.BoolCondition:
		return Bool
	case *ast.Comparison:
		a.checkComparison(x.Op, x.Left, x.Right, x.Pos, true)
		return Bool
	case ast.Comparison:
		return a.checkCondition(&x)
	case *ast.NotCondition:
		if t := a.checkCondition(x.X); !compatible(Bool, t) {
			a.add(x.Pos, fmt.Sprintf("not requires bool, got %s", t))
		}
		return Bool
	case ast.NotCondition:
		return a.checkCondition(&x)
	case *ast.BinaryCondition:
		l, r := a.checkCondition(x.Left), a.checkCondition(x.Right)
		if !compatible(Bool, l) || !compatible(Bool, r) {
			a.add(x.Pos, fmt.Sprintf("logical operator %s requires bool operands", x.Op))
		}
		return Bool
	case ast.BinaryCondition:
		return a.checkCondition(&x)
	default:
		a.add(c.Position(), fmt.Sprintf("unsupported condition node %T", c))
		return Invalid
	}
}

func (a *Analyzer) checkPredicate(p ast.Predicate) Type {
	if p == nil {
		return Invalid
	}
	oldSpec := a.spec
	a.spec = true
	defer func() { a.spec = oldSpec }()
	switch x := p.(type) {
	case *ast.BoolPredicate:
		return Bool
	case ast.BoolPredicate:
		return Bool
	case *ast.PredicateComparison:
		a.checkComparison(x.Op, x.Left, x.Right, x.Pos, false)
		return Bool
	case ast.PredicateComparison:
		return a.checkPredicate(&x)
	case *ast.NotPredicate:
		if t := a.checkPredicate(x.X); !compatible(Bool, t) {
			a.add(x.Pos, fmt.Sprintf("not requires bool, got %s", t))
		}
		return Bool
	case ast.NotPredicate:
		return a.checkPredicate(&x)
	case *ast.BinaryPredicate:
		l, r := a.checkPredicate(x.Left), a.checkPredicate(x.Right)
		if !compatible(Bool, l) || !compatible(Bool, r) {
			a.add(x.Pos, fmt.Sprintf("logical operator %s requires bool operands", x.Op))
		}
		return Bool
	case ast.BinaryPredicate:
		return a.checkPredicate(&x)
	case *ast.Quantifier:
		old := a.scope
		a.scope = newScope(old)
		a.declare(x.Variable, "quantifier variable")
		t := a.checkPredicate(x.Predicate)
		if !compatible(Bool, t) {
			a.add(x.Pos, "quantifier body must be bool")
		}
		a.scope = old
		return Bool
	case ast.Quantifier:
		return a.checkPredicate(&x)
	case *ast.FormulaRef:
		s, ok := a.global.lookup(x.Name)
		if !ok {
			a.add(x.Pos, fmt.Sprintf("undefined formula %q", x.Name))
			for _, arg := range x.Args {
				a.checkExpr(arg)
			}
			return Invalid
		}
		if s.Kind != FormulaSymbol {
			a.add(x.Pos, fmt.Sprintf("%q is not a formula", x.Name))
			return Invalid
		}
		if len(x.Args) != len(s.Parameters) {
			a.add(x.Pos, fmt.Sprintf("formula %q expects %d arguments, got %d", x.Name, len(s.Parameters), len(x.Args)))
		}
		for i, arg := range x.Args {
			got := a.checkExpr(arg)
			if i < len(s.Parameters) && !compatible(s.Parameters[i], got) {
				a.add(arg.Position(), fmt.Sprintf("argument %d of formula %q: expected %s, got %s", i+1, x.Name, s.Parameters[i], got))
			}
		}
		return Bool
	case ast.FormulaRef:
		return a.checkPredicate(&x)
	default:
		a.add(p.Position(), fmt.Sprintf("unsupported predicate node %T", p))
		return Invalid
	}
}
