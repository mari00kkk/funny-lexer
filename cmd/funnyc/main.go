// компилятор языка Funny в JVM-байт-код
//
//	funnyc check file.fun                 лексер + парсер + семантика
//	funnyc ir    [флаги] file.fun         печать IR (до/после оптимизаций), CFG
//	funnyc build [флаги] file.fun         компиляция в каталог с .class
//	funnyc run   [флаги] file.fun func args...   компиляция и запуск функции на JVM
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"funny-lexer/internal/ast"
	"funny-lexer/internal/compiler"
	"funny-lexer/internal/ir"
)

func usage() {
	fmt.Fprintln(os.Stderr, `usage: funnyc <command> [flags] file.fun [args]

commands:
  check   проверить программу (лексика, синтаксис, семантика)
  ast     напечатать AST
  ir      напечатать IR до и после оптимизаций (-cfg DIR — графы CFG в DOT)
  build   скомпилировать в JVM-байт-код (-o DIR, -class NAME)
  run     скомпилировать и выполнить: funnyc run file.fun func arg...

common flags: -no-opt, -const, -algebra, -dce, -cse, -branch
              (массив в аргументе: "[1,2,3]")`)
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

	case "build":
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
