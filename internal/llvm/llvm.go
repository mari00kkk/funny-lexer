// Package llvm — альтернативный бэкенд: IR проекта -> текстовый LLVM IR.
//
// Подмножество: только int, арифметика, присваивания, if/while, вызовы функций с одним
// результатом. Массивы и многозначные возвраты отклоняются (для них нужен рантайм).
//
// ABI: функция f -> `define i32 @fn_f(i32, ...)`. Переменные — alloca (в регистры их
// переводит mem2reg в clang). Деление — через @funny_div: на нуле бросает исключение, а
// MIN / -1 даёт MIN, как на JVM. Сгенерированный @main запускает функцию по имени:
// `./prog sum_to 100` печатает результат так же, как `funnyc run`; исключение —
// `error: java.lang.ArithmeticException: / by zero` на stderr и код возврата 1;
// неверные аргументы — сообщение и код возврата 2.
package llvm

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"funny-lexer/internal/ir"
)

var binOp = map[string]string{"+": "add", "-": "sub", "*": "mul"}
var cmpOp = map[string]string{"==": "eq", "!=": "ne", "<": "slt", "<=": "sle", ">": "sgt", ">=": "sge"}

// возвращает причину, по которой функция не входит в подмножество.
func Unsupported(f *ir.Function) string {
	if len(f.Returns) != 1 {
		return "multiple return values"
	}
	for _, t := range append(append([]string{}, f.ParameterTypes...), f.ReturnTypes...) {
		if t == "int[]" {
			return "arrays"
		}
	}
	for _, t := range f.LocalTypes {
		if t == "int[]" {
			return "arrays"
		}
	}
	for _, in := range f.Instructions {
		switch in.Op {
		case ir.OpLoad, ir.OpStore, ir.OpLength:
			return "arrays"
		case ir.OpCall:
			if len(in.Dests) > 1 {
				return "tuple assignments"
			}
		}
	}
	return ""
}

//  строки

type strings_ struct {
	ids  map[string]string
	list []string
}

func (s *strings_) intern(text string) string {
	if n, ok := s.ids[text]; ok {
		return n
	}
	n := "@.str" + strconv.Itoa(len(s.list))
	s.ids[text] = n
	s.list = append(s.list, text)
	return n
}

func escape(text string) string {
	var b strings.Builder
	for _, c := range []byte(text) {
		if c >= 32 && c <= 126 && c != '"' && c != '\\' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "\\%02X", c)
		}
	}
	return b.String()
}

func (s *strings_) text() string {
	var b strings.Builder
	for i, t := range s.list {
		fmt.Fprintf(&b, "@.str%d = private constant [%d x i8] c\"%s\\00\"\n", i, len(t)+1, escape(t))
	}
	return b.String()
}

// функции

func slot(name string) string { return `%"v.` + name + `"` }

func isNumber(s string) bool { _, err := strconv.ParseInt(s, 10, 64); return err == nil }

