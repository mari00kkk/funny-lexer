package ir

// один локальный проход оптимизатора над базовым блоком
// Нужен проверке трансляции (internal/tv): каждый проход применяется к блоку отдельно,
// и результат сравнивается с исходным блоком решателем
type BlockPass struct {
	Name  string
	Apply func(block []Instr) []Instr
}

func cloneInstrs(in []Instr) []Instr {
	out := make([]Instr, len(in))
	for i, x := range in {
		x.Dests = append([]string(nil), x.Dests...)
		x.Args = append([]string(nil), x.Args...)
		out[i] = x
	}
	return out
}

// локальные проходы в порядке применения
var BlockPasses = []BlockPass{
	{"const-prop", func(b []Instr) []Instr {
		b = cloneInstrs(b)
		propagateRange(b, OptOptions{Constants: true})
		return b
	}},
	{"algebra", func(b []Instr) []Instr {
		b = cloneInstrs(b)
		propagateRange(b, OptOptions{Algebra: true})
		return b
	}},
	{"dce", func(b []Instr) []Instr {
		b = cloneInstrs(b)
		dceRange(&b, 0, len(b))
		return b
	}},
	{"cse", func(b []Instr) []Instr {
		b = cloneInstrs(b)
		cseRange(b)
		return b
	}},
}
