// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// robustDoc compiles a document strictly and returns the engine.
func robustDoc(t *testing.T, decl, body string) *Engine {
	t.Helper()
	e, err := compile([]byte(`\documentclass{article}`+decl+`\begin{document}`+body+`\clearpage\end{document}`), Options{})
	if err != nil {
		t.Fatalf("strict build: %v", err)
	}
	return e
}

func tocTitles(e *Engine) []string {
	var out []string
	for _, en := range e.tocEntries {
		out = append(out, en.title)
	}
	return out
}

// A \DeclareRobustCommand macro with an argument, used in a formula, must typeset
// exactly like the \newcommand of the same body (latex.ltx:1324: \protect is
// \@typeset@protect in a formula, so \cs<space> runs).
func TestRobustWithArgumentInFormula(t *testing.T) {
	for _, body := range []string{
		`\frac{#1}{2}`, `\langle #1\rangle`, `\alpha_{#1}`, `#1\le 2`, `\mathcal{#1}`,
		`\mathbf{#1}`, `\left(#1\right)`, `\|#1\|`, `\mathrm{Tr}#1`,
	} {
		for _, form := range []string{`A $\kk{x}$ B`, `A \(\kk{x}\) B`, `\[\kk{x}\]`,
			`\begin{equation}\kk{x}\end{equation}`, `\begin{align}\kk{x}\end{align}`} {
			pre := `\usepackage{amsmath}`
			want := mvlText(robustDoc(t, pre+`\newcommand\kk[1]{`+body+`}`, form).mvl)
			got := mvlText(robustDoc(t, pre+`\DeclareRobustCommand\kk[1]{`+body+`}`, form).mvl)
			if got != want {
				t.Errorf("body %s in %s: robust %q, newcommand %q", body, form, got, want)
			}
			// \newcommand then \MakeRobust is the same thing
			got = mvlText(robustDoc(t, pre+`\newcommand\kk[1]{`+body+`}\MakeRobust\kk`, form).mvl)
			if got != want {
				t.Errorf("MakeRobust, body %s in %s: %q, want %q", body, form, got, want)
			}
		}
	}
	// optional-argument form
	want := mvlText(robustDoc(t, `\newcommand\kk[2][d]{#2_{#1}}`, `$\kk{x}$ $\kk[a]{x}$`).mvl)
	got := mvlText(robustDoc(t, `\DeclareRobustCommand\kk[2][d]{#2_{#1}}`, `$\kk{x}$ $\kk[a]{x}$`).mvl)
	if got != want {
		t.Errorf("optional argument: robust %q, newcommand %q", got, want)
	}
}

// A robust macro in a formula in a title: the contents list shows the same text as
// with \newcommand, and no letters of \protect (pdflatex: "The H space").
func mathSources(nodes []node) []string {
	var out []string
	for _, n := range nodes {
		switch c := n.(type) {
		case mathNode:
			out = append(out, c.src)
		case *boxNode:
			out = append(out, mathSources(c.list)...)
		}
	}
	return out
}

