package ir

import (
	"strings"
	"testing"
)

func optimize(f Function, o OptOptions) []Instr {
	p := &Program{Functions: []Function{f}}
	Optimize(p, o)
	return p.Functions[0].Instructions
}

func TestFoldingUses32BitArithmetic(t *testing.T) {
	f := Function{Name: "f", Instructions: []Instr{
		{Op: OpConst, Dest: "%t1", Arg1: "2147483647"},
		{Op: OpConst, Dest: "%t2", Arg1: "1"},
		{Op: OpBin, Dest: "%t3", Arg1: "%t1", Arg2: "%t2", Operator: "+"},
		{Op: OpMove, Dest: "r", Arg1: "%t3"},
		{Op: OpReturn, Args: []string{"r"}},
	}}
	out := optimize(f, DefaultOptOptions())
	if out[0].Op != OpMove || out[0].Dest != "r" || out[0].Arg1 != "-2147483648" {
		t.Fatalf("want r = -2147483648 (int32 wraparound), got %v", out)
	}
}

func TestMinIntDividedByMinusOneFoldsLikeJVM(t *testing.T) {
	f := Function{Name: "f", Instructions: []Instr{
		{Op: OpBin, Dest: "%t1", Arg1: "-2147483648", Arg2: "-1", Operator: "/"},
		{Op: OpMove, Dest: "r", Arg1: "%t1"},
		{Op: OpReturn, Args: []string{"r"}},
	}}
	out := optimize(f, DefaultOptOptions())
	if out[0].Arg1 != "-2147483648" {
		t.Fatalf("got %v", out)
	}
}

func TestDivisionByZeroIsNotFoldedNorRemoved(t *testing.T) {
	f := Function{Name: "f", Instructions: []Instr{
		{Op: OpBin, Dest: "%t1", Arg1: "1", Arg2: "0", Operator: "/"},
		{Op: OpMove, Dest: "r", Arg1: "0"},
		{Op: OpReturn, Args: []string{"r"}},
	}}
	out := optimize(f, DefaultOptOptions())
	if out[0].Op != OpBin || out[0].Operator != "/" {
		t.Fatalf("division by zero must stay (it throws at run time): %v", out)
	}
}

func TestConstantBranchIsFoldedAndDeadCodeRemoved(t *testing.T) {
	f := Function{Name: "f", Instructions: []Instr{
		{Op: OpConst, Dest: "%t1", Arg1: "0"},
		{Op: OpBranch, Arg1: "%t1", Target: "L1"},
		{Op: OpMove, Dest: "r", Arg1: "1"},
		{Op: OpJump, Target: "L2"},
		{Op: OpLabel, Target: "L1"},
		{Op: OpMove, Dest: "r", Arg1: "2"},
		{Op: OpLabel, Target: "L2"},
		{Op: OpReturn, Args: []string{"r"}},
	}}
	out := optimize(f, DefaultOptOptions())
	if len(out) != 2 || out[0].Dest != "r" || out[0].Arg1 != "1" || out[1].Op != OpReturn {
		t.Fatalf("want [r = 1; return], got %v", out)
	}
}

func TestInfiniteLoopKeepsTerminator(t *testing.T) {
	f := Function{Name: "f", Instructions: []Instr{
		{Op: OpLabel, Target: "L1"},
		{Op: OpJump, Target: "L1"},
		{Op: OpReturn},
	}}
	out := optimize(f, DefaultOptOptions())
	if len(out) != 2 || out[1].Op != OpJump {
		t.Fatalf("got %v", out)
	}
}

func TestStoreRedefinesArrayVariable(t *testing.T) {
	// b = a; a[0] = 5; r = b[0]  — копия b не должна подменяться новым a
	f := Function{Name: "f", Instructions: []Instr{
		{Op: OpMove, Dest: "b", Arg1: "a"},
		{Op: OpStore, Dest: "v", Arg1: "a", Arg2: "0"},
		{Op: OpLoad, Dest: "%t1", Arg1: "b", Arg2: "0"},
		{Op: OpMove, Dest: "r", Arg1: "%t1"},
		{Op: OpReturn, Args: []string{"r"}},
	}}
	for _, in := range optimize(f, OptOptions{Constants: true, Algebra: true, DCE: true, CSE: true}) {
		if in.Op == OpLoad && in.Arg1 != "b" {
			t.Fatalf("b[0] was rewritten to read the updated array: %v", in)
		}
	}
}

func TestStoreArrayOperandIsNotCopyPropagated(t *testing.T) {
	f := Function{Name: "f", Instructions: []Instr{
		{Op: OpMove, Dest: "b", Arg1: "a"},
		{Op: OpStore, Dest: "v", Arg1: "b", Arg2: "0"}, // b = b.with(0, v), а не a
		{Op: OpReturn, Args: []string{"b"}},
	}}
	for _, in := range optimize(f, DefaultOptOptions()) {
		if in.Op == OpStore && in.Arg1 != "b" {
			t.Fatalf("store target was replaced: %v", in)
		}
	}
}

func TestOptimizationsAreOptional(t *testing.T) {
	f := Function{Name: "f", Instructions: []Instr{
		{Op: OpConst, Dest: "%t1", Arg1: "2"},
		{Op: OpBin, Dest: "%t2", Arg1: "%t1", Arg2: "3", Operator: "+"},
		{Op: OpMove, Dest: "r", Arg1: "%t2"},
		{Op: OpReturn, Args: []string{"r"}},
	}}
	if out := optimize(f, OptOptions{}); len(out) != 4 {
		t.Fatalf("no-opt must keep code unchanged: %v", out)
	}
}

func TestShortCircuitConditionsBecomeJumps(t *testing.T) {
	// if (a < b and c < d) r = 1;  — два независимых условных перехода, без and/or в IR
	p := parseAndGenerate(t, "f(a: int, b: int, c: int, d: int)\nreturns r: int\n{\n if (a < b and c < d) { r = 1; }\n}\n")
	text := p.String()
	if strings.Count(text, "if ") != 2 || strings.Contains(text, " and ") {
		t.Fatalf("expected two branches and no 'and' operator:\n%s", text)
	}
}

func TestLengthBuiltinBecomesLengthOp(t *testing.T) {
	p := parseAndGenerate(t, "f(a: int[])\nreturns r: int\n{\n r = length(a);\n}\n")
	if !strings.Contains(p.String(), "= length a") {
		t.Fatalf("no length op:\n%s", p)
	}
}

func TestCFGConstructionAfterSimplification(t *testing.T) {
	p := parseAndGenerate(t, "f(n: int)\nreturns r: int\n{\n while (n > 0) { r = r + 1; }\n}\n")
	Optimize(p, DefaultOptOptions())
	cfg, err := BuildCFG(p.Functions[0])
	if err != nil {
		t.Fatal(err)
	}
	back := false
	for id, b := range cfg.Blocks {
		for _, s := range b.Succ {
			if s <= id {
				back = true
			}
		}
	}
	if !back {
		t.Fatal("loop must produce a back edge in the CFG")
	}
}
