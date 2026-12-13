package llvm_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"funny-lexer/internal/compiler"
	"funny-lexer/internal/llvm"
)

func generate(t *testing.T, src string) (string, error) {
	t.Helper()
	r := compiler.BuildIR(src, compiler.Options{Opt: compilerDefaults()})
	if !r.OK() {
		t.Fatalf("frontend: %+v", r.Diagnostics)
	}
	return llvm.Generate(r.IR)
}

func example(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "examples", rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestGenerateScalarProgram(t *testing.T) {
	text, err := generate(t, example(t, "final/scalar.fun"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"define i32 @fn_abs(i32 %a0)", "define i32 @fn_sum_to(i32 %a0)",
		"define i32 @fn_gcd(i32 %a0, i32 %a1)", "define i32 @fn_quotient(i32 %a0, i32 %a1)",
		"call i32 @fn_abs(", "call i32 @funny_div(", "define i32 @main(",
		"icmp sgt", "icmp sle",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Count(text, "define ") != strings.Count(text, "\n}\n") {
		t.Error("unbalanced function definitions")
	}
}

func TestUnsupportedFunctionsAreRejected(t *testing.T) {
	for name, src := range map[string]string{
		"arrays": "sum(a: int[]) returns s: int uses i { i = 0; while (i < length(a)) { s = s + a[i]; i = i + 1; } }",
		"tuples": "f(a: int) returns x: int, y: int { x = a; y = a; }",
	} {
		_, err := generate(t, src)
		if err == nil || !strings.Contains(err.Error(), "does not support") {
			t.Errorf("%s: want unsupported error, got %v", name, err)
		}
	}
}

// Если установлен clang, собираем модуль и сравниваем вывод с ожидаемым.
func TestCompiledBinary(t *testing.T) {
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang не найден: проверка исполняемого файла пропущена")
	}
	text, err := generate(t, example(t, "final/scalar.fun"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	ll, bin := filepath.Join(dir, "module.ll"), filepath.Join(dir, "prog")
	if err := os.WriteFile(ll, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(clang, ll, "-o", bin).CombinedOutput(); err != nil {
		t.Fatalf("clang: %v\n%s", err, out)
	}
	for _, c := range []struct {
		args []string
		want string
		code int
	}{
		{[]string{"sum_to", "100"}, "5050\n", 0},
		{[]string{"gcd", "-12", "18"}, "6\n", 0},
		{[]string{"quotient", "-17", "5"}, "-3\n", 0},
		{[]string{"quotient", "-2147483648", "-1"}, "-2147483648\n", 0},
		{[]string{"quotient", "1", "0"}, "", 1},
		{[]string{"gcd", "1"}, "", 2},
	} {
		cmd := exec.Command(bin, c.args...)
		out, _ := cmd.Output()
		code := cmd.ProcessState.ExitCode()
		if string(out) != c.want || code != c.code {
			t.Errorf("%v: got %q exit %d, want %q exit %d", c.args, out, code, c.want, c.code)
		}
	}
}
