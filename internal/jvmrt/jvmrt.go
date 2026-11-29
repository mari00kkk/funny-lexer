// содержит рантайм-классы, необходимые скомпилированной программе Funny:
// funny/rt/ImmutableIntArray (JVM-тип для int[]) и funny/rt/Runner (запуск функций из CLI).
//
// Исходники лежат в java/, откомпилированные классы (javac --release 8) — в classes/ и
// встраиваются в бинарник, поэтому для сборки программ JDK не нужен. Пересборка: go generate.
package jvmrt

//go:generate sh -c "rm -rf classes && mkdir -p classes && javac --release 8 -d classes java/funny/rt/*.java"

import (
	"embed"
	"io/fs"
	"sort"
)

//go:embed classes
var classes embed.FS

// Внутренние имена классов рантайма.
const (
	ArrayClass  = "funny/rt/ImmutableIntArray"
	RunnerClass = "funny/rt/Runner"
)

// Files возвращает class-файлы рантайма: относительный путь -> содержимое
func Files() (map[string][]byte, error) {
	out := map[string][]byte{}
	err := fs.WalkDir(classes, "classes", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := classes.ReadFile(path)
		if err != nil {
			return err
		}
		out[path[len("classes/"):]] = b
		return nil
	})
	return out, err
}

// Paths возвращает отсортированные пути файлов рантайма
func Paths() []string {
	m, _ := Files()
	var ps []string
	for p := range m {
		ps = append(ps, p)
	}
	sort.Strings(ps)
	return ps
}