func TestRobustInFormulaInTitle(t *testing.T) {
	for _, src := range []string{`The $\Hs$ space`, `The \(\Hs\) space`} {
		decl := `\DeclareRobustCommand\Hs{\mathcal{H}}`
		e := robustDoc(t, decl, `\tableofcontents\section{`+src+`}`)
		ref := robustDoc(t, `\newcommand\Hs{\mathcal{H}}`, `\tableofcontents\section{`+src+`}`)
		if g, w := mvlText(e.mvl), mvlText(ref.mvl); g != w {
			t.Errorf("%s: robust %q, newcommand %q", src, g, w)
		}
		if strings.Contains(mvlText(e.mvl), "protect") {
			t.Errorf("%s: \\protect leaked into the page: %q", src, mvlText(e.mvl))
		}
		srcs := mathSources(e.mvl)
		if len(srcs) == 0 {
			t.Errorf("%s: no formula found on the page", src)
		}
		for _, s := range srcs {
			if strings.Contains(s, "protect") {
				t.Errorf("%s: \\protect in the formula source %q", src, s)
			}
		}
	}
	// \MakeRobust\( as in the review
	e := robustDoc(t, `\MakeRobust\(\MakeRobust\)`, `\tableofcontents\section{A \(x\)}`)
	ref := robustDoc(t, ``, `\tableofcontents\section{A \(x\)}`)
	if g, w := mvlText(e.mvl), mvlText(ref.mvl); g != w {
		t.Errorf("MakeRobust of \\(: %q, want %q", g, w)
	}
	// an explicit user \protect around a formula delimiter (main gets this right)
	e = robustDoc(t, ``, `\tableofcontents\section{A \protect\(x\protect\)}`)
	if strings.Contains(mvlText(e.mvl), "protect") {
		t.Errorf("explicit protect leaked: %q", mvlText(e.mvl))
	}
}

// \MakeRobust (latex.ltx:1434-1462, pdfTeX 3.141592653-2.6-1.40.26, TeX Live 2025):
// global even inside a group (probe: \newcommand\gg{x}\begingroup\MakeRobust\gg
// \endgroup leaves \gg = macro:->\protect \gg<space>), an undefined command is an
// error and stays undefined (probe: "! LaTeX Error: Command `\undefd' undefined.",
// then \undefd is still \relax-undefined), and after \MakeRobust\' the bookmark
// of \section{\'et\'e} is été (probe .out: \376\377\000\351\000t\000\351).
func TestMakeRobustGlobalUndefinedAndAccent(t *testing.T) {
	e := robustDoc(t, `\newcommand\mk{x}\begingroup\MakeRobust\mk\endgroup`, `\section{\mk}\tableofcontents`)
	if got := tocTitles(e); len(got) != 1 || got[0] != `\mk ` {
		t.Errorf("MakeRobust inside a group: contents text %q, want [\\mk ]", got)
	}
	e = robustDoc(t, `\MakeRobust\undefd`, `\ifx\undefd\relax U\else D\fi`)
	if txt := mvlText(e.mvl); !strings.Contains(txt, "U") || strings.Contains(txt, "D") {
		t.Errorf("\\undefd after \\MakeRobust: %q, want it still undefined", txt)
	}
	if got, _ := ckRunErr(t, `\MakeRobust\nosuchcmd`); !strings.Contains(got, "Command `\\nosuchcmd' undefined") {
		t.Errorf("no error for \\MakeRobust of an undefined command: %q", got)
	}
	e = robustDoc(t, `\MakeRobust\'`, `\section{\'et\'e}\tableofcontents`)
	if len(e.tocEntries) != 1 || e.tocEntries[0].plainTitle != "été" {
		t.Errorf("bookmark after \\MakeRobust\\': %+v, want été", e.tocEntries)
	}
}

