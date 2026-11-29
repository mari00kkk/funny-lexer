// Package codegen переводит IR (трёхадресный код после оптимизаций) в JVM-байт-код.
//
// Отображение типов Funny на JVM:
//
//	int                          -> I
//	int[]                        -> Lfunny/rt/ImmutableIntArray;  (неизменяемый массив)
//	результат функции            -> I | ImmutableIntArray
//	несколько результатов        -> [I   (если все int)  |  [Ljava/lang/Object;  (иначе)
//
// Функция Funny -> public static метод класса программы. Параметры занимают первые
// слоты локальных переменных, затем результаты и локальные переменные, затем слоты
// временных значений: их число и распределение даёт раскраска графа конфликтов (HW4).
package codegen

import (
	"fmt"
	"sort"

	"funny-lexer/internal/classfile"
	"funny-lexer/internal/ir"
	"funny-lexer/internal/jvmrt"
)

const (
	tInt   = "int"
	tArray = "int[]"

	objectClass  = "java/lang/Object"
	integerClass = "java/lang/Integer"
)

var arrayDesc = "L" + jvmrt.ArrayClass + ";"

// JVM-дескриптор типа Funny.
func TypeDesc(t string) string {
	if t == tArray {
		return arrayDesc
	}
	return "I"
}

// ReturnDesc — дескриптор результата функции (схема многозначного возврата).
func ReturnDesc(f *ir.Function) string {
	switch len(f.ReturnTypes) {
	case 0:
		return "V"
	case 1:
		return TypeDesc(f.ReturnTypes[0])
	}
	for _, t := range f.ReturnTypes {
		if t != tInt {
			return "[Ljava/lang/Object;"
		}
	}
	return "[I"
}

// MethodDesc — полный дескриптор метода функции.
func MethodDesc(f *ir.Function) string {
	d := "("
	for _, t := range f.ParameterTypes {
		d += TypeDesc(t)
	}
	return d + ")" + ReturnDesc(f)
}

// Generate строит class-файл программы. className — внутреннее имя класса ("Program").
func Generate(p *ir.Program, className string) ([]byte, error) {
	if p == nil {
		return nil, fmt.Errorf("nil IR program")
	}
	cl := classfile.NewClass(className)
	for i := range p.Functions {
		f := &p.Functions[i]
		code := cl.AddMethod(classfile.AccPublic|classfile.AccStatic, f.Name, MethodDesc(f))
		g := &funcGen{prog: p, fn: f, code: code, class: className}
		if err := g.generate(); err != nil {
			return nil, fmt.Errorf("function %s: %w", f.Name, err)
		}
	}
	// public static void main(String[] args) { Runner.run(Program.class, args); }
	mc := cl.AddMethod(classfile.AccPublic|classfile.AccStatic, "main", "([Ljava/lang/String;)V")
	mc.ReserveLocals(1)
	mc.LdcClass(className)
	mc.ALoad(0)
	mc.Invoke(classfile.Invokestatic, jvmrt.RunnerClass, "run", "(Ljava/lang/Class;[Ljava/lang/String;)V")
	mc.Op(classfile.Return, 0)
	return cl.Bytes()
}

type funcGen struct {
	prog  *ir.Program
	fn    *ir.Function
	code  *classfile.Code
	class string

	slots    map[string]int // переменные и временные -> слот локальных переменных
	types    map[string]string
	useCount map[string]int
	labels   map[string]*classfile.Label
}

func (g *funcGen) label(name string) *classfile.Label {
	if l, ok := g.labels[name]; ok {
		return l
	}
	l := g.code.NewLabel()
	g.labels[name] = l
	return l
}

func (g *funcGen) typeOf(op string) string {
	if _, ok := ir.ConstValue(op); ok {
		return tInt
	}
	if t, ok := g.types[op]; ok {
		return t
	}
	if t, ok := g.fn.TypeOfVar(op); ok {
		return t
	}
	return tInt
}

// inferTempTypes определяет тип каждого временного значения по его определению.
func (g *funcGen) inferTempTypes() error {
	g.types = map[string]string{}
	for _, x := range g.fn.Instructions {
		switch x.Op {
		case ir.OpConst, ir.OpBin, ir.OpUnary, ir.OpLoad, ir.OpLength:
			if ir.IsTemp(x.Dest) {
				g.types[x.Dest] = tInt
			}
		case ir.OpMove:
			if ir.IsTemp(x.Dest) {
				g.types[x.Dest] = g.typeOf(x.Arg1)
			}
		case ir.OpCall:
			callee := g.prog.Func(x.Arg1)
			if callee == nil {
				return fmt.Errorf("call of unknown function %q", x.Arg1)
			}
			if ir.IsTemp(x.Dest) && len(callee.ReturnTypes) == 1 {
				g.types[x.Dest] = callee.ReturnTypes[0]
			}
		}
	}
	return nil
}

