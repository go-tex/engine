// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// bstKey runs a .bst whose presort function leaves its result in sort.key$ and
// returns the first entry's key; ok is false when the interpreter gave up.
func bstKey(body, extra string) (key string, ok bool) {
	src := "ENTRY { author }{}{}\n" + extra + "FUNCTION {presort} { " + body + " 'sort.key$ := }\nREAD ITERATE {presort}\n"
	m := &bstMachine{src: src, syms: map[string]*bstSym{}}
	for _, b := range bstBuiltins {
		m.syms[b] = &bstSym{kind: symBuiltin, name: b}
	}
	for i, be := range fuzzEntries() {
		m.ents = append(m.ents, bstEnt{be: be, idx: i})
	}
	defer func() {
		if r := recover(); r != nil {
			key, ok = "", false
		}
	}()
	m.run()
	return m.ents[0].strs[0], true
}

// TestBstMachineEdges pins the interpreter's answers on malformed programs:
// bibtex.web gives a popped empty stack the "empty" type (execute_fn, 7691) and
// ignores an operand of the wrong type, so none of these may stop the run.
func TestBstMachineEdges(t *testing.T) {
	for _, c := range []struct{ name, body, extra, want string }{
		{"pop on an empty stack", `pop$ "x"`, "", "x"},
		{"assign to a non-symbol", `"a" #5 := "x"`, "", "x"},
		{"if$ with plain operands", `#1 "a" "b" if$ "x"`, "", "x"},
		{"while$ with plain operands", `"a" "b" while$ "x"`, "", "x"},
		{"while$ stops on zero", `#3 'n := { n #0 > } { n #1 - 'n := } while$ "x"`, "INTEGERS { n }\n", "x"},
		{"greater, true", `#2 #1 > { "yes" } { "no" } if$`, "", "yes"},
		{"greater, false", `#1 #2 > { "yes" } { "no" } if$`, "", "no"},
		{"less, true", `#1 #2 < { "yes" } { "no" } if$`, "", "yes"},
		{"equal ints", `#2 #2 = { "yes" } { "no" } if$`, "", "yes"},
		{"unequal ints", `#2 #3 = { "yes" } { "no" } if$`, "", "no"},
		{"int.to.str of zero", `#0 int.to.str$`, "", "0"},
		{"int.to.str of a negative", `#0 #12 - int.to.str$`, "", "-12"},
	} {
		got, ok := bstKey(c.body, c.extra)
		if !ok || got != c.want {
			t.Errorf("%s: got %q ok=%v, want %q", c.name, got, ok, c.want)
		}
	}
}

// TestBstDuplicateOfEmptyDoesNotGrow: duplicate$ of the empty value leaves one
// empty value, so a long run of them stays inside the stack bound.
func TestBstDuplicateOfEmptyDoesNotGrow(t *testing.T) {
	body := strings.Repeat("duplicate$ ", bstMaxStack+10) + `pop$ "x"`
	if got, ok := bstKey(body, ""); !ok || got != "x" {
		t.Fatalf("got %q ok=%v, want x", got, ok)
	}
}

