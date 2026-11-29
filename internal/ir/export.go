package ir

func Uses(i Instr) []string { return uses(i) }

func Defs(i Instr) []string { return defs(i) }

func IsTemp(s string) bool { return isTemp(s) }

// разбирает целочисленный операнд как 32-битную константу JVM
func ConstValue(s string) (int32, bool) {
	v, ok := isInt32(s)
	return int32(v), ok
}
