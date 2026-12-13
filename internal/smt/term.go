// Package smt — минимальный слой над SMT-LIB: S-выражения, подстановка,
// разбор ответов и запуск Z3. Им пользуются генератор условий корректности
// (internal/vc) и проверка трансляции оптимизаций (internal/tv).
package smt

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Term — атом (List == nil) или список.
type Term struct {
	Atom string
	List []Term
}

func A(s string) Term               { return Term{Atom: s} }
func L(xs ...Term) Term             { return Term{List: append([]Term{}, xs...)} }
func Op(op string, xs ...Term) Term { return L(append([]Term{A(op)}, xs...)...) }

func (t Term) IsAtom() bool { return t.List == nil }

// Int — целочисленная константа Int (отрицательные как (- n)).
func Int(n int64) Term {
	if n < 0 {
		return Op("-", A(strconv.FormatUint(uint64(-n), 10)))
	}
	return A(strconv.FormatInt(n, 10))
}

var (
	True  = A("true")
	False = A("false")
)

func Not(t Term) Term { return Op("not", t) }

func And(xs ...Term) Term {
	var keep []Term
	for _, x := range xs {
		if x.Atom == "true" && x.IsAtom() {
			continue
		}
		keep = append(keep, x)
	}
	switch len(keep) {
	case 0:
		return True
	case 1:
		return keep[0]
	}
	return Op("and", keep...)
}

func Or(xs ...Term) Term {
	var keep []Term
	for _, x := range xs {
		if x.Atom == "false" && x.IsAtom() {
			continue
		}
		keep = append(keep, x)
	}
	switch len(keep) {
	case 0:
		return False
	case 1:
		return keep[0]
	}
	return Op("or", keep...)
}

func Implies(a, b Term) Term {
	if a.IsAtom() && a.Atom == "true" {
		return b
	}
	return Op("=>", a, b)
}

func (t Term) String() string {
	if t.IsAtom() {
		return t.Atom
	}
	parts := make([]string, len(t.List))
	for i, x := range t.List {
		parts[i] = x.String()
	}
	return "(" + strings.Join(parts, " ") + ")"
}

func isBinder(t Term) bool {
	return len(t.List) == 3 && t.List[0].IsAtom() && (t.List[0].Atom == "forall" || t.List[0].Atom == "exists")
}

func binderNames(t Term) []string {
	var names []string
	for _, b := range t.List[1].List {
		if len(b.List) > 0 {
			names = append(names, b.List[0].Atom)
		}
	}
	return names
}

// Subst подставляет термы вместо атомов; связанные кванторами имена не трогает.
// Имена связанных переменных уникальны (их выдаёт vc), поэтому захвата нет.
func Subst(t Term, m map[string]Term) Term {
	if t.IsAtom() {
		if r, ok := m[t.Atom]; ok {
			return r
		}
		return t
	}
	inner := m
	if isBinder(t) {
		inner = map[string]Term{}
		for k, v := range m {
			inner[k] = v
		}
		for _, n := range binderNames(t) {
			delete(inner, n)
		}
		return L(t.List[0], t.List[1], Subst(t.List[2], inner))
	}
	out := make([]Term, len(t.List))
	for i, x := range t.List {
		out[i] = Subst(x, inner)
	}
	return Term{List: out}
}

// FreeAtoms — атомы, начинающиеся с '|' (имена переменных), не связанные кванторами.
func FreeAtoms(t Term) []string {
	seen := map[string]bool{}
	var walk func(Term, map[string]bool)
	walk = func(t Term, bound map[string]bool) {
		if t.IsAtom() {
			if strings.HasPrefix(t.Atom, "|") && !bound[t.Atom] {
				seen[t.Atom] = true
			}
			return
		}
		if isBinder(t) {
			nb := map[string]bool{}
			for k := range bound {
				nb[k] = true
			}
			for _, n := range binderNames(t) {
				nb[n] = true
			}
			walk(t.List[2], nb)
			return
		}
		for _, x := range t.List {
			walk(x, bound)
		}
	}
	walk(t, map[string]bool{})
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Parse разбирает последовательность S-выражений.
func Parse(s string) ([]Term, error) {
	var toks []string
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			i++
		case c == ';':
			for i < len(s) && s[i] != '\n' {
				i++
			}
		case c == '(' || c == ')':
			toks = append(toks, string(c))
			i++
		case c == '|':
			j := strings.IndexByte(s[i+1:], '|')
			if j < 0 {
				return nil, fmt.Errorf("unterminated |")
			}
			toks = append(toks, s[i:i+j+2])
			i += j + 2
		default:
			j := i
			for j < len(s) && !strings.ContainsRune(" \t\r\n()", rune(s[j])) {
				j++
			}
			toks = append(toks, s[i:j])
			i = j
		}
	}
	var out []Term
	pos := 0
	var read func() (Term, error)
	read = func() (Term, error) {
		if pos >= len(toks) {
			return Term{}, fmt.Errorf("unexpected end")
		}
		tok := toks[pos]
		pos++
		switch tok {
		case "(":
			l := Term{List: []Term{}}
			for pos < len(toks) && toks[pos] != ")" {
				x, err := read()
				if err != nil {
					return Term{}, err
				}
				l.List = append(l.List, x)
			}
			if pos >= len(toks) {
				return Term{}, fmt.Errorf("missing )")
			}
			pos++
			return l, nil
		case ")":
			return Term{}, fmt.Errorf("unexpected )")
		}
		return A(tok), nil
	}
	for pos < len(toks) {
		x, err := read()
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, nil
}
