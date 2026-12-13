package tv_test

import (
	"os"
	"path/filepath"
	"testing"

	"funny-lexer/internal/ir"
	"funny-lexer/internal/smt"
	"funny-lexer/internal/tv"
)

func need(t *testing.T) {
	t.Helper()
	if !smt.Available() {
		t.Skip("z3 не найден: проверки трансляции пропущены")
	}
}

func bin(op, dst, a, b string) ir.Instr {
	return ir.Instr{Op: ir.OpBin, Operator: op, Dest: dst, Arg1: a, Arg2: b}
}
func mov(dst, a string) ir.Instr { return ir.Instr{Op: ir.OpMove, Dest: dst, Arg1: a} }
func cst(dst, a string) ir.Instr { return ir.Instr{Op: ir.OpConst, Dest: dst, Arg1: a} }

func TestEquivalentBlocks(t *testing.T) {
	need(t)
	before := []ir.Instr{cst("%t1", "2"), cst("%t2", "3"), bin("+", "%t3", "%t1", "%t2"), mov("x", "%t3")}
	after := []ir.Instr{cst("x", "5")}
	if r := tv.CheckPair(before, after, 10); r.Status != tv.Equivalent {
		t.Fatalf("2+3 and 5: %+v", r)
	}
	// 32-битное завёртывание: MaxInt32 + 1 == MinInt32
	if r := tv.CheckPair([]ir.Instr{cst("%t1", "2147483647"), bin("+", "x", "%t1", "1")},
		[]ir.Instr{cst("x", "-2147483648")}, 10); r.Status != tv.Equivalent {
		t.Fatalf("wrap: %+v", r)
	}
}

func TestWrongTransformationsAreCaught(t *testing.T) {
	need(t)
	// x + 0 -> x + 1
	r := tv.CheckPair([]ir.Instr{bin("+", "y", "x", "0")}, []ir.Instr{bin("+", "y", "x", "1")}, 10)
	if r.Status != tv.Different {
		t.Fatalf("want different: %+v", r)
	}
	// удаление «мёртвого» деления меняет поведение: при b = 0 исключение пропадает
	r = tv.CheckPair([]ir.Instr{bin("/", "%t1", "a", "b")}, nil, 10)
	if r.Status != tv.Different || r.Model["b"] != 0 {
		t.Fatalf("want different with b=0: %+v", r)
	}
	// другая ветка перехода
	br := func(op string) []ir.Instr {
		return []ir.Instr{bin(op, "%t1", "a", "b"), {Op: ir.OpBranch, Arg1: "%t1", Target: "L1"}}
	}
	if r := tv.CheckPair(br("<"), br("<="), 10); r.Status != tv.Different {
		t.Fatalf("< vs <=: %+v", r)
	}
	if r := tv.CheckPair(br("<"), br("<"), 10); r.Status != tv.Equivalent {
		t.Fatalf("same branch: %+v", r)
	}
}

func TestArraysAndCallsAreUnsupported(t *testing.T) {
	blk := []ir.Instr{{Op: ir.OpLoad, Dest: "%t1", Arg1: "a", Arg2: "i"}}
	if r := tv.CheckPair(blk, blk, 10); r.Status != tv.Unsupported {
		t.Fatalf("%+v", r)
	}
}

func TestEveryOptimizerPassIsValidOnExamples(t *testing.T) {
	need(t)
	for _, file := range []string{"t1/arith.fun", "t1/overflow.fun", "t1/recursion.fun", "hw6/hoare.fun", "final/scalar.fun"} {
		src, err := os.ReadFile(filepath.Join("..", "..", "examples", file))
		if err != nil {
			t.Fatal(err)
		}
		results, diags, err := tv.ValidateSource(string(src), 10)
		if err != nil || len(diags) > 0 {
			t.Fatalf("%s: %v %v", file, err, diags)
		}
		for _, r := range results {
			if r.Status != tv.Equivalent && r.Status != tv.Unsupported {
				t.Errorf("%s: %s block %d pass %s: %s %v", file, r.Function, r.Block, r.Pass, r.Status, r.Model)
			}
		}
	}
}

func TestValidateFindsRealChanges(t *testing.T) {
	need(t)
	results, _, err := tv.ValidateSource(`
fold()
returns r: int
{
    r = (2 + 3) * 4 - 1;
}`, 10)
	if err != nil || len(results) == 0 {
		t.Fatalf("no checked changes: %v %v", results, err)
	}
	if results[0].Pass != "const-prop" || results[0].Status != tv.Equivalent {
		t.Errorf("%+v", results[0])
	}
}