// allocateSlots: параметры, результаты, локальные; затем слоты временных по раскраске.
func (g *funcGen) allocateSlots() error {
	g.slots = map[string]int{}
	next := 0
	for _, n := range g.fn.Parameters {
		g.slots[n] = next
		next++
	}
	for _, n := range g.fn.Returns {
		if _, dup := g.slots[n]; !dup {
			g.slots[n] = next
			next++
		}
	}
	for _, n := range g.fn.Locals {
		if _, dup := g.slots[n]; !dup {
			g.slots[n] = next
			next++
		}
	}
	cfg, err := ir.BuildCFG(*g.fn)
	if err != nil {
		return err
	}
	live := ir.AnalyzeLiveness(cfg)
	graph := ir.BuildInterference(*g.fn, cfg, live)
	colors := ir.GreedyColor(graph)
	base := next
	for t, c := range colors {
		g.slots[t] = base + c
	}
	// временные, которых нет в графе (не должно случаться), получают собственные слоты
	extra := base + ir.ColorCount(colors)
	var missing []string
	for _, x := range g.fn.Instructions {
		for _, n := range append(ir.Uses(x), ir.Defs(x)...) {
			if ir.IsTemp(n) {
				if _, ok := g.slots[n]; !ok {
					missing = append(missing, n)
				}
			}
		}
	}
	sort.Strings(missing)
	for _, n := range missing {
		if _, ok := g.slots[n]; !ok {
			g.slots[n] = extra
			extra++
		}
	}
	return nil
}

func (g *funcGen) generate() error {
	if err := g.inferTempTypes(); err != nil {
		return err
	}
	if err := g.allocateSlots(); err != nil {
		return err
	}
	g.labels = map[string]*classfile.Label{}
	g.useCount = map[string]int{}
	for _, x := range g.fn.Instructions {
		for _, u := range ir.Uses(x) {
			g.useCount[u]++
		}
	}
	g.code.ReserveLocals(len(g.fn.Parameters))

	// Инициализация результатов и локальных переменных значением по умолчанию:
	// 0 для int, пустой массив для int[] (верификатору нужна определённость до чтения).
	init := func(name string) {
		if g.fn.IsParam(name) {
			return
		}
		t, _ := g.fn.TypeOfVar(name)
		if t == tArray {
			g.code.Invoke(classfile.Invokestatic, jvmrt.ArrayClass, "empty", "()"+arrayDesc)
			g.code.AStore(g.slots[name])
		} else {
			g.code.Iconst(0)
			g.code.IStore(g.slots[name])
		}
	}
	seen := map[string]bool{}
	for _, n := range append(append([]string(nil), g.fn.Returns...), g.fn.Locals...) {
		if !seen[n] {
			seen[n] = true
			init(n)
		}
	}

	ins := g.fn.Instructions
	for i := 0; i < len(ins); {
		n, err := g.instr(ins, i)
		if err != nil {
			return fmt.Errorf("%s: %w", ins[i].String(), err)
		}
		i += n
	}
	return nil
}

func (g *funcGen) load(op string) {
	if v, ok := ir.ConstValue(op); ok {
		g.code.Iconst(v)
		return
	}
	slot, ok := g.slots[op]
	if !ok {
		panic(fmt.Sprintf("codegen: unknown operand %q", op))
	}
	if g.typeOf(op) == tArray {
		g.code.ALoad(slot)
	} else {
		g.code.ILoad(slot)
	}
}

func (g *funcGen) store(dest, valueType string) {
	t := valueType
	if !ir.IsTemp(dest) {
		if dt, ok := g.fn.TypeOfVar(dest); ok {
			t = dt
		}
	}
	if t == tArray {
		g.code.AStore(g.slots[dest])
	} else {
		g.code.IStore(g.slots[dest])
	}
}

// Операции сравнения: прямой и инвертированный переходы, форма со сравнением с нулём.
type cmpOps struct{ cmp, cmpZero, inv, invZero byte }

var comparisons = map[string]cmpOps{
	"==": {classfile.IfIcmpeq, classfile.Ifeq, classfile.IfIcmpne, classfile.Ifne},
	"!=": {classfile.IfIcmpne, classfile.Ifne, classfile.IfIcmpeq, classfile.Ifeq},
	"<":  {classfile.IfIcmplt, classfile.Iflt, classfile.IfIcmpge, classfile.Ifge},
	"<=": {classfile.IfIcmple, classfile.Ifle, classfile.IfIcmpgt, classfile.Ifgt},
	">":  {classfile.IfIcmpgt, classfile.Ifgt, classfile.IfIcmple, classfile.Ifle},
	">=": {classfile.IfIcmpge, classfile.Ifge, classfile.IfIcmplt, classfile.Iflt},
}

