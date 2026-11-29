package ast

import "fmt"

// позиция узла в исходном тексте (1-based). Нулевое значение означает
// «позиция неизвестна» (например, узел построен вручную в тесте)
type Pos struct {
	Line   int `json:"line,omitempty"`
	Column int `json:"column,omitempty"`
}

// возвращает позицию; метод продвигается во все узлы, встраивающие Pos
func (p Pos) Position() Pos { return p }

// сообщает, известна ли позиция
func (p Pos) IsValid() bool { return p.Line > 0 }

func (p Pos) String() string {
	if !p.IsValid() {
		return "?:?"
	}
	return fmt.Sprintf("%d:%d", p.Line, p.Column)
}

// вся программа
type Program struct {
	Functions []Function
	Formulas  []Formula
}

// объявление функции
type Function struct {
	Pos
	Name       string
	Parameters []Variable
	Returns    []Variable

	Requires *Predicate
	Ensures  *Predicate
	Uses     []Variable

	Body Statement
}

type Formula struct {
	Pos
	Name       string
	Parameters []Variable
	Body       Predicate
}

type Variable struct {
	Pos
	Name string
	Type Type
}

type Type string

const (
	IntType  Type = "int"
	IntArray Type = "int[]"
)

// Statements

type Statement interface {
	Position() Pos
	statementNode()
}

// присваивание
type Assignment struct {
	Pos
	Variables []Expr
	Value     []Expr
}

func (Assignment) statementNode() {}

// Block — блок операторов

type Block struct {
	Pos
	Statements []Statement
}

func (Block) statementNode() {}

// условный оператор
type If struct {
	Pos
	Condition Condition
	Then      Statement
	Else      Statement
	HasElse   bool
}

func (If) statementNode() {}

// цикл
type While struct {
	Pos
	Condition Condition
	Invariant *Predicate
	Body      Statement
}

func (While) statementNode() {}

// проверка предиката
type Assert struct {
	Pos
	Predicate Predicate
}

func (Assert) statementNode() {}

// предположение
type Assume struct {
	Pos
	Predicate Predicate
}

func (Assume) statementNode() {}

// Expressions

type Expr interface {
	Position() Pos
	exprNode()
	//GetType() Type
	//SetType(Type)
}

// целочисленная константа
type NumberExpr struct {
	Pos
	Value string
}

func (NumberExpr) exprNode() {}

// обращение к переменной
type VariableExpr struct {
	Pos
	Name string
}

func (VariableExpr) exprNode() {}

// унарная операция

type UnaryExpr struct {
	Pos
	Op string
	X  Expr
}

func (UnaryExpr) exprNode() {}

//бинарная операция

type BinaryExpr struct {
	Pos
	Left  Expr
	Op    string
	Right Expr
}

func (BinaryExpr) exprNode() {}

// вызов функции

// foo(x, 10)
type CallExpr struct {
	Pos
	Name string
	Args []Expr
}

func (CallExpr) exprNode() {}

// обращение к элементу массива
type ArrayAccessExpr struct {
	Pos
	Array string
	Index Expr
}

func (ArrayAccessExpr) exprNode() {}

// Condition — интерфейс условий
type Condition interface {
	Position() Pos
	conditionNode()
}

// true / false
type BoolCondition struct {
	Pos
	Value bool
}

func (BoolCondition) conditionNode() {}

type Comparison struct {
	Pos
	Left  Expr
	Op    string
	Right Expr
}

func (Comparison) conditionNode() {}

type NotCondition struct {
	Pos
	X Condition
}

func (NotCondition) conditionNode() {}

// and / or / ->
type BinaryCondition struct {
	Pos
	Left  Condition
	Op    string
	Right Condition
}

func (BinaryCondition) conditionNode() {}

// Predicate — интерфейс предикатов
type Predicate interface {
	Position() Pos
	predicateNode()
}

type BoolPredicate struct {
	Pos
	Value bool
}

func (BoolPredicate) predicateNode() {}

// сравнение в предикате
type PredicateComparison struct {
	Pos
	Left  Expr
	Op    string
	Right Expr
}

func (PredicateComparison) predicateNode() {}

type NotPredicate struct {
	Pos
	X Predicate
}

func (NotPredicate) predicateNode() {}

// and / or
type BinaryPredicate struct {
	Pos
	Left  Predicate
	Op    string
	Right Predicate
}

func (BinaryPredicate) predicateNode() {}

// Quantifier — forall / exists
// пример:
//
//	forall(x: int | x > 0)
type Quantifier struct {
	Pos
	Kind      string
	Variable  Variable
	Predicate Predicate
}

func (Quantifier) predicateNode() {}

// FormulaRef — ссылка на формулу

type FormulaRef struct {
	Pos
	Name string
	Args []Expr
}

func (FormulaRef) predicateNode() {}
