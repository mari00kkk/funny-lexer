// translation validation: эквивалентность базовых блоков IR до и после
// каждого локального прохода оптимизатора (const-prop, algebra, dce, cse)
//
// Значения — 32-битные векторы Z3, поэтому арифметика ровно как в JVM (переполнение,
// MIN / -1). Блоки различаются, если при каких-то входах они по-разному бросают
// деление на 0 или, не бросая, дают разные значения переменных либо уходят в разные
// места. unsat — эквивалентны, sat — модель является контрпримером.
// Временные %tN живут в пределах блока и не сравниваются (так задан генератор IR)
// Блоки с массивами и вызовами помечаются Unsupported
package tv

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"funny-lexer/internal/compiler"
	"funny-lexer/internal/ir"
	"funny-lexer/internal/smt"
)

type Status string

const (
	Equivalent  Status = "equivalent"
	Different   Status = "different"
	Unknown     Status = "unknown"
	Unsupported Status = "unsupported"
)

type Result struct {
	Function string
	Block    int
	Pass     string
	Status   Status
	Model    map[string]int64
	Before   []ir.Instr
	After    []ir.Instr
	Script   string
}

var bvOp = map[string]string{"+": "bvadd", "-": "bvsub", "*": "bvmul", "/": "bvsdiv"}
var bvCmp = map[string]string{"<": "bvslt", "<=": "bvsle", ">": "bvsgt", ">=": "bvsge"}

func bv(n int64) smt.Term { return smt.A(fmt.Sprintf("#x%08x", uint32(int32(n)))) }

func inputSym(name string) string { return "|in " + name + "|" }

func literal(s string) (int64, bool) {
	n, err := strconv.ParseInt(s, 10, 64)
	return int64(int32(n)), err == nil
}

type run struct {
	state map[string]string // переменная -> имя define-fun
	defs  [][2]interface{}  // имя, терм
	traps []smt.Term
	exit  smt.Term
	bad   string
}

func (r *run) value(op string) smt.Term {
	if n, ok := literal(op); ok {
		return bv(n)
	}
	if name, ok := r.state[op]; ok {
		return smt.A(name)
	}
	return smt.A(inputSym(op))
}

func (r *run) write(prefix, dst string, term smt.Term) {
	name := fmt.Sprintf("|%s%d %s|", prefix, len(r.defs), dst)
	r.defs = append(r.defs, [2]interface{}{name, term})
	r.state[dst] = name
}

func boolToBV(c smt.Term) smt.Term { return smt.Op("ite", c, bv(1), bv(0)) }

const (
	exitFall = 0
	exitRet  = -1
)

func exec(prefix string, labels map[string]int, instrs []ir.Instr) *run {
	r := &run{state: map[string]string{}, exit: bv(exitFall)}
	for _, in := range instrs {
		switch in.Op {
		case ir.OpLabel, ir.OpNop:
		case ir.OpConst, ir.OpMove:
			r.write(prefix, in.Dest, r.value(in.Arg1))
		case ir.OpUnary:
			a := r.value(in.Arg1)
			switch in.Operator {
			case "-":
				r.write(prefix, in.Dest, smt.Op("bvneg", a))
			case "!":
				r.write(prefix, in.Dest, boolToBV(smt.Op("=", a, bv(0))))
			default:
				r.bad = "unary " + in.Operator
			}
		case ir.OpBin:
			a, b := r.value(in.Arg1), r.value(in.Arg2)
			switch {
			case bvOp[in.Operator] != "":
				if in.Operator == "/" {
					r.traps = append(r.traps, smt.Op("=", b, bv(0)))
				}
				r.write(prefix, in.Dest, smt.Op(bvOp[in.Operator], a, b))
			case bvCmp[in.Operator] != "":
				r.write(prefix, in.Dest, boolToBV(smt.Op(bvCmp[in.Operator], a, b)))
			case in.Operator == "==":
				r.write(prefix, in.Dest, boolToBV(smt.Op("=", a, b)))
			case in.Operator == "!=":
				r.write(prefix, in.Dest, boolToBV(smt.Not(smt.Op("=", a, b))))
			default:
				r.bad = "operator " + in.Operator
			}
		case ir.OpJump:
			r.exit = bv(int64(labels[in.Target]))
		case ir.OpBranch:
			r.exit = smt.Op("ite", smt.Not(smt.Op("=", r.value(in.Arg1), bv(0))),
				bv(int64(labels[in.Target])), bv(exitFall))
		case ir.OpReturn:
			r.exit = bv(exitRet)
		default:
			r.bad = string(in.Op)
		}
	}
	return r
}

func targets(instrs []ir.Instr) []string {
	var out []string
	for _, in := range instrs {
		if in.Op == ir.OpJump || in.Op == ir.OpBranch {
			out = append(out, in.Target)
		}
	}
	return out
}