var mirror = map[string]string{"==": "==", "!=": "!=", "<": ">", "<=": ">=", ">": "<", ">=": "<="}

// emitCompareJump: переход на target, если (a op b) истинно (invert — ложно).
func (g *funcGen) emitCompareJump(op, a, b string, invert bool, target *classfile.Label) {
	ops := comparisons[op]
	pick := func(direct, inverted byte) byte {
		if invert {
			return inverted
		}
		return direct
	}
	if v, ok := ir.ConstValue(b); ok && v == 0 {
		g.load(a)
		g.code.Jump(pick(ops.cmpZero, ops.invZero), target)
		return
	}
	if v, ok := ir.ConstValue(a); ok && v == 0 {
		g.load(b)
		m := comparisons[mirror[op]]
		g.code.Jump(pick(m.cmpZero, m.invZero), target)
		return
	}
	g.load(a)
	g.load(b)
	g.code.Jump(pick(ops.cmp, ops.inv), target)
}

// instr генерирует код для ins[i] и возвращает число поглощённых инструкций.
func (g *funcGen) instr(ins []ir.Instr, i int) (int, error) {
	x := ins[i]
	c := g.code
	switch x.Op {
	case ir.OpLabel:
		c.Mark(g.label(x.Target))

	case ir.OpJump:
		c.Jump(classfile.Goto, g.label(x.Target))

	case ir.OpBranch:
		g.load(x.Arg1)
		c.Jump(classfile.Ifne, g.label(x.Target))

	case ir.OpConst:
		v, ok := ir.ConstValue(x.Arg1)
		if !ok {
			return 0, fmt.Errorf("bad constant %q", x.Arg1)
		}
		c.Iconst(v)
		g.store(x.Dest, tInt)

	case ir.OpMove:
		g.load(x.Arg1)
		g.store(x.Dest, g.typeOf(x.Arg1))

	case ir.OpUnary:
		g.load(x.Arg1)
		switch x.Operator {
		case "-":
			c.Op(classfile.Ineg, 0)
		case "!":
			c.Iconst(1)
			c.Op(classfile.Ixor, -1)
		default:
			return 0, fmt.Errorf("unsupported unary operator %q", x.Operator)
		}
		g.store(x.Dest, tInt)

	case ir.OpBin:
		return g.binary(ins, i)

	case ir.OpLoad:
		g.load(x.Arg1)
		g.load(x.Arg2)
		c.Invoke(classfile.Invokevirtual, jvmrt.ArrayClass, "get", "(I)I")
		g.store(x.Dest, tInt)

	case ir.OpStore:
		// a[i] = v  ==>  a = a.set(i, v)
		g.load(x.Arg1)
		g.load(x.Arg2)
		g.load(x.Dest)
		c.Invoke(classfile.Invokevirtual, jvmrt.ArrayClass, "set", "(II)"+arrayDesc)
		g.store(x.Arg1, tArray)

	case ir.OpLength:
		g.load(x.Arg1)
		c.Invoke(classfile.Invokevirtual, jvmrt.ArrayClass, "length", "()I")
		g.store(x.Dest, tInt)

	case ir.OpCall:
		return 1, g.call(x)

	case ir.OpReturn:
		g.ret(x)

	case ir.OpNop, ir.OpParam:

	default:
		return 0, fmt.Errorf("unsupported IR operation %q", x.Op)
	}
	return 1, nil
}

