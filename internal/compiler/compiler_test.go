package compiler_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"funny-lexer/internal/compiler"
	"funny-lexer/internal/ir"
)

func needJava(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("java"); err != nil {
		t.Skip("java не найден в PATH: сквозные тесты JVM пропущены")
	}
}

// build компилирует исходник и кладёт .class в temp-каталог.
func build(t *testing.T, src string, opt ir.OptOptions) (dir, class string) {
	t.Helper()
	opts := compiler.Options{ClassName: "Prog", Opt: opt}
	r := compiler.Compile(src, opts)
	if !r.OK() {
		t.Fatalf("compile failed: %+v", r.Diagnostics)
	}
	dir = t.TempDir()
	if err := r.WriteTo(dir); err != nil {
		t.Fatal(err)
	}
	return dir, r.ClassName
}

func readExample(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "examples", "t1", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type runCase struct {
	args   []string
	stdout string // ожидаемый stdout (без перевода строки)
	stderr string // подстрока stderr; непусто => ожидается код возврата 1
}

func c(stdout string, args ...string) runCase { return runCase{args: args, stdout: stdout} }
func fails(stderr string, args ...string) runCase {
	return runCase{args: args, stderr: stderr}
}

func (rc runCase) name() string { return strings.Join(rc.args, " ") }

func runAll(t *testing.T, src string, cases []runCase) {
	t.Helper()
	needJava(t)
	for _, mode := range []struct {
		name string
		opt  ir.OptOptions
	}{
		{"O0", ir.OptOptions{}},
		{"O1", ir.DefaultOptOptions()},
		{"O1+cse", ir.OptOptions{Constants: true, Algebra: true, DCE: true, CSE: true, Branches: true}},
	} {
		dir, class := build(t, src, mode.opt)
		for _, rc := range cases {
			out, errOut, code, err := compiler.RunJava(dir, class, rc.args...)
			if err != nil {
				t.Fatal(err)
			}
			label := fmt.Sprintf("[%s] %s", mode.name, rc.name())
			if rc.stderr != "" {
				if code != 1 || !strings.Contains(errOut, rc.stderr) {
					t.Errorf("%s: want exit 1 and stderr containing %q, got exit %d stderr %q", label, rc.stderr, code, errOut)
				}
				continue
			}
			if code != 0 || strings.TrimSpace(out) != rc.stdout {
				t.Errorf("%s: want %q, got %q (exit %d, stderr %q)", label, rc.stdout, strings.TrimSpace(out), code, errOut)
			}
		}
	}
}

func TestArithmeticIfWhile(t *testing.T) {
	runAll(t, readExample(t, "arith.fun"), []runCase{
		c("5", "abs", "-5"), c("7", "abs", "7"), c("0", "abs", "0"),
		c("5050", "sum_to", "100"), c("0", "sum_to", "0"), c("0", "sum_to", "-3"),
		c("3 2", "divmod", "17", "5"), c("-3 -2", "divmod", "-17", "5"),
		c("19", "fold"),
		c("302", "use_divmod", "17", "5"),
		fails("java.lang.ArithmeticException: / by zero", "divmod", "1", "0"),
	})
}

func TestShortCircuitProtectsArrayAccess(t *testing.T) {
	// a[i] читается только если i < length(a): без ленивого and был бы AIOOBE
	runAll(t, readExample(t, "arith.fun"), []runCase{
		c("7", "sum_abs", "[3,-4,0,9]"), // останавливается на нуле
		c("0", "sum_abs", "[]"),
		c("6", "sum_abs", "[1,2,3]"),
	})
}

func TestRecursionAndLogic(t *testing.T) {
	runAll(t, readExample(t, "recursion.fun"), []runCase{
		c("0", "fib", "0"), c("1", "fib", "1"), c("55", "fib", "10"), c("6765", "fib", "20"),
		c("6", "gcd", "48", "18"), c("1", "gcd", "17", "5"), c("7", "gcd", "7", "0"),
		c("-1", "classify", "-4"), c("0", "classify", "0"), c("0", "classify", "1"), c("1", "classify", "9"),
	})
}

func TestInt32Semantics(t *testing.T) {
	runAll(t, readExample(t, "overflow.fun"), []runCase{
		c("-2147483648", "big"),
		c("-2147483648", "min_value"),
		c("-2147483648", "neg_div"),
		c("-727379968", "mul", "1000000", "1000000"),
		c("1", "mul", "-1", "-1"),
	})
}

func TestImmutableArraysAndMultipleReturns(t *testing.T) {
	runAll(t, readExample(t, "arrays.fun"), []runCase{
		c("[3, 2, 1]", "swap", "[1,2,3]", "0", "2"),
		c("10", "sum", "[1,2,3,4]"), c("0", "sum", "[]"),
		c("1 100", "original_untouched", "[1,2,3]"), // исходный массив не изменился
		c("7", "get", "[5,6,7]", "2"),
		fails("ArrayIndexOutOfBoundsException", "get", "[5,6,7]", "3"),
		fails("ArrayIndexOutOfBoundsException", "get", "[5,6,7]", "-1"),
		fails("ArrayIndexOutOfBoundsException", "swap", "[1]", "0", "5"),
		c("3 [42, 2, 3] 6", "mixed", "[1,2,3]", "42"), // int, int[], int: Object[]
		c("3426", "use_mixed", "[1,2,3]"),
	})
}

func TestCommandLineErrors(t *testing.T) {
	needJava(t)
	dir, class := build(t, readExample(t, "arith.fun"), ir.DefaultOptOptions())
	for _, args := range [][]string{{"nope"}, {"abs"}, {"abs", "x"}} {
		_, errOut, code, err := compiler.RunJava(dir, class, args...)
		if err != nil || code != 2 || !strings.Contains(errOut, "error:") {
			t.Errorf("%v: exit %d stderr %q", args, code, errOut)
		}
	}
}

// Оптимизации не должны менять поведение: перебор входов O0 vs O1.
func TestOptimizationsPreserveBehaviour(t *testing.T) {
	needJava(t)
	src := readExample(t, "recursion.fun") + "\n" + `
mix(a: int, b: int)
returns r: int
uses i, k
{
    i = 0;
    k = 0;
    while (i < 6) {
        if (a * 0 + i > b or not (i != 3)) { k = k + i * 1 + 0; } else { k = k - 1; }
        i = i + 1;
    }
    r = k + (a - a);
}
`
	d0, class0 := build(t, src, ir.OptOptions{})
	d1, class1 := build(t, src, ir.DefaultOptOptions())
	var wg sync.WaitGroup
	errs := make(chan string, 64)
	for _, args := range [][]string{
		{"mix", "1", "2"}, {"mix", "5", "-1"}, {"mix", "0", "100"}, {"mix", "-7", "3"},
		{"fib", "12"}, {"gcd", "84", "36"}, {"classify", "-2"},
	} {
		wg.Add(1)
		go func(args []string) {
			defer wg.Done()
			o0, e0, c0, _ := compiler.RunJava(d0, class0, args...)
			o1, e1, c1, _ := compiler.RunJava(d1, class1, args...)
			if o0 != o1 || c0 != c1 || e0 != e1 {
				errs <- fmt.Sprintf("%v: O0=(%q,%d) O1=(%q,%d)", args, o0, c0, o1, c1)
			}
		}(args)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

func TestOptimizerShrinksCode(t *testing.T) {
	r := compiler.BuildIR(readExample(t, "arith.fun"), compiler.DefaultOptions())
	if !r.OK() {
		t.Fatal(r.Diagnostics)
	}
	before, after := 0, 0
	for i := range r.IR.Functions {
		before += len(r.IRBefore.Functions[i].Instructions)
		after += len(r.IR.Functions[i].Instructions)
	}
	if after >= before {
		t.Fatalf("optimizer did not shrink IR: %d -> %d", before, after)
	}
}

// Типовые ошибки: этап, позиция и текст.
func TestDiagnostics(t *testing.T) {
	cases := []struct {
		file     string
		stage    compiler.Stage
		line     int
		col      int
		fragment string
	}{
		{"assign_param.fun", compiler.StageSemantic, 4, 5, "cannot assign to parameter"},
		{"assign_param_array.fun", compiler.StageSemantic, 4, 5, "cannot modify element of parameter array"},
		{"multi_assign_param.fun", compiler.StageSemantic, 12, 5, "cannot assign to parameter"},
		{"undefined_var.fun", compiler.StageSemantic, 4, 9, "undefined variable"},
		{"type_mismatch.fun", compiler.StageSemantic, 4, 11, "requires int operands"},
		{"bad_call.fun", compiler.StageSemantic, 10, 9, "expects 1 arguments"},
		{"int_overflow_literal.fun", compiler.StageSemantic, 4, 9, "32-bit"},
		{"formula_call.fun", compiler.StageSemantic, 6, 9, "executable code"},
		{"conflicting_types.fun", compiler.StageSemantic, 4, 33, "conflicting types"},
		{"syntax_missing_semicolon.fun", compiler.StageParser, 5, 1, `expected ";"`},
		{"lexical_error.fun", compiler.StageLexer, 4, 11, "unexpected character"},
	}
	for _, tc := range cases {
		t.Run(tc.file, func(t *testing.T) {
			src := readExample(t, filepath.Join("errors", tc.file))
			r := compiler.Compile(src, compiler.DefaultOptions())
			if r.OK() || r.Class != nil {
				t.Fatal("expected compilation to fail without producing a class")
			}
			for _, d := range r.Diagnostics {
				if d.Stage == tc.stage && d.Line == tc.line && d.Column == tc.col && strings.Contains(d.Message, tc.fragment) {
					return
				}
			}
			t.Fatalf("want %s error at %d:%d containing %q; got %+v", tc.stage, tc.line, tc.col, tc.fragment, r.Diagnostics)
		})
	}
}

func TestClassNameFor(t *testing.T) {
	for in, want := range map[string]string{"abs.fun": "Abs", "my-prog_v2.fun": "MyProgV2", "9lives.fun": "Program9lives", "": "Program"} {
		if got := compiler.ClassNameFor(in); got != want {
			t.Errorf("ClassNameFor(%q) = %q, want %q", in, got, want)
		}
	}
}

// Сгенерированный класс должен проходить верификацию JVM с полной проверкой.
func TestGeneratedClassPassesFullVerification(t *testing.T) {
	needJava(t)
	for _, f := range []string{"arith.fun", "recursion.fun", "overflow.fun", "arrays.fun"} {
		r := compiler.Compile(readExample(t, f), compiler.Options{ClassName: "Prog", Opt: ir.DefaultOptOptions()})
		if !r.OK() {
			t.Fatal(r.Diagnostics)
		}
		dir := t.TempDir()
		if err := r.WriteTo(dir); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("java", "-Xverify:all", "-cp", dir, "Prog")
		out, _ := cmd.CombinedOutput()
		if strings.Contains(string(out), "VerifyError") || strings.Contains(string(out), "ClassFormatError") {
			t.Errorf("%s: %s", f, out)
		}
	}
}
