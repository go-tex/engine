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
	// pdfTeX 3.141592653-2.6-1.40.26 (TeX Live 2025), \DeclareRobustCommand\rb[1],
	// \section{A \rb{x} b}: the .toc line is \numberline {1}A \rb {x} b, no \protect.
	want := []string{`A \rb {x} b`, `C \rb {y} d`}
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

// A robust command in a heading reaches the bookmark and the contents list with
// its own text, as hyperref (\protect does nothing in a PDF string) and \@starttoc
// (read under \makeatletter) give: the arguments, an optional one, a star and a
// name with @ in it. The values are pdflatex's.
func TestRobustValueInBookmarkAndContents(t *testing.T) {
	const pre = `\documentclass{article}\makeatletter` +
		`\DeclareRobustCommand\foo{FOO}` +
		`\DeclareRobustCommand\ar[2]{<#1|#2>}` +
		`\DeclareRobustCommand\op[2][d]{(#1,#2)}` +
		`\DeclareRobustCommand\st{\@ifstar{S}{N}}` +
		`\def\my@x{MYX}\DeclareRobustCommand\pub{a \my@x\ b}` +
		`\makeatother\begin{document}\tableofcontents`
	for _, c := range []struct{ name, title, plain, typeset string }{
		{"empty group", `A \foo{} b`, "A FOO b", "AFOOb"},
		{"alone", `\foo`, "FOO", "FOO"},
		{"arguments", `\ar{p}{q}`, "<p|q>", "<p|q>"},
		{"optional given", `\op[k]{z}`, "(k,z)", "(k,z)"},
		{"optional default", `\op{z}`, "(d,z)", "(d,z)"},
		{"star", `\st* x`, "S x", "Sx"},
		{"no star", `\st x`, "Nx", "Nx"},
		{"at name inside", `\pub`, "a MYX b", "aMYXb"},
		{"literal at after", `\pub@x`, "a MYX b@x", "aMYXb@x"},
	} {
		e := robustToc(t, pre+`\section{`+c.title+`}\end{document}`)
		if len(e.tocEntries) != 1 {
			t.Errorf("%s: %d entries, want 1", c.name, len(e.tocEntries))
			continue
		}
		if g := e.tocEntries[0].plainTitle; g != c.plain {
			t.Errorf("%s: bookmark %q, want %q", c.name, g, c.plain)
		}
		if txt := mvlText(e.mvl); strings.Count(txt, c.typeset) < 2 || strings.Contains(txt, "@x") != strings.Contains(c.typeset, "@x") {
			t.Errorf("%s: page %q, want %q in the heading and in the contents", c.name, txt, c.typeset)
		}
	}
}

// \MakeRobust\cs makes an existing command robust: it stays itself where it is
// typeset and is kept whole in a title (latex.ltx).
func TestMakeRobust(t *testing.T) {
	const pre = `\documentclass{article}\makeatletter` +
		`\newcommand\fr[1][d]{(#1)}\MakeRobust\fr\MakeRobust\fr` +
		`\makeatother\begin{document}`
	e := robustToc(t, pre+`\section{A \fr[k] b}\section{\fr}\tableofcontents\end{document}`)
	if len(e.tocEntries) != 2 {
		t.Fatalf("%d entries, want 2", len(e.tocEntries))
	}
	// pdfTeX 3.141592653-2.6-1.40.26 (TeX Live 2025): .toc "A \fr [k] b" and "\fr ".
	if g := e.tocEntries[0].title; g != `A \fr [k] b` {
		t.Errorf("contents text %q, want a kept \\fr [k]", g)
	}
	for i, want := range []string{"A (k) b", "(d)"} {
		if g := e.tocEntries[i].plainTitle; g != want {
			t.Errorf("bookmark %d %q, want %q", i, g, want)
		}
	}
	if txt := mvlText(e.mvl); strings.Count(txt, "A(k)b") < 2 {
		t.Errorf("page %q, want A(k)b in the heading and in the contents", txt)
	}
}

// The same robust commands in a caption (list of figures and its bookmark), in a
// running head and under \nameref: each shows the command's own text, with the
// arguments, an optional one, a star and the @ name run, and no @ or \protect.
func TestRobustValueInListsHeadsAndNameref(t *testing.T) {
	const defs = `\makeatletter` +
		`\DeclareRobustCommand\ar[2]{<#1|#2>}` +
		`\DeclareRobustCommand\op[2][d]{(#1,#2)}` +
		`\DeclareRobustCommand\st{\@ifstar{S}{N}}` +
		`\def\my@x{MYX}\DeclareRobustCommand\pub{a \my@x b}` +
		`\makeatother`
	const title = `\ar{p}{q} \op[k]{z} \st* \pub`
	e := robustToc(t, `\documentclass{article}`+defs+`\pagestyle{myheadings}\begin{document}`+
		`\markboth{`+title+`}{`+title+`}\section{Sec \label{s}}`+
		`\begin{figure}\caption{`+title+`\label{f}}\end{figure}\clearpage\listoffigures `+
		`\nameref{f}\end{document}`)
	txt := mvlText(e.mvl)
	for _, bad := range []string{`\protect`, "@x", "MY@", `\ar`, `\op`, `\pub`} {
		if strings.Contains(txt, bad) {
			t.Errorf("page leaks %q: %q", bad, txt)
		}
	}
	// caption, list of figures, running head and \nameref each carry the text.
	if n := strings.Count(txt, "<p|q>(k,z)SaMYXb"); n < 2 {
		t.Errorf("page %q holds the robust text %d times, want at least 2 (list of figures, \\nameref)", txt, n)
	}
	for _, en := range e.tocEntries {
		if en.kind == "lof" && en.plainTitle != "<p|q> (k,z) S a MYX b" {
			t.Errorf("figure bookmark %q", en.plainTitle)
		}
	}
}