func (g *funcGen) binary(ins []ir.Instr, i int) (int, error) {
	x := ins[i]
	c := g.code
	if _, isCmp := comparisons[x.Operator]; isCmp {
		// сравнение + условный переход по его результату -> один if_icmpXX / ifXX
		if i+1 < len(ins) && ins[i+1].Op == ir.OpBranch && ins[i+1].Arg1 == x.Dest && g.useCount[x.Dest] == 1 {
			br := ins[i+1]
			// «if c goto T; goto F; T:» -> «if !c goto F; T:»
			if i+2 < len(ins) && ins[i+2].Op == ir.OpJump {
				for k := i + 3; k < len(ins) && ins[k].Op == ir.OpLabel; k++ {
					if ins[k].Target == br.Target {
						g.emitCompareJump(x.Operator, x.Arg1, x.Arg2, true, g.label(ins[i+2].Target))
						return 3, nil
					}
				}
			}
			g.emitCompareJump(x.Operator, x.Arg1, x.Arg2, false, g.label(br.Target))
			return 2, nil
		}
		// значение сравнения нужно как число 0/1
		yes, end := c.NewLabel(), c.NewLabel()
		g.emitCompareJump(x.Operator, x.Arg1, x.Arg2, false, yes)
		c.Iconst(0)
		c.Jump(classfile.Goto, end)
		c.Mark(yes)
		c.Iconst(1)
		c.Mark(end)
		g.store(x.Dest, tInt)
		return 1, nil
	}
	g.load(x.Arg1)
	g.load(x.Arg2)
	switch x.Operator {
	case "+":
		c.Op(classfile.Iadd, -1)
	case "-":
		c.Op(classfile.Isub, -1)
	case "*":
		c.Op(classfile.Imul, -1)
	case "/":
		c.Op(classfile.Idiv, -1)
	case "and", "&&":
		c.Op(classfile.Iand, -1)
	case "or", "||":
		c.Op(classfile.Ior, -1)
	case "->":
		// a -> b  ==  (a ^ 1) | b  (значения 0/1); a уже на стеке под b
		c.Op(classfile.Swap, 0)
		c.Iconst(1)
		c.Op(classfile.Ixor, -1)
		c.Op(classfile.Swap, 0)
		c.Op(classfile.Ior, -1)
	default:
		return 0, fmt.Errorf("unsupported binary operator %q", x.Operator)
	}
	g.store(x.Dest, tInt)
	return 1, nil
}

func (g *funcGen) call(x ir.Instr) error {
	c := g.code
	callee := g.prog.Func(x.Arg1)
	if callee == nil {
		return fmt.Errorf("call of unknown function %q", x.Arg1)
	}
	if len(x.Args) != len(callee.Parameters) {
		return fmt.Errorf("call of %s: expected %d arguments, got %d", callee.Name, len(callee.Parameters), len(x.Args))
	}
	for _, a := range x.Args {
		g.load(a)
	}
	c.Invoke(classfile.Invokestatic, g.class, callee.Name, MethodDesc(callee))
	if len(x.Dests) == 0 {
		if len(callee.ReturnTypes) == 1 && x.Dest != "" {
			g.store(x.Dest, callee.ReturnTypes[0])
		} else if len(callee.ReturnTypes) >= 1 {
			c.Op(classfile.Pop, -1)
		}
		return nil
	}
	if len(x.Dests) != len(callee.ReturnTypes) {
		return fmt.Errorf("call of %s returns %d values, %d targets", callee.Name, len(callee.ReturnTypes), len(x.Dests))
	}
	if len(x.Dests) == 1 {
		g.store(x.Dests[0], callee.ReturnTypes[0])
		return nil
	}
	allInt := ReturnDesc(callee) == "[I"
	for k, d := range x.Dests {
		if k < len(x.Dests)-1 {
			c.Op(classfile.Dup, 1)
		}
		c.Iconst(int32(k))
		switch {
		case allInt:
			c.Op(classfile.Iaload, -1)
		case callee.ReturnTypes[k] == tInt:
			c.Op(classfile.Aaload, -1)
			c.TypeOp(classfile.Checkcast, integerClass, 0)
			c.Invoke(classfile.Invokevirtual, integerClass, "intValue", "()I")
		default:
			c.Op(classfile.Aaload, -1)
			c.TypeOp(classfile.Checkcast, jvmrt.ArrayClass, 0)
		}
		g.store(d, callee.ReturnTypes[k])
	}
	return nil
}

func (g *funcGen) ret(x ir.Instr) {
	c := g.code
	switch len(x.Args) {
	case 0:
		c.Op(classfile.Return, 0)
	case 1:
		g.load(x.Args[0])
		if g.typeOf(x.Args[0]) == tArray {
			c.Op(classfile.Areturn, -1)
		} else {
			c.Op(classfile.Ireturn, -1)
		}
	default:
		allInt := ReturnDesc(g.fn) == "[I"
		c.Iconst(int32(len(x.Args)))
		if allInt {
			c.NewIntArray()
		} else {
			c.TypeOp(classfile.Anewarray, objectClass, 0)
		}
		for k, a := range x.Args {
			c.Op(classfile.Dup, 1)
			c.Iconst(int32(k))
			g.load(a)
			switch {
			case allInt:
				c.Op(classfile.Iastore, -3)
			case g.typeOf(a) == tInt:
				c.Invoke(classfile.Invokestatic, integerClass, "valueOf", "(I)Ljava/lang/Integer;")
				c.Op(classfile.Aastore, -3)
			default:
				c.Op(classfile.Aastore, -3)
			}
		}
		c.Op(classfile.Areturn, -1)
	}
}
