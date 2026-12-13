package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"funny-lexer/internal/ast"
	"funny-lexer/internal/compiler"
	"funny-lexer/internal/ir"
	"funny-lexer/internal/llvm"
	"funny-lexer/internal/smt"
	"funny-lexer/internal/tv"
	"funny-lexer/internal/vc"
)

func usage() {
	fmt.Fprintln(os.Stderr, `usage: funnyc <command> [flags] file.fun [args]

commands:
  check   проверить программу (лексика, синтаксис, семантика)
  ast     напечатать AST
  ir      напечатать IR до и после оптимизаций (-cfg DIR — графы CFG в DOT)
  build   скомпилировать в JVM-байт-код (-o DIR, -class NAME); синоним: compile
  run     скомпилировать и выполнить: funnyc run file.fun func arg...
  llvm    записать LLVM IR в DIR/module.ll (-o DIR); только int, без массивов
  verify  доказать requires/ensures/invariant через wp и Z3 (-overflow, -timeout N, -smt-dir DIR)
  validate  проверить Z3, что оптимизации IR не меняют поведение блоков (-timeout N, -smt-dir DIR)

common flags: -no-opt, -const, -algebra, -dce, -cse, -branch
              (массив в аргументе: "[1,2,3]")

коды возврата: 0 успех; 1 ошибка компиляции или исключение при выполнении;
2 неверный вызов; 4 verify доказал не всё или validate нашёл различие
verify и validate требуют Z3 (переменная окружения Z3 или z3 в PATH)`)
	os.Exit(2)
}

type common struct {
	fs                               *flag.FlagSet
	noOpt                            *bool
	constants, algebra, dce, cse, br *bool
}

func newCommon(name string) *common {
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	return &common{
		fs:        fs,
		noOpt:     fs.Bool("no-opt", false, "отключить все оптимизации"),
		constants: fs.Bool("const", true, "распространение и свёртка констант"),
		algebra:   fs.Bool("algebra", true, "алгебраические упрощения"),
		dce:       fs.Bool("dce", true, "удаление мёртвых временных"),
		cse:       fs.Bool("cse", false, "общие подвыражения внутри базового блока"),
		br:        fs.Bool("branch", true, "свёртка переходов и удаление недостижимого кода"),
	}
}

func (c *common) options(file string) compiler.Options {
	o := compiler.Options{File: file}
	if !*c.noOpt {
		o.Opt = ir.OptOptions{Constants: *c.constants, Algebra: *c.algebra, DCE: *c.dce, CSE: *c.cse, Branches: *c.br}
	}
	return o
}

func readSource(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "funnyc:", err)
		os.Exit(2)
	}
	return string(b)
}

