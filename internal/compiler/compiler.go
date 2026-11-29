// собирает все этапы в один конвейер:
//
// исходный текст -> лексер (DFA) -> парсер -> AST -> семантический анализ
// -> IR (TAC) -> оптимизации (CFG) -> JVM-байт-код (.class)
//
// Каждая ошибка сообщается как Diagnostic с позицией строка:столбец и названием этапа
package compiler

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"unicode"

	"funny-lexer/internal/ast"
	"funny-lexer/internal/codegen"
	"funny-lexer/internal/dfa"
	"funny-lexer/internal/ir"
	"funny-lexer/internal/jvmrt"
	"funny-lexer/internal/parser"
	"funny-lexer/internal/runner"
	"funny-lexer/internal/semantic"
	"funny-lexer/internal/spec"
)

// этап конвейера, на котором найдена ошибка
type Stage string

const (
	StageLexer    Stage = "lexical"
	StageParser   Stage = "syntax"
	StageSemantic Stage = "semantic"
	StageIR       Stage = "ir"
	StageCodegen  Stage = "codegen"
)

// сообщение об ошибке с позицией (Line == 0 — позиция неизвестна)
type Diagnostic struct {
	Stage   Stage
	Line    int
	Column  int
	Message string
}

func (d Diagnostic) Format(file string) string {
	if file == "" {
		file = "<input>"
	}
	if d.Line > 0 {
		return fmt.Sprintf("%s:%d:%d: %s error: %s", file, d.Line, d.Column, d.Stage, d.Message)
	}
	return fmt.Sprintf("%s: %s error: %s", file, d.Stage, d.Message)
}

// параметры компиляции
type Options struct {
	ClassName string        // имя главного класса; пусто — вычисляется из File
	File      string        // имя файла (для сообщений и имени класса)
	Opt       ir.OptOptions // включённые оптимизации
}

// оптимизации включены
func DefaultOptions() Options { return Options{Opt: ir.DefaultOptOptions()} }

// результаты всех этапов; поля после первого неуспешного этапа остаются nil
type Result struct {
	Tokens      []runner.Token
	AST         *ast.Program
	Semantic    *semantic.Result
	IRBefore    *ir.Program // IR до оптимизаций
	IR          *ir.Program // IR после оптимизаций
	ClassName   string
	Class       []byte
	Diagnostics []Diagnostic
}

// компиляция завершилась без ошибок
func (r *Result) OK() bool { return len(r.Diagnostics) == 0 }

var (
	dfaOnce sync.Once
	theDFA  *dfa.DFA
)

// строит (один раз) минимизированный ДКА лексера Funny
func lexerDFA() *dfa.DFA {
	dfaOnce.Do(func() {
		alphabet := spec.GetASCIIAlphabet()
		theDFA = dfa.Minimize(dfa.Build(spec.BuildFunnyNFA(), alphabet), alphabet)
	})
	return theDFA
}

// запускает лексер
func Tokenize(src string) []runner.Token { return runner.NewLexer(lexerDFA()).Tokenize(src) }

// выводит допустимое имя JVM-класса из имени файла: "abs-count.fun" -> "AbsCount"
func ClassNameFor(file string) string {
	base := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	var b strings.Builder
	up := true
	for _, r := range base {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			if up {
				r = unicode.ToUpper(r)
				up = false
			}
			b.WriteRune(r)
		} else {
			up = true
		}
	}
	name := b.String()
	if name == "" || unicode.IsDigit(rune(name[0])) {
		name = "Program" + name
	}
	return name
}

func validClassName(n string) bool {
	if n == "" {
		return false
	}
	for i, r := range n {
		ok := r == '_' || r == '$' || (r < 128 && unicode.IsLetter(r)) || (i > 0 && r < 128 && unicode.IsDigit(r))
		if !ok {
			return false
		}
	}
	return true
}