func writes(instrs []ir.Instr) []string {
	set := map[string]bool{}
	for _, in := range instrs {
		switch in.Op {
		case ir.OpConst, ir.OpMove, ir.OpUnary, ir.OpBin:
			if !ir.IsTemp(in.Dest) {
				set[in.Dest] = true
			}
		}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func anyOf(ts []smt.Term) smt.Term {
	if len(ts) == 0 {
		return smt.False
	}
	return smt.Or(ts...)
}

// сравнивает два блока: переменные из writes обоих блоков, переход и исключения
func CheckPair(before, after []ir.Instr, timeout int) Result {
	res := Result{Before: before, After: after}
	labels := map[string]int{}
	for _, t := range append(targets(before), targets(after)...) {
		if _, ok := labels[t]; !ok {
			labels[t] = len(labels) + 1
		}
	}
	a, b := exec("a", labels, before), exec("b", labels, after)
	if a.bad != "" || b.bad != "" {
		res.Status = Unsupported
		return res
	}
	live := writes(append(append([]ir.Instr{}, before...), after...))
	var diffs []smt.Term
	for _, v := range live {
		diffs = append(diffs, smt.Not(smt.Op("=", a.value(v), b.value(v))))
	}
	diffs = append(diffs, smt.Not(smt.Op("=", a.exit, b.exit)))
	trapA, trapB := anyOf(a.traps), anyOf(b.traps)
	differ := smt.Or(smt.Not(smt.Op("=", trapA, trapB)), smt.And(smt.Not(trapA), anyOf(diffs)))

	used := map[string]bool{}
	var scan func(t smt.Term)
	scan = func(t smt.Term) {
		if t.IsAtom() {
			if strings.HasPrefix(t.Atom, "|in ") {
				used[t.Atom] = true
			}
			return
		}
		for _, x := range t.List {
			scan(x)
		}
	}
	scan(differ)
	for _, d := range append(append([][2]interface{}{}, a.defs...), b.defs...) {
		scan(d[1].(smt.Term))
	}
	var inputs []string
	for k := range used {
		inputs = append(inputs, k)
	}
	sort.Strings(inputs)

	var sb strings.Builder
	sb.WriteString("(set-option :produce-models true)\n(set-logic QF_BV)\n")
	for _, in := range inputs {
		fmt.Fprintf(&sb, "(declare-const %s (_ BitVec 32))\n", in)
	}
	for _, d := range append(append([][2]interface{}{}, a.defs...), b.defs...) {
		fmt.Fprintf(&sb, "(define-fun %s () (_ BitVec 32) %s)\n", d[0], d[1].(smt.Term))
	}
	fmt.Fprintf(&sb, "; разное поведение с исключениями или разные результаты без них\n(assert %s)\n", differ)
	res.Script = sb.String() + "(check-sat)\n"

	status, model, err := smt.Check(sb.String(), inputs, timeout)
	if err != nil {
		res.Status = Unknown
		return res
	}
	switch status {
	case smt.Unsat:
		res.Status = Equivalent
	case smt.Sat:
		res.Status = Different
		res.Model = map[string]int64{}
		for name, val := range model {
			if n, ok := smt.ModelInt(val); ok {
				res.Model[strings.TrimSuffix(strings.TrimPrefix(name, "|in "), "|")] = n
			}
		}
	default:
		res.Status = Unknown
	}
	return res
}

func sameInstrs(a, b []ir.Instr) bool { return fmt.Sprint(a) == fmt.Sprint(b) }

// применяет проходы по очереди к каждому базовому блоку IR и проверяет
// каждое изменение. IR должен быть без оптимизаций (compiler.Options{})
func ValidateProgram(p *ir.Program, timeout int) ([]Result, error) {
	var out []Result
	for _, f := range p.Functions {
		g, err := ir.BuildCFG(f)
		if err != nil {
			return nil, err
		}
		for _, blk := range g.Blocks {
			cur := blk.Instructions
			for _, pass := range ir.BlockPasses {
				next := pass.Apply(cur)
				if sameInstrs(cur, next) {
					continue
				}
				r := CheckPair(cur, next, timeout)
				r.Function, r.Block, r.Pass = f.Name, blk.ID, pass.Name
				out = append(out, r)
				cur = next
			}
		}
	}
	return out, nil
}

// фронтенд + IR без оптимизаций + ValidateProgram
func ValidateSource(src string, timeout int) ([]Result, []compiler.Diagnostic, error) {
	r := compiler.BuildIR(src, compiler.Options{})
	if !r.OK() {
		return nil, r.Diagnostics, nil
	}
	res, err := ValidateProgram(r.IR, timeout)
	return res, nil, err
}