func report(file string, r *compiler.Result) {
	for _, d := range r.Diagnostics {
		fmt.Fprintln(os.Stderr, d.Format(file))
	}
	fmt.Fprintf(os.Stderr, "%d error(s)\n", len(r.Diagnostics))
	os.Exit(1)
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	cmd, args := os.Args[1], os.Args[2:]
	c := newCommon(cmd)
	switch cmd {
	case "check":
		c.fs.Parse(args)
		file := fileArg(c.fs)
		r := compiler.Check(readSource(file), c.options(file))
		if !r.OK() {
			report(file, r)
		}
		fmt.Println("OK")

	case "ast":
		c.fs.Parse(args)
		file := fileArg(c.fs)
		r := compiler.Check(readSource(file), c.options(file))
		if !r.OK() {
			report(file, r)
		}
		fmt.Print(ast.PrintProgram(*r.AST))

	case "ir":
		cfgDir := c.fs.String("cfg", "", "каталог для графов CFG (DOT)")
		c.fs.Parse(args)
		file := fileArg(c.fs)
		r := compiler.BuildIR(readSource(file), c.options(file))
		if !r.OK() {
			report(file, r)
		}
		fmt.Println("=== IR before optimization ===")
		fmt.Print(r.IRBefore.String())
		fmt.Println("=== IR after optimization ===")
		fmt.Print(r.IR.String())
		for i := range r.IR.Functions {
			f := r.IR.Functions[i]
			fmt.Fprintf(os.Stderr, "[%s] instructions %d -> %d\n", f.Name, len(r.IRBefore.Functions[i].Instructions), len(f.Instructions))
			if *cfgDir != "" {
				cfg, err := ir.BuildCFG(f)
				if err != nil {
					fmt.Fprintln(os.Stderr, "funnyc:", err)
					os.Exit(1)
				}
				os.MkdirAll(*cfgDir, 0o755)
				if err := os.WriteFile(filepath.Join(*cfgDir, f.Name+".dot"), []byte(cfg.DOT(f.Name)), 0o644); err != nil {
					fmt.Fprintln(os.Stderr, "funnyc:", err)
					os.Exit(1)
				}
			}
		}

	case "build", "compile":
		out := c.fs.String("o", "build/classes", "выходной каталог")
		class := c.fs.String("class", "", "имя главного класса (по умолчанию из имени файла)")
		c.fs.Parse(args)
		file := fileArg(c.fs)
		o := c.options(file)
		o.ClassName = *class
		r := compiler.Compile(readSource(file), o)
		if !r.OK() {
			report(file, r)
		}
		if err := r.WriteTo(*out); err != nil {
			fmt.Fprintln(os.Stderr, "funnyc:", err)
			os.Exit(1)
		}
		fmt.Printf("%s -> %s/%s.class\nrun: java -cp %s %s <function> [args...]\n", file, *out, r.ClassName, *out, r.ClassName)

	case "run":
		class := c.fs.String("class", "", "имя главного класса")
		c.fs.Parse(args)
		rest := c.fs.Args()
		if len(rest) < 2 {
			usage()
		}
		file := rest[0]
		o := c.options(file)
		o.ClassName = *class
		r := compiler.Compile(readSource(file), o)
		if !r.OK() {
			report(file, r)
		}
		dir, err := os.MkdirTemp("", "funnyc-")
		if err == nil {
			defer os.RemoveAll(dir)
			err = r.WriteTo(dir)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "funnyc:", err)
			os.Exit(1)
		}
		stdout, stderr, code, err := compiler.RunJava(dir, r.ClassName, rest[1:]...)
		if err != nil {
			fmt.Fprintln(os.Stderr, "funnyc:", err)
			os.Exit(1)
		}
		fmt.Print(stdout)
		fmt.Fprint(os.Stderr, stderr)
		os.Exit(code)

	case "llvm":
		out := c.fs.String("o", "build/llvm", "выходной каталог")
		c.fs.Parse(args)
		file := fileArg(c.fs)
		r := compiler.BuildIR(readSource(file), c.options(file))
		if !r.OK() {
			report(file, r)
		}
		text, err := llvm.Generate(r.IR)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: codegen error: %v\n", file, err)
			os.Exit(1)
		}
		target := filepath.Join(*out, "module.ll")
		if err := os.MkdirAll(*out, 0o755); err == nil {
			err = os.WriteFile(target, []byte(text), 0o644)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "funnyc:", err)
			os.Exit(1)
		}
		fmt.Printf("%s -> %s\nсобрать: clang %s -o prog; ./prog <функция> [аргументы]\n", file, target, target)

	case "verify":
		overflow := c.fs.Bool("overflow", false, "дополнительно доказывать отсутствие переполнения int")
		timeout := c.fs.Int("timeout", 10, "секунд на одну цель")
		smtDir := c.fs.String("smt-dir", "", "каталог для SMT-LIB скриптов целей")
		c.fs.Parse(args)
		file := fileArg(c.fs)
		os.Exit(verify(file, vc.Options{Overflow: *overflow, Timeout: *timeout}, *smtDir))

	case "validate":
		timeout := c.fs.Int("timeout", 10, "секунд на один блок")
		smtDir := c.fs.String("smt-dir", "", "каталог для SMT-LIB скриптов блоков")
		c.fs.Parse(args)
		file := fileArg(c.fs)
		os.Exit(validate(file, *timeout, *smtDir))

	default:
		usage()
	}
}