// выполняет только фронтенд: лексер, парсер, семантический анализ
func Check(src string, opts Options) *Result {
	r := &Result{}
	r.Tokens = Tokenize(src)

	for _, t := range r.Tokens {
		if t.Type == "ERROR" {
			r.Diagnostics = append(r.Diagnostics, Diagnostic{StageLexer, t.Position.Line, t.Position.Column,
				fmt.Sprintf("unexpected character %q", t.Value)})
		}
	}
	if len(r.Diagnostics) > 0 {
		return r
	}

	p := parser.New(r.Tokens)
	prog := p.Parse()
	for _, e := range p.Errors() {
		r.Diagnostics = append(r.Diagnostics, Diagnostic{StageParser, e.Position.Line, e.Position.Column, e.Message})
	}
	if len(r.Diagnostics) > 0 {
		return r
	}
	r.AST = &prog

	r.Semantic = semantic.Analyze(r.AST)
	for _, e := range r.Semantic.Errors {
		r.Diagnostics = append(r.Diagnostics, Diagnostic{StageSemantic, e.Line, e.Column, e.Message})
	}
	return r
}

// выполняет фронтенд и строит IR (до и после оптимизаций)
func BuildIR(src string, opts Options) *Result {
	r := Check(src, opts)
	if !r.OK() {
		return r
	}
	vars := map[string]map[string]string{}
	for fn, m := range r.Semantic.FunctionVars {
		vars[fn] = map[string]string{}
		for name, t := range m {
			vars[fn][name] = string(t)
		}
	}
	prog, err := ir.GenerateWithTypes(r.AST, vars)
	if err != nil {
		r.Diagnostics = append(r.Diagnostics, Diagnostic{Stage: StageIR, Message: err.Error()})
		return r
	}
	r.IRBefore = prog.Clone()
	ir.Optimize(prog, opts.Opt)
	r.IR = prog
	return r
}

// полный конвейер до class-файла
func Compile(src string, opts Options) *Result {
	r := BuildIR(src, opts)
	if !r.OK() {
		return r
	}
	name := opts.ClassName
	if name == "" {
		name = ClassNameFor(opts.File)
	}
	if !validClassName(name) {
		r.Diagnostics = append(r.Diagnostics, Diagnostic{Stage: StageCodegen, Message: fmt.Sprintf("invalid class name %q", name)})
		return r
	}
	r.ClassName = name
	class, err := codegen.Generate(r.IR, name)
	if err != nil {
		r.Diagnostics = append(r.Diagnostics, Diagnostic{Stage: StageCodegen, Message: err.Error()})
		return r
	}
	r.Class = class
	return r
}

// записывает <Class>.class и файлы рантайма (funny/rt/*.class) в каталог dir
func (r *Result) WriteTo(dir string) error {
	if r.Class == nil {
		return fmt.Errorf("nothing to write: compilation failed")
	}
	files, err := jvmrt.Files()
	if err != nil {
		return err
	}
	files[r.ClassName+".class"] = r.Class
	for rel, data := range files {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func RunJava(dir, class string, args ...string) (stdout, stderr string, exit int, err error) {
	java, err := exec.LookPath("java")
	if err != nil {
		return "", "", -1, fmt.Errorf("java not found in PATH: %w", err)
	}
	cmd := exec.Command(java, append([]string{"-cp", dir, class}, args...)...)
	var out, errb strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errb
	runErr := cmd.Run()
	exit = 0
	if runErr != nil {
		if ee, ok := runErr.(*exec.ExitError); ok {
			exit = ee.ExitCode()
		} else {
			return out.String(), errb.String(), -1, runErr
		}
	}
	return out.String(), filterJVMNoise(errb.String()), exit, nil
}

func filterJVMNoise(s string) string {
	var keep []string
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(line, "Picked up ") {
			continue
		}
		keep = append(keep, line)
	}
	return strings.Join(keep, "\n")
}
