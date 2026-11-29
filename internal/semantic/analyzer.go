package semantic

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"

	"funny-lexer/internal/ast"
)

// итог семантического анализа.
type Result struct {
	Errors  []Error           `json:"errors"`
	Types   map[ast.Expr]Type `json:"-"`
	Symbols map[string]Symbol `json:"symbols"`
	//  функция -> (переменная -> тип). Содержит параметры, результаты,
	// объявленные в uses и выведенные локальные переменные. Нужна бэкенду:
	// каждой переменной функции соответствует ровно один слот JVM-локалей
	FunctionVars map[string]map[string]Type `json:"-"`
}

// состояние проверки текущей функции
type funcContext struct {
	name    string
	vars    map[string]Type
	declPos map[string]ast.Pos
}

type Analyzer struct {
	result        *Result
	global, scope *Scope
	fn            *funcContext
	// spec == true, пока проверяются предикаты (requires/ensures/invariant/assert/assume/формулы):
	// там допустимы вызовы формул, которые в исполняемом коде запрещены
	spec bool
}

func New() *Analyzer {
	g := newScope(nil)
	return &Analyzer{
		result: &Result{
			Types:        map[ast.Expr]Type{},
			Symbols:      map[string]Symbol{},
			FunctionVars: map[string]map[string]Type{},
		},
		global: g,
		scope:  g,
	}
}
func Analyze(p *ast.Program) *Result { return New().Analyze(p) }

func (a *Analyzer) add(pos ast.Pos, msg string) {
	a.result.Errors = append(a.result.Errors, Error{Line: pos.Line, Column: pos.Column, Message: msg})
}

func (a *Analyzer) Analyze(p *ast.Program) *Result {
	if p == nil {
		a.add(ast.Pos{}, "nil program")
		return a.result
	}

	for i := range p.Functions {
		f := &p.Functions[i]
		ps := make([]Type, len(f.Parameters))
		rs := make([]Type, len(f.Returns))
		for j, v := range f.Parameters {
			ps[j] = fromAST(v.Type)
		}
		for j, v := range f.Returns {
			rs[j] = fromAST(v.Type)
		}
		if !a.global.declare(Symbol{Name: f.Name, Kind: FunctionSymbol, Parameters: ps, Returns: rs}) {
			a.add(f.Pos, fmt.Sprintf("duplicate declaration of %q", f.Name))
		}
	}
	for i := range p.Formulas {
		f := &p.Formulas[i]
		ps := make([]Type, len(f.Parameters))
		for j, v := range f.Parameters {
			ps[j] = fromAST(v.Type)
		}
		if !a.global.declare(Symbol{Name: f.Name, Kind: FormulaSymbol, Type: Bool, Parameters: ps, Returns: []Type{Bool}}) {
			a.add(f.Pos, fmt.Sprintf("duplicate declaration of %q", f.Name))
		}
	}
	for i := range p.Functions {
		a.checkFunction(&p.Functions[i])
	}
	for i := range p.Formulas {
		a.checkFormula(&p.Formulas[i])
	}
	for n, s := range a.global.Symbols {
		a.result.Symbols[n] = s
	}
	return a.result
}

// declare объявляет переменную в текущей области видимости.
func (a *Analyzer) declare(v ast.Variable, role string) {
	t := fromAST(v.Type)
	if v.Name == "" {
		return
	}
	sym := Symbol{Name: v.Name, Kind: VariableSymbol, Type: t, Inferred: t == Unknown, Param: role == "parameter"}
	if !a.scope.declare(sym) {
		a.add(v.Pos, fmt.Sprintf("duplicate declaration of %q (%s)", v.Name, role))
		return
	}
	if role != "quantifier variable" && role != "formula parameter" {
		a.recordVar(v.Name, t, v.Pos)
	}
}

// recordVar запоминает функциональный (а не блочный) тип переменной. Бэкенд выделяет
// по одному слоту на имя, поэтому одно имя не может иметь в функции два разных типа.
func (a *Analyzer) recordVar(name string, t Type, pos ast.Pos) {
	if a.fn == nil || name == "" {
		return
	}
	old, ok := a.fn.vars[name]
	if !ok {
		a.fn.vars[name] = t
		a.fn.declPos[name] = pos
		return
	}
	switch {
	case old == Unknown:
		a.fn.vars[name] = t
	case t == Unknown || t == Invalid || old == t:
	default:
		a.add(pos, fmt.Sprintf("variable %q has conflicting types %s and %s in function %q", name, old, t, a.fn.name))
	}
}

func (a *Analyzer) checkFunction(f *ast.Function) {
	old := a.scope
	a.scope = newScope(a.global)
	a.fn = &funcContext{name: f.Name, vars: map[string]Type{}, declPos: map[string]ast.Pos{}}
	for _, v := range f.Parameters {
		a.declare(v, "parameter")
	}
	for _, v := range f.Returns {
		a.declare(v, "return variable")
	}
	for _, v := range f.Uses {
		a.declare(v, "local variable")
	}
	if f.Requires != nil {
		a.checkPredicate(*f.Requires)
	}
	if f.Body != nil {
		a.checkStatement(f.Body)
	}
	if f.Ensures != nil {
		a.checkPredicate(*f.Ensures)
	}

	names := make([]string, 0, len(a.fn.vars))
	for n := range a.fn.vars {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if a.fn.vars[n] == Unknown {
			a.add(a.fn.declPos[n], fmt.Sprintf("cannot infer type of variable %q", n))
		}
	}
	a.result.FunctionVars[f.Name] = a.fn.vars
	a.fn = nil
	a.scope = old
}

func (a *Analyzer) checkFormula(f *ast.Formula) {
	old := a.scope
	oldSpec := a.spec
	a.scope = newScope(a.global)
	a.spec = true
	for _, v := range f.Parameters {
		a.declare(v, "formula parameter")
	}
	if f.Body != nil {
		a.checkPredicate(f.Body)
	}
	a.spec = oldSpec
	a.scope = old
}

func (r *Result) WriteJSON(path string) error {
	type ann struct {
		Node string `json:"node"`
		Type Type   `json:"type"`
	}
	out := struct {
		Annotations []ann             `json:"annotations"`
		Errors      []Error           `json:"errors"`
		Symbols     map[string]Symbol `json:"symbols"`
	}{Errors: r.Errors, Symbols: r.Symbols}
	for e, t := range r.Types {
		out.Annotations = append(out.Annotations, ann{fmt.Sprintf("%T", e), t})
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0644)
}