func variables(f *ir.Function) []string {
	set := map[string]bool{}
	add := func(n string) {
		if n != "" && !isNumber(n) {
			set[n] = true
		}
	}
	for _, n := range f.Parameters {
		add(n)
	}
	for _, n := range f.Returns {
		add(n)
	}
	for _, n := range f.Locals {
		add(n)
	}
	for _, in := range f.Instructions {
		add(in.Dest)
		for _, d := range in.Dests {
			add(d)
		}
		if in.Op != ir.OpCall && in.Op != ir.OpLabel {
			add(in.Arg1)
		}
		add(in.Arg2)
		for _, a := range in.Args {
			add(a)
		}
	}
	out := make([]string, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func function(f *ir.Function) string {
	var lines []string
	emit := func(format string, a ...any) { lines = append(lines, "  "+fmt.Sprintf(format, a...)) }
	counter := 0
	reg := func() string { counter++; return fmt.Sprintf("%%r%d", counter) }
	load := func(op string) string {
		if isNumber(op) {
			n, _ := strconv.ParseInt(op, 10, 64)
			return strconv.FormatInt(int64(int32(n)), 10)
		}
		r := reg()
		emit("%s = load i32, ptr %s", r, slot(op))
		return r
	}
	store := func(value, dst string) { emit("store i32 %s, ptr %s", value, slot(dst)) }

	for _, v := range variables(f) {
		emit("%s = alloca i32", slot(v))
		store("0", v)
	}
	for i, p := range f.Parameters {
		store(fmt.Sprintf("%%a%d", i), p)
	}
	open := true // текущий блок ещё не завершён переходом
	for _, in := range f.Instructions {
		if in.Op == ir.OpLabel {
			if open {
				emit("br label %%%s", in.Target)
			}
			lines = append(lines, in.Target+":")
			open = true
			continue
		}
		if !open {
			counter++
			lines = append(lines, fmt.Sprintf("dead%d:", counter))
			open = true
		}
		switch in.Op {
		case ir.OpConst, ir.OpMove:
			store(load(in.Arg1), in.Dest)
		case ir.OpUnary:
			a := load(in.Arg1)
			r := reg()
			switch in.Operator {
			case "-":
				emit("%s = sub i32 0, %s", r, a)
			default: // "!"
				c := reg()
				emit("%s = icmp eq i32 %s, 0", c, a)
				emit("%s = zext i1 %s to i32", r, c)
			}
			store(r, in.Dest)
		case ir.OpBin:
			a, b := load(in.Arg1), load(in.Arg2)
			r := reg()
			switch {
			case in.Operator == "/":
				emit("%s = call i32 @funny_div(i32 %s, i32 %s)", r, a, b)
			case binOp[in.Operator] != "":
				emit("%s = %s i32 %s, %s", r, binOp[in.Operator], a, b)
			default:
				c := reg()
				emit("%s = icmp %s i32 %s, %s", c, cmpOp[in.Operator], a, b)
				emit("%s = zext i1 %s to i32", r, c)
			}
			store(r, in.Dest)
		case ir.OpCall:
			args := make([]string, len(in.Args))
			for i, a := range in.Args {
				args[i] = "i32 " + load(a)
			}
			r := reg()
			emit("%s = call i32 @fn_%s(%s)", r, in.Arg1, strings.Join(args, ", "))
			if len(in.Dests) == 1 {
				store(r, in.Dests[0])
			} else if in.Dest != "" {
				store(r, in.Dest)
			}
		case ir.OpJump:
			emit("br label %%%s", in.Target)
			open = false
		case ir.OpBranch:
			a := load(in.Arg1)
			c := reg()
			counter++
			next := fmt.Sprintf("next%d", counter)
			emit("%s = icmp ne i32 %s, 0", c, a)
			emit("br i1 %s, label %%%s, label %%%s", c, in.Target, next)
			lines = append(lines, next+":")
		case ir.OpReturn:
			emit("ret i32 %s", load(f.Returns[0]))
			open = false
		}
	}
	if open {
		emit("unreachable")
	}
	params := make([]string, len(f.Parameters))
	for i := range params {
		params[i] = fmt.Sprintf("i32 %%a%d", i)
	}
	return fmt.Sprintf("define i32 @fn_%s(%s) {\nentry:\n%s\n}\n", f.Name, strings.Join(params, ", "), strings.Join(lines, "\n"))
}

// запуск из командной строки

func dispatch(s *strings_, i int, f *ir.Function) string {
	p := fmt.Sprintf("f%d", i)
	var b strings.Builder
	fmt.Fprintf(&b, "  %%%s.cmp = call i32 @strcmp(ptr %%command, ptr %s)\n", p, s.intern(f.Name))
	fmt.Fprintf(&b, "  %%%s.is = icmp eq i32 %%%s.cmp, 0\n", p, p)
	fmt.Fprintf(&b, "  br i1 %%%s.is, label %%%s.count, label %%%s.next\n%s.count:\n", p, p, p, p)
	fmt.Fprintf(&b, "  %%%s.ok = icmp eq i32 %%argc, %d\n", p, 2+len(f.Parameters))
	fmt.Fprintf(&b, "  br i1 %%%s.ok, label %%%s.run, label %%usage\n%s.run:\n", p, p, p)
	args := make([]string, len(f.Parameters))
	for j := range f.Parameters {
		fmt.Fprintf(&b, "  %%%s.p%d = getelementptr ptr, ptr %%argv, i64 %d\n", p, j, j+2)
		fmt.Fprintf(&b, "  %%%s.s%d = load ptr, ptr %%%s.p%d\n", p, j, p, j)
		fmt.Fprintf(&b, "  %%%s.a%d = call i32 @funny_int(ptr %%%s.s%d)\n", p, j, p, j)
		args[j] = fmt.Sprintf("i32 %%%s.a%d", p, j)
	}
	fmt.Fprintf(&b, "  %%%s.r = call i32 @fn_%s(%s)\n", p, f.Name, strings.Join(args, ", "))
	fmt.Fprintf(&b, "  call i32 (ptr, ...) @printf(ptr %s, i32 %%%s.r)\n  ret i32 0\n%s.next:\n", s.intern("%d\n"), p, p)
	return b.String()
}

func mainFunction(s *strings_, fs []ir.Function) string {
	var b strings.Builder
	b.WriteString("define i32 @main(i32 %argc, ptr %argv) {\nentry:\n")
	b.WriteString("  %enough = icmp sge i32 %argc, 2\n  br i1 %enough, label %dispatch, label %usage\ndispatch:\n")
	b.WriteString("  %command.p = getelementptr ptr, ptr %argv, i64 1\n  %command = load ptr, ptr %command.p\n")
	for i := range fs {
		b.WriteString(dispatch(s, i, &fs[i]))
	}
	b.WriteString("  br label %usage\nusage:\n  call void @funny_usage()\n  unreachable\n}\n")
	return b.String()
}

// runtime: исключения (код 1, как у funnyc run), деление как на JVM, разбор аргументов (код 2)
func runtime(s *strings_) string {
	usage := s.intern("usage: <function> [int arguments]")
	zero := s.intern("error: java.lang.ArithmeticException: / by zero")
	line := s.intern("%s\n")
	return `declare i32 @printf(ptr, ...)
declare i32 @dprintf(i32, ptr, ...)
declare i32 @strcmp(ptr, ptr)
declare i64 @strtoll(ptr, ptr, i32)
declare void @exit(i32)

define void @funny_fail(ptr %message, i32 %code) {
  call i32 (i32, ptr, ...) @dprintf(i32 2, ptr ` + line + `, ptr %message)
  call void @exit(i32 %code)
  unreachable
}

define void @funny_usage() {
  call void @funny_fail(ptr ` + usage + `, i32 2)
  unreachable
}

; sdiv не определён для b = 0 и MIN / -1
define i32 @funny_div(i32 %a, i32 %b) {
entry:
  %is.zero = icmp eq i32 %b, 0
  br i1 %is.zero, label %zero, label %nonzero
zero:
  call void @funny_fail(ptr ` + zero + `, i32 1)
  unreachable
nonzero:
  %is.minus = icmp eq i32 %b, -1
  br i1 %is.minus, label %minus, label %plain
minus:
  %negated = sub i32 0, %a
  ret i32 %negated
plain:
  %q = sdiv i32 %a, %b
  ret i32 %q
}

define i32 @funny_int(ptr %text) {
entry:
  %end = alloca ptr
  %value = call i64 @strtoll(ptr %text, ptr %end, i32 10)
  %stop = load ptr, ptr %end
  %consumed = icmp ne ptr %stop, %text
  %last = load i8, ptr %stop
  %whole = icmp eq i8 %last, 0
  %low = icmp sge i64 %value, -2147483648
  %high = icmp sle i64 %value, 2147483647
  %a = and i1 %consumed, %whole
  %b = and i1 %low, %high
  %ok = and i1 %a, %b
  br i1 %ok, label %good, label %bad
good:
  %narrow = trunc i64 %value to i32
  ret i32 %narrow
bad:
  call void @funny_usage()
  unreachable
}
`
}

// строит текст модуля LLVM; ошибка — функция вне подмножества
func Generate(p *ir.Program) (string, error) {
	var problems []string
	for i := range p.Functions {
		if r := Unsupported(&p.Functions[i]); r != "" {
			problems = append(problems, fmt.Sprintf("function %q: %s", p.Functions[i].Name, r))
		}
	}
	if len(problems) > 0 {
		return "", fmt.Errorf("LLVM backend does not support %s", strings.Join(problems, "; "))
	}
	s := &strings_{ids: map[string]string{}}
	rt := runtime(s)
	var bodies []string
	for i := range p.Functions {
		bodies = append(bodies, function(&p.Functions[i]))
	}
	main := mainFunction(s, p.Functions)
	return s.text() + "\n" + rt + "\n" + strings.Join(bodies, "\n") + "\n" + main, nil
}
