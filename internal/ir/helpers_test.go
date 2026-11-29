package ir

import (
	"sync"
	"testing"

	"funny-lexer/internal/ast"
	"funny-lexer/internal/dfa"
	"funny-lexer/internal/parser"
	"funny-lexer/internal/runner"
	"funny-lexer/internal/spec"
)

var (
	dfaOnce sync.Once
	testDFA *dfa.DFA
)

func parseAndGenerate(t *testing.T, src string) *Program {
	t.Helper()
	dfaOnce.Do(func() {
		alphabet := spec.GetASCIIAlphabet()
		testDFA = dfa.Minimize(dfa.Build(spec.BuildFunnyNFA(), alphabet), alphabet)
	})
	d := testDFA
	p := parser.New(runner.NewLexer(d).Tokenize(src))
	prog := p.Parse()
	if len(p.Errors()) > 0 {
		t.Fatalf("parse errors: %v", p.Errors())
	}
	var _ ast.Program = prog
	out, err := Generate(&prog)
	if err != nil {
		t.Fatal(err)
	}
	return out
}