func TestBstHelpers(t *testing.T) {
	str := func(got, want string, what string) {
		t.Helper()
		if got != want {
			t.Errorf("%s = %q, want %q", what, got, want)
		}
	}
	str(clipStr("abcdef", 3), "abc", "clipStr over")
	str(clipStr("ab", 3), "ab", "clipStr under")
	str(clipStr("abc", 3), "abc", "clipStr equal")
	str(bstItoa(0), "0", "bstItoa(0)")
	str(bstItoa(-7), "-7", "bstItoa(-7)")
	str(bstItoa(1205), "1205", "bstItoa(1205)")
	str(bstAddPeriod(""), "", "addPeriod empty")
	str(bstAddPeriod("}}"), "}}", "addPeriod braces only")
	str(bstAddPeriod("a}"), "a.}", "addPeriod brace")
	str(bstAddPeriod("a."), "a.", "addPeriod dot")
	str(bstChangeCase("ABC", "ll"), "ABC", "change.case long spec")
	str(bstChangeCase("ABC", ""), "ABC", "change.case empty spec")
	str(bstChangeCase("ABC", "x"), "ABC", "change.case unknown mode")
	str(bstChangeCase("ABC", "L"), "abc", "change.case upper-case L")
	str(bstChangeCase("abc", "u"), "ABC", "change.case u")
	str(bstChangeCase("HELLO WORLD: THE END", "t"), "Hello world: The end", "change.case t")
	str(bstSubstring("abcdef", 0, 2), "", "substring start 0")
	str(bstSubstring("abcdef", 2, 0), "", "substring n 0")
	str(bstSubstring("abcdef", 2, -1), "", "substring n negative")
	str(bstSubstring("abc", 5, 1), "", "substring past the end")
	str(bstSubstring("abc", -5, 2), "", "substring before the start")
	str(bstSubstring("abcdef", 2, 3), "bcd", "substring 2,3")
	str(bstSubstring("abcdef", -1, 2), "ef", "substring -1,2")
	str(bstTextPrefix("abc", -1), "", "text.prefix negative")
	str(bstTextPrefix("abc", 0), "", "text.prefix zero")
	str(bstTextPrefix("abc", 5), "abc", "text.prefix past the end")
	str(bstTextPrefix("{ab}c", 3), "{ab}c", "text.prefix whole")
	str(bstTextPrefix("{ab}cd", 2), "ab", "text.prefix part")
	str(bstInitial("1abc"), "a", "initial after a digit")
	str(bstInitial("{ab}"), "a", "initial in braces")
	str(bstInitial("{"), "", "initial of a lone brace")
	str(bstInitial(""), "", "initial of nothing")
	str(bstInitial(`{\'e}t`), `{\'e}`, "initial of a special character")
	for _, c := range []struct {
		t    string
		want bool
	}{{"{a}b", false}, {"1a", true}, {"Ab", false}, {"ab", true}, {"", false}} {
		if got := bstLowerStart(c.t); got != c.want {
			t.Errorf("bstLowerStart(%q) = %v, want %v", c.t, got, c.want)
		}
	}
}

func TestBstFormatNameEdges(t *testing.T) {
	for _, c := range []struct {
		names string
		n     int
		f     string
		want  string
	}{
		{"A B and C D", 0, "{ll}", ""},
		{"A B and C D", 3, "{ll}", ""},
		{"A B and C D", 2, "{ll}", "D"},
		{"Smith, John", 1, "{ll}", "Smith"},
		{"Smith, John", 1, "{ff}", "John"},
		{"John Smith", 1, "{ }", ""},
		{"John Smith", 1, "{vv }{ll}", "Smith"},
		{"John von Smith", 1, "{vv }{ll}", "von Smith"},
	} {
		if got := bstFormatName(c.names, c.n, c.f); got != c.want {
			t.Errorf("format.name$(%q, %d, %q) = %q, want %q", c.names, c.n, c.f, got, c.want)
		}
	}
}

func fuzzEntries() []bibEntry {
	return parseBib(styleRefsBib)
}

// FuzzBstOrder feeds arbitrary .bst text to the interpreter: it must neither panic
// nor loop (the step, stack, depth and string caps bound it), and when it answers it
// must return the same entries, permuted.
func FuzzBstOrder(f *testing.F) {
	f.Add("ENTRY { author }\n{}\n{}\nREAD\nSORT\n")
	f.Add("ENTRY { author }{}{}\nFUNCTION {presort} { author #1 \"{ll}\" format.name$ purify$ 'sort.key$ := }\nREAD ITERATE {presort} SORT\n")
	f.Add("FUNCTION {f} { f }\nREAD ITERATE {f}\n")
	f.Add("FUNCTION {a} { #1 { a } while$ }\nREAD ITERATE {a}\n")
	f.Add("STRINGS { s }\nFUNCTION {g} { \"x\" 's := s s * 's := g }\nREAD ITERATE {g}\n")
	f.Add("INTEGERS { n }\nREAD\nREVERSE {#1 'n :=}\nsort\n")
	f.Add("MACRO {jan} {\"January\"}\nREAD\n")
	f.Add("{{{{{{{{{{{{{{{{")
	f.Add("\"unterminated")
	f.Fuzz(func(t *testing.T, src string) {
		in := fuzzEntries()
		out, ok := bstOrder(src, in)
		if !ok {
			return
		}
		if len(out) != len(in) {
			t.Fatalf("len %d, want %d", len(out), len(in))
		}
		seen := map[string]int{}
		for _, e := range out {
			seen[e.key]++
		}
		for _, e := range in {
			if seen[e.key] != 1 {
				t.Fatalf("entry %q appears %d times", e.key, seen[e.key])
			}
		}
		_ = bstHasSort(src)
	})
}
