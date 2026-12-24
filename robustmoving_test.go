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

// An argument given without braces: \one\name takes \name whole, as the argument
// of the macro that precedes it, in the contents list and on the page.
func TestRobustUnbracedArgument(t *testing.T) {
	// \name is fragile, so it expands when the title is written and the robust
	// \one finds N as its argument when the entry is read back (latex.ltx:
	// \protect\one<space> is all that \one leaves behind at write time).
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