func fileArg(fs *flag.FlagSet) string {
	if fs.NArg() < 1 {
		usage()
	}
	return fs.Arg(0)
}

func z3Missing(err error) {
	if err == smt.ErrMissing {
		fmt.Fprintln(os.Stderr, "funnyc:", err)
		os.Exit(2)
	}
	fmt.Fprintln(os.Stderr, "funnyc:", err)
	os.Exit(1)
}

func writeScript(dir, name, text string) {
	if dir == "" || text == "" {
		return
	}
	path := filepath.Join(dir, name+".smt2")
	if err := os.MkdirAll(dir, 0o755); err == nil {
		err = os.WriteFile(path, []byte(text), 0o644)
	}
}

func verify(file string, opts vc.Options, smtDir string) int {
	res, diags, err := vc.VerifySource(readSource(file), opts)
	if err != nil {
		z3Missing(err)
	}
	if len(diags) > 0 {
		report(file, &compiler.Result{Diagnostics: diags})
	}
	verdict := map[vc.Status]string{vc.Proved: "доказано", vc.Counterexample: "КОНТРПРИМЕР", vc.Unknown: "НЕ ОПРЕДЕЛЕНО"}
	proved := 0
	for i, g := range res.Goals {
		line := fmt.Sprintf("%s: %s (строка %d): %s", g.Function, g.Label, g.Line, verdict[g.Status])
		if len(g.Model) > 0 {
			names := make([]string, 0, len(g.Model))
			for n := range g.Model {
				names = append(names, n)
			}
			sort.Strings(names)
			parts := make([]string, len(names))
			for j, n := range names {
				parts[j] = fmt.Sprintf("%s = %d", n, g.Model[n])
			}
			line += "  [" + strings.Join(parts, ", ") + "]"
		}
		fmt.Println(line)
		if g.Status == vc.Proved {
			proved++
		}
		writeScript(smtDir, fmt.Sprintf("%02d_%s_line%d", i+1, g.Function, g.Line), g.Script)
	}
	for _, sk := range res.Skipped {
		fmt.Printf("%s: не проверяется (%s)\n", sk.Function, sk.Reason)
	}
	fmt.Printf("Доказано %d из %d\n", proved, len(res.Goals))
	fmt.Println("Проверена частичная корректность: завершение циклов не доказывается")
	if proved == len(res.Goals) {
		return 0
	}
	return 4
}

func validate(file string, timeout int, smtDir string) int {
	res, diags, err := tv.ValidateSource(readSource(file), timeout)
	if err != nil {
		z3Missing(err)
	}
	if len(diags) > 0 {
		report(file, &compiler.Result{Diagnostics: diags})
	}
	verdict := map[tv.Status]string{
		tv.Equivalent: "эквивалентны (unsat)", tv.Different: "РАЗЛИЧАЮТСЯ (sat)",
		tv.Unknown: "НЕ ОПРЕДЕЛЕНО", tv.Unsupported: "не проверяется (массивы или вызовы)",
	}
	checked, good := 0, 0
	for i, r := range res {
		line := fmt.Sprintf("%s блок %d %s: %s", r.Function, r.Block, r.Pass, verdict[r.Status])
		if len(r.Model) > 0 {
			names := make([]string, 0, len(r.Model))
			for n := range r.Model {
				names = append(names, n)
			}
			sort.Strings(names)
			parts := make([]string, len(names))
			for j, n := range names {
				parts[j] = fmt.Sprintf("%s = %d", n, r.Model[n])
			}
			line += "  [" + strings.Join(parts, ", ") + "]"
		}
		fmt.Println(line)
		if r.Status != tv.Unsupported {
			checked++
		}
		if r.Status == tv.Equivalent {
			good++
		}
		writeScript(smtDir, fmt.Sprintf("%02d_%s_%d_%s", i+1, r.Function, r.Block, r.Pass), r.Script)
	}
	fmt.Printf("Эквивалентны %d из %d проверенных; не проверялось %d\n", good, checked, len(res)-checked)
	if good == checked {
		return 0
	}
	return 4
}
