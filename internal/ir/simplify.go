package ir

// Оптимизации на уровне графа потока управления.

func isTemp(s string) bool { return len(s) > 0 && s[0] == '%' }

// simplifyControlFlow выполняет до неподвижной точки
// свёртку условных переходов с константным условием
// удаление условного перехода на следующую инструкцию
// «проброс» переходов через метки, за которыми сразу идёт goto
// удаление недостижимых инструкций
// удаление goto на непосредственно следующую метку
// удаление меток, на которые никто не ссылается
func simplifyControlFlow(ins []Instr) []Instr {
	for iter := 0; iter < 32; iter++ {
		changed := false

		//  константные условия
		out := make([]Instr, 0, len(ins))
		for _, x := range ins {
			if x.Op == OpBranch {
				if v, ok := isInt32(x.Arg1); ok {
					changed = true
					if v != 0 {
						out = append(out, Instr{Op: OpJump, Target: x.Target})
					}
					continue
				}
			}
			out = append(out, x)
		}
		ins = out

		//  проброс переходов
		var c bool
		ins, c = threadJumps(ins)
		changed = changed || c

		//  недостижимый код
		ins, c = removeUnreachable(ins)
		changed = changed || c

		//  переходы на следующую метку
		ins, c = removeJumpsToNext(ins)
		changed = changed || c

		//  неиспользуемые метки
		ins, c = removeUnusedLabels(ins)
		changed = changed || c

		if !changed {
			break
		}
	}
	return ins
}

// возвращает индекс первой не-метки начиная с i
func nextRealIndex(ins []Instr, i int) int {
	for i < len(ins) && ins[i].Op == OpLabel {
		i++
	}
	return i
}

func threadJumps(ins []Instr) ([]Instr, bool) {
	labelAt := map[string]int{}
	for i, x := range ins {
		if x.Op == OpLabel {
			labelAt[x.Target] = i
		}
	}
	final := func(l string) string {
		seen := map[string]bool{}
		for !seen[l] {
			seen[l] = true
			i, ok := labelAt[l]
			if !ok {
				return l
			}
			j := nextRealIndex(ins, i)
			if j < len(ins) && ins[j].Op == OpJump && ins[j].Target != l {
				l = ins[j].Target
				continue
			}
			return l
		}
		return l
	}
	changed := false
	out := append([]Instr(nil), ins...)
	for i := range out {
		if out[i].Op == OpJump || out[i].Op == OpBranch {
			if t := final(out[i].Target); t != out[i].Target {
				out[i].Target = t
				changed = true
			}
		}
	}
	return out, changed
}

func removeUnreachable(ins []Instr) ([]Instr, bool) {
	if len(ins) == 0 {
		return ins, false
	}
	labelAt := map[string]int{}
	for i, x := range ins {
		if x.Op == OpLabel {
			labelAt[x.Target] = i
		}
	}
	reach := make([]bool, len(ins))
	stack := []int{0}
	for len(stack) > 0 {
		i := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for i >= 0 && i < len(ins) && !reach[i] {
			reach[i] = true
			switch ins[i].Op {
			case OpJump:
				if t, ok := labelAt[ins[i].Target]; ok {
					stack = append(stack, t)
				}
				i = -1
			case OpBranch:
				if t, ok := labelAt[ins[i].Target]; ok {
					stack = append(stack, t)
				}
				i++
			case OpReturn:
				i = -1
			default:
				i++
			}
		}
	}
	out := make([]Instr, 0, len(ins))
	for i, x := range ins {
		if reach[i] {
			out = append(out, x)
		}
	}
	return out, len(out) != len(ins)
}

func removeJumpsToNext(ins []Instr) ([]Instr, bool) {
	out := make([]Instr, 0, len(ins))
	changed := false
	for i, x := range ins {
		if (x.Op == OpJump || x.Op == OpBranch) && targetsNextLabel(ins, i) {
			changed = true
			continue
		}
		out = append(out, x)
	}
	return out, changed
}

// переход ins[i] ведёт на метку, идущую сразу за ним
func targetsNextLabel(ins []Instr, i int) bool {
	for next := i + 1; next < len(ins) && ins[next].Op == OpLabel; next++ {
		if ins[next].Target == ins[i].Target {
			return true
		}
	}
	return false
}

func removeUnusedLabels(ins []Instr) ([]Instr, bool) {
	used := map[string]bool{}
	for _, x := range ins {
		if x.Op == OpJump || x.Op == OpBranch {
			used[x.Target] = true
		}
	}
	out := make([]Instr, 0, len(ins))
	for _, x := range ins {
		if x.Op == OpLabel && !used[x.Target] {
			continue
		}
		out = append(out, x)
	}
	return out, len(out) != len(ins)
}

// удаляет по всей функции определения временных, которые нигде не
// используются (и не имеют побочных эффектов). Повторяется до неподвижной точки
func removeDeadTemps(ins []Instr) []Instr {
	for {
		count := map[string]int{}
		for _, x := range ins {
			for _, u := range uses(x) {
				count[u]++
			}
			if x.Op == OpReturn {
				for _, a := range x.Args {
					count[a]++
				}
			}
		}
		out := make([]Instr, 0, len(ins))
		for _, x := range ins {
			if d := def(x); d != "" && isTemp(d) && count[d] == 0 && !hasSideEffect(x) {
				continue
			}
			out = append(out, x)
		}
		if len(out) == len(ins) {
			return out
		}
		ins = out
	}
}