// An argument given without braces: \one\name takes \name whole, as the argument
// of the macro that precedes it, in the contents list and on the page.
func TestRobustUnbracedArgument(t *testing.T) {
	// Probed with pdfTeX 3.141592653-2.6-1.40.26 (TeX Live 2025/dev Debian, latex.ltx
	// /usr/share/texlive/texmf-dist/tex/latex/base/latex.ltx), \documentclass{article},
	// \tableofcontents\section{\one\name}, two runs:
	//   both \DeclareRobustCommand (\name{N}, \one[1]{(#1)}): .toc "\numberline {1}\one \name ",
	//     page text "1 (N)"  (so the answer is (N), not ()N: no \protect is written)
	//   \newcommand\name{N}, robust \one: .toc "\numberline {1}\one N", page "1 (N)"
	//   \newcommand\name{e}, \section{\'\name}: .toc "\'e", page "1 é"
	// A robust \name read back as the argument of \one:
	both := robustDoc(t, `\DeclareRobustCommand\name{N}\DeclareRobustCommand\one[1]{(#1)}`, `\tableofcontents\section{\one\name}`)
	if txt := mvlText(both.mvl); !strings.Contains(txt, "1(N)") || strings.Contains(txt, "()N") {
		t.Errorf("both robust: %q, pdflatex prints (N)", txt)
	}
	// \name is fragile here, so it expands when the title is written.
	decl := `\newcommand\name{N}\DeclareRobustCommand\one[1]{(#1)}`
	e := robustDoc(t, decl, `\tableofcontents\section{\one\name}`)
	ref := robustDoc(t, `\newcommand\name{N}\newcommand\one[1]{(#1)}`, `\tableofcontents\section{\one\name}`)
	if g, w := mvlText(e.mvl), mvlText(ref.mvl); g != w {
		t.Errorf("robust %q, newcommand %q", g, w)
	}
	if txt := mvlText(e.mvl); !strings.Contains(txt, "(N)") || strings.Contains(txt, "()N") {
		t.Errorf("unbraced argument torn: %q", txt)
	}
	// the accent command takes the robust macro as its argument too
	e = robustDoc(t, `\newcommand\name{e}\DeclareRobustCommand\one[1]{(#1)}`, `\tableofcontents\section{\'\name}`)
	ref = robustDoc(t, `\newcommand\name{e}`, `\tableofcontents\section{\'\name}`)
	if g, w := mvlText(e.mvl), mvlText(ref.mvl); g != w {
		t.Errorf("accent: robust %q, newcommand %q", g, w)
	}
	if txt := mvlText(e.mvl); !strings.Contains(txt, "é") {
		t.Errorf("accent lost: %q", txt)
	}
}

// TestRobustInnerNameShape pins every clause of the wrapper recogniser: only a
// parameterless macro whose whole body is \protect\cs<space> (optionally behind
// \x@protect\cs for a control symbol) is a robust wrapper.
func TestRobustInnerNameShape(t *testing.T) {
	cs := csTok
	letter := tok{ch: 'x', cat: 11}
	mac := func(body ...tok) *meaning { return &meaning{kind: mMacro, body: body} }
	cases := []struct {
		name string
		m    *meaning
		want string
		ok   bool
	}{
		{"wrapper", mac(cs("protect"), cs("foo ")), "foo ", true},
		{"control symbol wrapper", mac(cs("x@protect"), cs("'"), cs("protect"), cs("' ")), "' ", true},
		{"nil", nil, "", false},
		{"primitive", &meaning{kind: mPrim, body: []tok{cs("protect"), cs("foo ")}}, "", false},
		{"with parameters", &meaning{kind: mMacro, params: []tok{letter}, body: []tok{cs("protect"), cs("foo ")}}, "", false},
		{"one token", mac(cs("protect")), "", false},
		{"three tokens", mac(cs("protect"), cs("foo "), cs("bar ")), "", false},
		{"first not a cs", mac(letter, cs("foo ")), "", false},
		{"first not protect", mac(cs("relax"), cs("foo ")), "", false},
		{"second not a cs", mac(cs("protect"), letter), "", false},
		{"second without space", mac(cs("protect"), cs("foo")), "", false},
		{"x@protect not followed by cs", mac(cs("x@protect"), letter, cs("protect"), cs("foo ")), "", false},
	}
	for _, c := range cases {
		got, ok, panicked := robustInnerNameSafe(c.m)
		if panicked != nil {
			t.Errorf("%s: robustInnerName panicked: %v", c.name, panicked)
		} else if got != c.want || ok != c.ok {
			t.Errorf("%s: robustInnerName = %q, %v; want %q, %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

// robustInnerNameSafe turns a panic into a value, so a missing clause shows up as
// an assertion about the answer and not as a crash.
func robustInnerNameSafe(m *meaning) (name string, ok bool, panicked any) {
	defer func() { panicked = recover() }()
	name, ok = robustInnerName(m)
	return
}
