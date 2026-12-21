// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// Every expected string below was produced by pdfTeX 3.141592653-2.6-1.40.26
// (TeX Live 2025) on the same input, read back with pdftotext.
//
// \newcommand{\pnumber[1]}{B} is legal LaTeX, and it does NOT define a macro of
// one mandatory argument. latex.ltx:1241 is \new@command#1{\@testopt{\@newcommand#1}0}:
// the braces vanish, \@testopt appends [0] when no [ follows, and
// \@newcommand\pnumber[1][0]{B} is ONE OPTIONAL argument with default 0.
// 2607.17075 spells its macros so.
func TestNewcommandBracedCountIsOneOptionalArgument(t *testing.T) {
	src := `\documentclass{article}
\newcommand{\pnumber[1]}{<<#1>>}
\newcommand*{\pstar[1]}{<<#1>>}
\begin{document}
[A\pnumber{x}B] [C\pnumber[y]D] [E\pstar{x}F] [G\pstar[y]H]
\end{document}`
	e, err := compile([]byte(src), Options{Lenient: true})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	txt := mvlText(e.mvl)
	for _, want := range []string{"[A<<0>>xB]", "[C<<y>>D]", "[E<<0>>xF]", "[G<<y>>H]"} {
		if !strings.Contains(txt, want) {
			t.Errorf("want %q in %q", want, txt)
		}
	}
}

// \renewcommand goes through \renew@command, which tests \@ifundefined on the
// string "\plain[1]", raises "Command \plain[1] undefined" and goes on with
// \new@command\plain and [1] still in the input: a plain one-argument macro,
// with no optional argument (pdfTeX: I\plain{z}J is IzJ, K\plain[w]L is K[w]L).
func TestRenewcommandBracedCountIsAPlainMacroAndAnError(t *testing.T) {
	src := `\documentclass{article}
\newcommand{\plain}[1]{(#1)}
\renewcommand{\plain[1]}{{#1}}
\begin{document}
I\plain{z}J K\plain[w]L
\end{document}`
	e, err := compile([]byte(src), Options{Lenient: true})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	txt := mvlText(e.mvl)
	for _, want := range []string{"IzJ", "K[w]L"} {
		if !strings.Contains(txt, want) {
			t.Errorf("want %q in %q", want, txt)
		}
	}
	if len(e.SkippedCommands()) == 0 {
		t.Error("the lenient run should tally pdflatex's \"Command \\plain[1] undefined\"")
	}
	if _, err := compile([]byte(src), Options{}); err == nil {
		t.Error("the strict run should stop on \"Command \\plain[1] undefined\"")
	}
}

// A braced name with nothing after it is untouched, and a count followed by
// the real [default] bracket keeps both: \newcommand{\duo[2]}{..} is
// \@newcommand\duo[2][0], so #1 is optional (0) and #2 is the first group
// (pdfTeX: O\duo{a}{b}P is O0|abP, Q\duo[a]{b}R is Qa|bR).
func TestNewcommandBracedNameAloneAndWithTwoArguments(t *testing.T) {
	src := `\documentclass{article}
\newcommand{\solo}{SOLO}
\newcommand{\duo[2]}{{#1|#2}}
\begin{document}
M\solo N O\duo{a}{b}P Q\duo[a]{b}R
\end{document}`
	e, err := compile([]byte(src), Options{Lenient: true})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	txt := mvlText(e.mvl)
	for _, want := range []string{"MSOLON", "O0|abP", "Qa|bR"} {
		if !strings.Contains(txt, want) {
			t.Errorf("want %q in %q", want, txt)
		}
	}
}

// \newcommand{\x[2][d]} is an error in pdflatex (\@xargdef takes the second [ as
// the body): it must be reported, not quietly accepted as a two-argument macro.
func TestNewcommandBracedCountWithDefaultIsAnError(t *testing.T) {
	src := `\documentclass{article}
\newcommand{\x[2][d]}{<#1|#2>}
\begin{document}
A
\end{document}`
	if _, err := compile([]byte(src), Options{}); err == nil {
		t.Error("strict: \\newcommand{\\x[2][d]} should be an error")
	}
	e, err := compile([]byte(src), Options{Lenient: true})
	if err != nil {
		t.Fatalf("lenient compile: %v", err)
	}
	if len(e.SkippedCommands()) == 0 {
		t.Error("lenient: the error should be tallied")
	}
}

// A brace that never closes must not break a later \verb: the look-ahead stops at
// \verb (it reads no further, so the argument is not tokenised) and hands back
// what it read. Here the group opened after the name is never closed before
// \verb.
func TestNewcommandUnclosedBraceLeavesVerbAlone(t *testing.T) {
	src := `\documentclass{article}
\newcommand{\lost[1]
\begin{document}
\verb|v_{x}| after
\end{document}`
	e, err := compile([]byte(src), Options{Lenient: true})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if txt := mvlText(e.mvl); !strings.Contains(txt, "v_{x}") {
		t.Errorf("the \\verb argument was lost: %q", txt)
	}
	if sk := e.SkippedCommands(); len(sk) != 0 {
		t.Errorf("an unclosed brace is not a count error: %v", sk)
	}
}

