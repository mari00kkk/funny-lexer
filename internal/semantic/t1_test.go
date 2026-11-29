package semantic_test

import (
	"strings"
	"testing"

	"funny-lexer/internal/compiler"
	"funny-lexer/internal/semantic"
)

// check прогоняет фронтенд и возвращает семантические ошибки.
func check(t *testing.T, src string) []compiler.Diagnostic {
	t.Helper()
	return compiler.Check(src, compiler.DefaultOptions()).Diagnostics
}

func expectError(t *testing.T, src string, line, col int, fragment string) {
	t.Helper()
	for _, d := range check(t, src) {
		if d.Line == line && d.Column == col && strings.Contains(d.Message, fragment) {
			return
		}
	}
	t.Fatalf("expected error %d:%d containing %q, got %+v", line, col, fragment, check(t, src))
}

func TestWriteToParameterIsError(t *testing.T) {
	expectError(t, "f(x: int)\nreturns r: int\n{\n    x = 1;\n    r = x;\n}\n", 4, 5, `cannot assign to parameter "x"`)
}

func TestWriteToParameterArrayElementIsError(t *testing.T) {
	expectError(t, "f(a: int[])\nreturns r: int\n{\n    a[0] = 1;\n    r = a[0];\n}\n", 4, 5, `cannot modify element of parameter array "a"`)
}

func TestMultiAssignToParameterIsError(t *testing.T) {
	src := "pair()\nreturns p: int, q: int\n{\n    p = 1;\n    q = 2;\n}\n\nf(x: int)\nreturns r: int\nuses y\n{\n    x, y = pair();\n    r = y;\n}\n"
	expectError(t, src, 12, 5, `cannot assign to parameter "x"`)
}

func TestResultAndLocalVariablesAreWritable(t *testing.T) {
	src := "f(a: int[])\nreturns r: int[]\nuses t\n{\n    r = a;\n    r[0] = 1;\n    t = 5;\n    t = t + 1;\n}\n"
	if ds := check(t, src); len(ds) != 0 {
		t.Fatalf("unexpected errors: %+v", ds)
	}
}

func TestErrorsCarryPositions(t *testing.T) {
	cases := []struct {
		src       string
		line, col int
		fragment  string
	}{
		{"f()\nreturns r: int\n{\n    r = missing + 1;\n}\n", 4, 9, `undefined variable "missing"`},
		{"f(a: int[])\nreturns r: int\n{\n    r = a + 1;\n}\n", 4, 11, "requires int operands"},
		{"g(x: int)\nreturns r: int\n{\n    r = x;\n}\nf()\nreturns r: int\n{\n    r = g(1, 2);\n}\n", 9, 9, "expects 1 arguments, got 2"},
		{"f()\nreturns r: int\n{\n    r = 2147483648;\n}\n", 4, 9, "does not fit into 32-bit int"},
		{"positive(x: int) => x > 0\nf(a: int)\nreturns r: int\n{\n    r = positive(a);\n}\n", 5, 9, "cannot be called in executable code"},
		{"f(a: int[])\nreturns r: int\n{\n    if (a == a) { r = 1; }\n}\n", 4, 11, "requires int operands"},
	}
	for _, c := range cases {
		expectError(t, c.src, c.line, c.col, c.fragment)
	}
}

func TestMinInt32LiteralUnderUnaryMinusIsAllowed(t *testing.T) {
	if ds := check(t, "f()\nreturns r: int\n{\n    r = -2147483648;\n}\n"); len(ds) != 0 {
		t.Fatalf("unexpected errors: %+v", ds)
	}
}

func TestLengthBuiltin(t *testing.T) {
	if ds := check(t, "f(a: int[])\nreturns r: int\n{\n    r = length(a);\n}\n"); len(ds) != 0 {
		t.Fatalf("unexpected errors: %+v", ds)
	}
	expectError(t, "f(a: int)\nreturns r: int\n{\n    r = length(a);\n}\n", 4, 16, "expected int[], got int")
}

func TestVariableTypesAreExportedForBackend(t *testing.T) {
	r := compiler.Check("f(a: int[])\nreturns r: int\nuses b\n{\n    b = a;\n    x = 1;\n    r = x;\n}\n", compiler.DefaultOptions())
	if !r.OK() {
		t.Fatal(r.Diagnostics)
	}
	vars := r.Semantic.FunctionVars["f"]
	want := map[string]semantic.Type{"a": semantic.IntArray, "r": semantic.Int, "b": semantic.IntArray, "x": semantic.Int}
	for n, ty := range want {
		if vars[n] != ty {
			t.Errorf("type of %s = %q, want %q", n, vars[n], ty)
		}
	}
}

func TestConflictingTypesForOneNameAreRejected(t *testing.T) {
	src := "f(a: int[])\nreturns r: int\n{\n    if (true) { x = 1; } else { x = a; }\n    r = 0;\n}\n"
	expectError(t, src, 4, 33, "conflicting types")
}

func TestUninferableVariableIsRejected(t *testing.T) {
	expectError(t, "f()\nreturns r: int\nuses z\n{\n    r = 1;\n}\n", 3, 6, `cannot infer type of variable "z"`)
}
