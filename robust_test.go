// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// \DeclareRobustCommand\cs is \protect\cs<space> with the body in \cs<space>
// (latex.ltx:1324-1352), so a heading or caption that goes to the contents list
// keeps \protect\cs<space> there instead of leaking whatever the body expands to
// (natbib's \cite left \NAT@ctype and \z@ in 2402.04711). Expected values are what
// pdflatex gives.
func robustMsg(t *testing.T, body string) string {
	t.Helper()
	got, err := ckRunErr(t, body)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestRobustMeaning(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"plain", `\DeclareRobustCommand\foo{X}\message{\meaning\foo}`, `macro:->\protect \foo `},
		{"optarg", `\DeclareRobustCommand\foo[1]{<#1>}\message{\meaning\foo}`, `macro:->\protect \foo `},
		{"inner", `\DeclareRobustCommand\foo[1]{<#1>}\expandafter\message\expandafter{\meaning\foo\space}`, `macro:->\protect \foo `},
		{"csname", `\DeclareRobustCommand\\{Z}\message{\meaning\\}`, `macro:->\x@protect\\\protect \\ `},
	} {
		got := robustMsg(t, c.src)
		if !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want it to contain %q", c.name, got, c.want)
		}
	}
}

func TestRobustEdefProtect(t *testing.T) {
	// the default \protect runs the body; \protect=\string keeps \foo<space>
	if got := robustMsg(t, `\DeclareRobustCommand\foo[1]{<#1>}\edef\a{\foo{y}}\message{[\a]}`); got != "[<y>]" {
		t.Errorf("default protect: %q, want [<y>]", got)
	}
	if got := robustMsg(t, `\DeclareRobustCommand\foo[1]{<#1>}\let\protect\string\edef\a{\foo{y}}\message{[\a]}`); got != `[\foo {y}]` {
		t.Errorf("protect=\\string: %q, want [\\foo {y}]", got)
	}
	// \protected@edef sets \protect to \@unexpandable@protect
	if got := robustMsg(t, `\makeatletter\DeclareRobustCommand\foo[1]{<#1>}\protected@edef\a{\foo{y}}\message{\meaning\a}\makeatother`); !strings.Contains(got, `\protect \foo {y}`) {
		t.Errorf("protected@edef: %q, want it to keep \\protect \\foo {y}", got)
	}
}

func TestRobustRedefinition(t *testing.T) {
	// \renewcommand of a robust command replaces the outer macro only if it is
	// redefined as a whole; \let copies the protecting wrapper, as in LaTeX.
	if got := robustMsg(t, `\DeclareRobustCommand\foo{X}\renewcommand\foo{Y}\edef\a{\foo}\message{[\a]}`); got != "[Y]" {
		t.Errorf("renewcommand: %q, want [Y]", got)
	}
	if got := robustMsg(t, `\DeclareRobustCommand\foo{X}\let\bar\foo\edef\a{\bar}\message{[\a]}`); got != "[X]" {
		t.Errorf("let: %q, want [X]", got)
	}
}

func robustToc(t *testing.T, src string) *Engine {
	t.Helper()
	e, err := compile([]byte(src), Options{Lenient: true})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestRobustInSectionAndCaption(t *testing.T) {
	e := robustToc(t, `\documentclass{article}\DeclareRobustCommand\rb[1]{[#1]}`+
		`\begin{document}\section{A \rb{x} b}\begin{figure}\caption{C \rb{y} d}\end{figure}\clearpage\end{document}`)
	var got []string
	for _, en := range e.tocEntries {
		got = append(got, en.title)
	}
	want := []string{`A \protect \rb {x} b`, `C \protect \rb {y} d`}
	if len(got) < 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("entries %q, want %q", got, want)
	}
	if txt := mvlText(e.mvl); !strings.Contains(txt, "1A[x]b") {
		t.Errorf("typeset %q, want 1A[x]b", txt)
	}
}

func TestRobustNatbibCiteInCaption(t *testing.T) {
	e := robustToc(t, `\documentclass{article}\usepackage{natbib}\begin{document}`+
		`\begin{figure}\caption{Cap \cite[Figure 6]{k} end}\end{figure}\clearpage\listoffigures\end{document}`)
	txt := mvlText(e.mvl)
	for _, bad := range []string{"NAT@", "z@", `\protect`} {
		if strings.Contains(txt, bad) {
			t.Errorf("list of figures leaks %q: %q", bad, txt)
		}
	}
	// natbib's default is round brackets; the key is undefined, hence "?"
	if !strings.Contains(txt, "Cap(?,Figure6)end") {
		t.Errorf("list of figures %q, want Cap(?,Figure6)end", txt)
	}
	for _, en := range e.tocEntries {
		if strings.Contains(en.plainTitle, "[[]") {
			t.Errorf("bookmark text %q holds the body of \\cite", en.plainTitle)
		}
	}
}

func TestRobustInRunningHead(t *testing.T) {
	// \markboth writes its arguments as-is and expands them with \protect empty
	// when the head is typeset, so a robust command runs there.
	e := robustToc(t, `\documentclass{article}\DeclareRobustCommand\rb[1]{[#1]}\pagestyle{myheadings}`+
		`\begin{document}\markboth{\rb{h}}{\rb{k}}\section{S}text\end{document}`)
	if txt := mvlText(e.mvl); strings.Contains(txt, `\protect`) {
		t.Errorf("running head leaks \\protect: %q", txt)
	}
}