// \newcommandx and \NewDocumentCommand do not follow \@testopt, so they keep
// reading the braced name as before.
func TestNewcommandxAndDocumentCommandKeepTheirNameReader(t *testing.T) {
	src := `\documentclass{article}
\usepackage{xargs}
\usepackage{xparse}
\newcommandx{\xa}[1]{<#1>}
\NewDocumentCommand{\xd}{m}{[#1]}
\begin{document}
A\xa{p}B C\xd{q}D
\end{document}`
	e, err := compile([]byte(src), Options{Lenient: true})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	txt := mvlText(e.mvl)
	for _, want := range []string{"A<p>B", "C[q]D"} {
		if !strings.Contains(txt, want) {
			t.Errorf("want %q in %q", want, txt)
		}
	}
}

// Only a bare [n] after the name is a count: an empty bracket, a non-digit, a
// bracket that never closes and text that is not a bracket are all errors, as
// the second [ of \newcommand{\x[2][d]} is.
func TestNewcommandBracedCountShapes(t *testing.T) {
	for _, tail := range []string{`[]`, `[a]`, `[1`, ` 1]`, `[1x]`, `[\x]`} {
		src := "\\documentclass{article}\n\\newcommand{\\e" + tail + "}{B}\n\\begin{document}\nA\n\\end{document}"
		if _, err := compile([]byte(src), Options{}); err == nil {
			t.Errorf("strict: \\newcommand{\\e%s} should be an error", tail)
		}
	}
	src := "\\documentclass{article}\n\\newcommand{\\e[12]}{B}\n\\begin{document}\nA\n\\end{document}"
	if _, err := compile([]byte(src), Options{}); err != nil {
		t.Errorf("strict: \\newcommand{\\e[12]} is valid: %v", err)
	}
}

// \newcommand as the very last thing of the input has no name to read: the
// reader stops without handing a phantom token back to the input.
func TestNewcommandAtEndOfInput(t *testing.T) {
	src := "\\documentclass{article}\n\\begin{document}\nx\\newcommand"
	e, err := compile([]byte(src), Options{Lenient: true})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if txt := mvlText(e.mvl); txt != "x" {
		t.Errorf("want just %q; got %q", "x", txt)
	}
}

// At the end of input the name scan reads nothing and hands nothing back: a
// phantom token pushed back would be read again by the next getNext.
func TestScanKernelCmdNameEmptyInput(t *testing.T) {
	for _, mode := range []cmdMode{cmdNew, cmdRenew, cmdProvide} {
		e := New()
		if got := e.scanKernelCmdName(mode); got != "" {
			t.Fatalf("mode=%v: name = %q, want empty", mode, got)
		}
		if tk, ok := e.getNext(); ok {
			t.Fatalf("mode=%v: a token %+v was left behind at end of input", mode, tk)
		}
	}
}

// \providecommand goes through \provide@command (latex.ltx:1342): \@ifundefined
// on the string "pn[1]" is true, so it continues with \new@command\pn[1], braces
// gone, and \@testopt sees the [: no [0] is added, the count is MANDATORY
// (pdfTeX: A\pn{x}B is A<<x>>B, and \pnn[2] takes two groups). On a name that
// already exists \@ifdefinable raises "Command \pd already defined" and keeps the
// old definition.
func TestProvidecommandBracedCountIsMandatory(t *testing.T) {
	src := `\documentclass{article}
\providecommand{\pn[1]}{<<#1>>}
\providecommand*{\pnn[2]}{<#1|#2>}
\begin{document}
[A\pn{x}B] [C\pnn{x}{y}D]
\end{document}`
	e, err := compile([]byte(src), Options{})
	if err != nil {
		t.Fatalf("strict compile: %v", err)
	}
	txt := mvlText(e.mvl)
	for _, want := range []string{"[A<<x>>B]", "[C<x|y>D]"} {
		if !strings.Contains(txt, want) {
			t.Errorf("want %q in %q", want, txt)
		}
	}

	defined := `\documentclass{article}
\newcommand{\pd}{OLD}
\providecommand{\pd[1]}{NEW#1}
\begin{document}
[\pd]
\end{document}`
	if _, err := compile([]byte(defined), Options{}); err == nil {
		t.Error("strict: \\providecommand{\\pd[1]} on a defined \\pd should be an error")
	}
	e, err = compile([]byte(defined), Options{Lenient: true})
	if err != nil {
		t.Fatalf("lenient compile: %v", err)
	}
	if txt := mvlText(e.mvl); !strings.Contains(txt, "[OLD]") {
		t.Errorf("the existing definition must stand: %q", txt)
	}
}
