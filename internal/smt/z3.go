package smt

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// ErrMissing — Z3 не найден (переменная окружения Z3 или z3 в PATH).
var ErrMissing = errors.New("Z3 не найден: задайте переменную окружения Z3 или добавьте z3 в PATH")

type Status string

const (
	Unsat   Status = "unsat"
	Sat     Status = "sat"
	Unknown Status = "unknown"
)

func Binary() (string, error) {
	if p := os.Getenv("Z3"); p != "" {
		return p, nil
	}
	p, err := exec.LookPath("z3")
	if err != nil {
		return "", ErrMissing
	}
	return p, nil
}

// Available сообщает, можно ли запускать Z3 (для пропуска тестов).
func Available() bool { _, err := Binary(); return err == nil }

// Run отдаёт скрипт Z3 через stdin и возвращает его stdout.
func Run(script string, timeoutSec int) (string, error) {
	bin, err := Binary()
	if err != nil {
		return "", err
	}
	if timeoutSec <= 0 {
		timeoutSec = 10
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutSec+5)*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "-in", "-smt2", "-t:"+strconv.Itoa(timeoutSec*1000))
	cmd.Stdin = strings.NewReader(script)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return "unknown", nil
	}
	if err != nil {
		if _, ok := err.(*exec.ExitError); !ok {
			return "", fmt.Errorf("z3: %w", err)
		}
	}
	return string(out), nil
}

// Check запускает скрипт с (check-sat) и, если нужно, (get-value ...).
// Возвращает статус и значения для vars (только при sat).
func Check(script string, vars []string, timeoutSec int) (Status, map[string]Term, error) {
	full := script + "(check-sat)\n"
	if len(vars) > 0 {
		full += "(get-value (" + strings.Join(vars, " ") + "))\n"
	}
	out, err := Run(full, timeoutSec)
	if err != nil {
		return Unknown, nil, err
	}
	first := strings.TrimSpace(strings.SplitN(strings.TrimSpace(out), "\n", 2)[0])
	switch first {
	case "unsat":
		return Unsat, nil, nil
	case "sat":
		model := map[string]Term{}
		rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(out), "sat"))
		if ts, err := Parse(rest); err == nil && len(ts) == 1 {
			for _, pair := range ts[0].List {
				if len(pair.List) == 2 {
					model[pair.List[0].Atom] = pair.List[1]
				}
			}
		}
		return Sat, model, nil
	}
	return Unknown, nil, nil
}

// ModelInt переводит значение модели в int64: «5», «(- 5)», «#x0000000a».
func ModelInt(t Term) (int64, bool) {
	if t.IsAtom() {
		if strings.HasPrefix(t.Atom, "#x") {
			n, err := strconv.ParseUint(t.Atom[2:], 16, 64)
			if err != nil {
				return 0, false
			}
			bits := uint(4 * (len(t.Atom) - 2))
			if bits == 32 {
				return int64(int32(uint32(n))), true
			}
			return int64(n), true
		}
		n, err := strconv.ParseInt(t.Atom, 10, 64)
		return n, err == nil
	}
	if len(t.List) == 2 && t.List[0].Atom == "-" {
		n, ok := ModelInt(t.List[1])
		return -n, ok
	}
	return 0, false
}
