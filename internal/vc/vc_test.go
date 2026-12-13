package vc_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"funny-lexer/internal/smt"
	"funny-lexer/internal/vc"
)

func need(t *testing.T) {
	t.Helper()
	if !smt.Available() {
		t.Skip("z3 не найден: проверки VC пропущены")
	}
}

func verify(t *testing.T, src string, opts vc.Options) *vc.Result {
	t.Helper()
	opts.Timeout = 20
	res, diags, err := vc.VerifySource(src, opts)
	if err != nil || len(diags) > 0 {
		t.Fatalf("err=%v diagnostics=%v", err, diags)
	}
	return res
}

func statuses(r *vc.Result) map[string]vc.Status {
	m := map[string]vc.Status{}
	for _, g := range r.Goals {
		key := g.Function + "/" + g.Label
		m[key] = g.Status
	}
	return m
}

func TestHW6ExamplesAreProved(t *testing.T) {
	need(t)
	src, err := os.ReadFile(filepath.Join("..", "..", "examples", "hw6", "hoare.fun"))
	if err != nil {
		t.Fatal(err)
	}
	for _, overflow := range []bool{false, true} {
		res := verify(t, string(src), vc.Options{Overflow: overflow})
		if len(res.Skipped) != 0 {
			t.Fatalf("skipped: %v", res.Skipped)
		}
		if len(res.Goals) != 10 {
			t.Errorf("overflow=%v: want 10 goals, got %d", overflow, len(res.Goals))
		}
		for _, g := range res.Goals {
			if g.Status != vc.Proved {
				t.Errorf("overflow=%v: %s: %s (line %d): %s %v", overflow, g.Function, g.Label, g.Line, g.Status, g.Model)
			}
		}
	}
}

func TestWrongInvariantIsRefuted(t *testing.T) {
	need(t)
	res := verify(t, `
sum_to(n: int)
requires n >= 0
returns s: int
ensures 2 * s == n * (n + 1)
uses i
{
    i = 0;
    s = 0;
    while (i < n)
    invariant 0 <= i and i <= n and 2 * s == i * i
    {
        i = i + 1;
        s = s + i;
    }
}`, vc.Options{})
	var preserved *vc.Goal
	for i, g := range res.Goals {
		if strings.Contains(g.Label, "сохраняется") {
			preserved = &res.Goals[i]
		}
	}
	if preserved == nil || preserved.Status != vc.Counterexample || len(preserved.Model) == 0 {
		t.Fatalf("want counterexample with model, got %+v", res.Goals)
	}
}

func TestWeakPostconditionIsRefuted(t *testing.T) {
	need(t)
	res := verify(t, `
f(x: int)
requires true
returns r: int
ensures r > x
{
    r = x + 1;
    if (x > 5) { r = x; }
}`, vc.Options{})
	if got := res.Goals[0].Status; got != vc.Counterexample {
		t.Fatalf("want counterexample, got %s", got)
	}
	if x := res.Goals[0].Model["x"]; x <= 5 {
		t.Errorf("counterexample must have x > 5, got %d", x)
	}
}

func TestOverflowObligation(t *testing.T) {
	need(t)
	src := `
inc(x: int)
requires true
returns r: int
ensures r == x + 1
{
    r = x + 1;
}`
	if st := verify(t, src, vc.Options{}).Goals[0].Status; st != vc.Proved {
		t.Errorf("mathematical ints: want proved, got %s", st)
	}
	res := verify(t, src, vc.Options{Overflow: true})
	if res.Goals[0].Status != vc.Counterexample || res.Goals[0].Model["x"] != 2147483647 {
		t.Errorf("int32: want counterexample x=MaxInt32, got %+v", res.Goals[0])
	}
	bounded := strings.Replace(src, "requires true", "requires x < 2147483647", 1)
	if st := verify(t, bounded, vc.Options{Overflow: true}).Goals[0].Status; st != vc.Proved {
		t.Errorf("bounded: want proved, got %s", st)
	}
}

func TestDivisionIsSafeAndTruncating(t *testing.T) {
	need(t)
	unsafe := `
d(a: int, b: int)
requires true
returns q: int
ensures true
{
    q = a / b;
}`
	res := verify(t, unsafe, vc.Options{})
	if res.Goals[0].Status != vc.Counterexample || res.Goals[0].Model["b"] != 0 {
		t.Errorf("division by zero must be refuted with b=0, got %+v", res.Goals[0])
	}
	// как на JVM: -7 / 2 == -3 (а не -4)
	trunc := `
d()
requires true
returns q: int
ensures q == -3
{
    q = -7 / 2;
}`
	if st := verify(t, trunc, vc.Options{}).Goals[0].Status; st != vc.Proved {
		t.Errorf("-7 / 2 must be -3: %s", st)
	}
}

func TestAssertAssumeAndFormulas(t *testing.T) {
	need(t)
	res := verify(t, `
positive(x: int) => x > 0

f(x: int)
requires positive(x)
returns r: int
ensures r > 1
{
    assume x < 10;
    r = x + 1;
    assert r <= 10;
}`, vc.Options{})
	if res.Goals[0].Status != vc.Proved {
		t.Fatalf("%+v", res.Goals[0])
	}
	bad := verify(t, `
f(x: int)
requires x > 0
returns r: int
{
    r = x;
    assert r > 1;
}`, vc.Options{})
	if bad.Goals[0].Status != vc.Counterexample || bad.Goals[0].Model["x"] != 1 {
		t.Fatalf("assert must be refuted at x=1: %+v", bad.Goals[0])
	}
}

func TestUnsupportedFunctionsAreSkipped(t *testing.T) {
	need(t)
	res := verify(t, `
get(a: int[], i: int)
returns r: int
{
    r = a[i];
}

one(x: int)
returns r: int
ensures r == x
{
    r = x;
}`, vc.Options{})
	if len(res.Skipped) != 1 || res.Skipped[0].Function != "get" {
		t.Fatalf("skipped: %+v", res.Skipped)
	}
	if st := statuses(res)["one/постусловие и безопасность операций"]; st != vc.Proved {
		t.Errorf("one: %v", res.Goals)
	}
}

func TestFrontendErrorsAreReported(t *testing.T) {
	_, diags, err := vc.VerifySource("f(x: int) returns r: int { r = y; }", vc.Options{})
	if err != nil || len(diags) == 0 {
		t.Fatalf("want diagnostics, got %v %v", diags, err)
	}
}
