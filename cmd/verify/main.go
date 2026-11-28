package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

func main() {
	bin := flag.String("nusmv", "NuSMV", "путь к исполняемому файлу NuSMV")
	model := flag.String("model", "", "проверить только указанную SMV-модель")
	outDir := flag.String("out", "build/hw5", "каталог для логов NuSMV")
	flag.Parse()

	models := []string{"verification/request_response.smv"}
	if *model != "" {
		models = []string{*model}
	}
	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		fatal(err)
	}

	failed := false
	for _, path := range models {
		name := filepath.Base(path)
		logPath := filepath.Join(*outDir, name+".log")
		cmd := exec.Command(*bin, path)
		output, err := cmd.CombinedOutput()
		if writeErr := os.WriteFile(logPath, output, 0o644); writeErr != nil {
			fatal(writeErr)
		}
		fmt.Println()
		fmt.Print(string(output))
		if err != nil {
			fmt.Fprintf(os.Stderr, "NuSMV завершился с ошибкой для %s: %v\n", path, err)
			failed = true
		} else {
			fmt.Printf("Лог сохранён: %s\n", logPath)
		}
	}
	if failed {
		os.Exit(1)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "verify:", err)
	os.Exit(1)
}
