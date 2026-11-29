package ir

import (
	"fmt"
	"strings"
)

type Op string

const (
	OpConst  Op = "const"
	OpMove   Op = "move"
	OpBin    Op = "bin"
	OpUnary  Op = "unary"
	OpLoad   Op = "load"
	OpStore  Op = "store"
	OpCall   Op = "call"
	OpParam  Op = "param"
	OpReturn Op = "return"
	OpLabel  Op = "label"
	OpJump   Op = "jump"
	OpBranch Op = "branch"
	OpNop    Op = "nop"
	// OpLength: dest = length(arg1) — длина массива (встроенная функция length).
	OpLength Op = "length"
)

type Instr struct {
	Op       Op       `json:"op"`
	Dest     string   `json:"dest,omitempty"`
	Dests    []string `json:"dests,omitempty"`
	Arg1     string   `json:"arg1,omitempty"`
	Arg2     string   `json:"arg2,omitempty"`
	Operator string   `json:"operator,omitempty"`
	Args     []string `json:"args,omitempty"`
	Target   string   `json:"target,omitempty"`
	Comment  string   `json:"comment,omitempty"`
}

func (i Instr) String() string {
	switch i.Op {
	case OpConst:
		return fmt.Sprintf("%s = %s", i.Dest, i.Arg1)
	case OpMove:
		return fmt.Sprintf("%s = %s", i.Dest, i.Arg1)
	case OpBin:
		return fmt.Sprintf("%s = %s %s %s", i.Dest, i.Arg1, i.Operator, i.Arg2)
	case OpUnary:
		if strings.HasPrefix(i.Arg1, "-") {
			return fmt.Sprintf("%s = %s(%s)", i.Dest, i.Operator, i.Arg1)
		}
		return fmt.Sprintf("%s = %s%s", i.Dest, i.Operator, i.Arg1)
	case OpLength:
		return fmt.Sprintf("%s = length %s", i.Dest, i.Arg1)
	case OpLoad:
		return fmt.Sprintf("%s = %s[%s]", i.Dest, i.Arg1, i.Arg2)
	case OpStore:
		// a[i] = v — функциональное обновление: a = a.with(i, v)
		return fmt.Sprintf("%s[%s] = %s", i.Arg1, i.Arg2, i.Dest)
	case OpCall:
		dest := i.Dest
		if len(i.Dests) > 0 {
			dest = strings.Join(i.Dests, ", ")
		}
		if dest != "" {
			return fmt.Sprintf("%s = call %s(%v)", dest, i.Arg1, i.Args)
		}
		return fmt.Sprintf("call %s(%v)", i.Arg1, i.Args)
	case OpParam:
		return "param " + i.Arg1
	case OpReturn:
		return fmt.Sprintf("return %v", i.Args)
	case OpLabel:
		return i.Target + ":"
	case OpJump:
		return "goto " + i.Target
	case OpBranch:
		return fmt.Sprintf("if %s != 0 goto %s", i.Arg1, i.Target)
	default:
		return "nop"
	}
}

type Function struct {
	Name           string            `json:"name"`
	Parameters     []string          `json:"parameters,omitempty"`
	ParameterTypes []string          `json:"parameterTypes,omitempty"`
	Returns        []string          `json:"returns,omitempty"`
	ReturnTypes    []string          `json:"returnTypes,omitempty"`
	Locals         []string          `json:"locals,omitempty"`
	LocalTypes     map[string]string `json:"localTypes,omitempty"`
	Instructions   []Instr           `json:"instructions"`
}
type Program struct {
	Functions []Function `json:"functions"`
}

// Func возвращает функцию по имени.
func (p *Program) Func(name string) *Function {
	for i := range p.Functions {
		if p.Functions[i].Name == name {
			return &p.Functions[i]
		}
	}
	return nil
}

// TypeOfVar возвращает тип переменной функции (параметр, результат или локальная).
func (f *Function) TypeOfVar(name string) (string, bool) {
	for i, n := range f.Parameters {
		if n == name {
			return f.ParameterTypes[i], true
		}
	}
	for i, n := range f.Returns {
		if n == name {
			return f.ReturnTypes[i], true
		}
	}
	if t, ok := f.LocalTypes[name]; ok {
		return t, true
	}
	return "", false
}

// IsParam сообщает, является ли имя параметром функции.
func (f *Function) IsParam(name string) bool {
	for _, n := range f.Parameters {
		if n == name {
			return true
		}
	}
	return false
}

// Clone возвращает глубокую копию программы (для сравнения IR до и после оптимизаций).
func (p *Program) Clone() *Program {
	out := &Program{Functions: make([]Function, len(p.Functions))}
	for i, f := range p.Functions {
		c := f
		c.Parameters = append([]string(nil), f.Parameters...)
		c.ParameterTypes = append([]string(nil), f.ParameterTypes...)
		c.Returns = append([]string(nil), f.Returns...)
		c.ReturnTypes = append([]string(nil), f.ReturnTypes...)
		c.Locals = append([]string(nil), f.Locals...)
		c.LocalTypes = map[string]string{}
		for k, v := range f.LocalTypes {
			c.LocalTypes[k] = v
		}
		c.Instructions = make([]Instr, len(f.Instructions))
		for j, in := range f.Instructions {
			in.Dests = append([]string(nil), in.Dests...)
			in.Args = append([]string(nil), in.Args...)
			c.Instructions[j] = in
		}
		out.Functions[i] = c
	}
	return out
}
