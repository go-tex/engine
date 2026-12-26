// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"math"
	"strconv"
	"strings"
	"testing"
)

// vboxHeight is \ht of a \vbox holding a rule line, body, and a rule line, in an
// article with the given preamble. \leavevmode\vrule, so that no font metric
// enters the figure.
func vboxHeight(t *testing.T, preamble, body string) float64 {
	t.Helper()
	return vboxHeightIn(t, New(), preamble, body)
}

// vboxHeightIn is vboxHeight in an engine the caller prepared: with a font set,
// a theorem head makes its line too.
func vboxHeightIn(t *testing.T, e *Engine, preamble, body string) float64 {
	t.Helper()
	if err := e.LoadLaTeX(); err != nil {
		t.Fatal(err)
	}
	log, err := e.Run(`\documentclass{article}` + preamble +
		`\newbox\b\def\R{\leavevmode\vrule width10pt height6.5pt depth1.5pt\relax}` +
		`\begin{document}\setbox\b\vbox{\hsize200pt \noindent\R\par ` + body +
		`\par\noindent\R}\message{H=\the\ht\b;}\end{document}`)
	if err != nil {
		t.Fatal(err)
	}
	_, after, found := strings.Cut(log, "H=")
	value, _, _ := strings.Cut(after, "pt;")
	h, err := strconv.ParseFloat(value, 64)
	if !found || err != nil {
		t.Fatalf("no height in %q", log)
	}
	return h
}

type heightCase struct {
	name, body string
	want       float64
}

func checkHeights(t *testing.T, preamble string, cases []heightCase) {
	t.Helper()
	for _, c := range cases {
		if got := vboxHeight(t, preamble, c.body); math.Abs(got-c.want) > 0.001 {
			t.Errorf("%s: ht = %vpt, want %vpt", c.name, got, c.want)
		}
	}
}

// A list environment is a trivlist: the space around and inside it. The wants are
// tectonic's, on the same bodies in the article class:
//
//	CASE desccenter ht=98.5pt; CASE descthm ht=98.5pt; CASE flushleft ht=98.5pt;
//	CASE centerpars ht=102.5pt; CASE trivone ht=98.5pt;
//	CASE bibnone ht=98.5pt; CASE trivtwo ht=118.5pt; CASE itemize ht=98.5pt;
//	CASE enumerate ht=98.5pt; CASE trivparskip ht=78.5pt;
//	CASE thminlist ht=98.5pt; CASE trivinitemize ht=118.5pt;
func TestTrivlistSpace(t *testing.T) {
	env := func(name, body string) string { return `\begin{` + name + `}` + body + `\end{` + name + `}` }
	list := func(body string) string { return `\begin{list}{}{}` + body + `\end{list}` }
	center := env("center", `\R`)
	triv := env("trivlist", `\item\R\item\R`)
	between := func(inner string) string { return `\item\R ` + inner + ` \item\R` }
	desc := func(inner string) string { return env("description", `\item[A]\R `+inner+` \item[B]\R`) }
	checkHeights(t, `\newtheorem{thm}{T}`, []heightCase{
		{"desccenter", desc(center), 98.5},
		{"descthm", desc(env("thm", `\R`)), 98.5},
		{"flushleft", list(between(env("flushleft", `\R`))), 98.5},
		{"centerpars", list(`\item\R\par ` + center + `\par \item\R`), 102.5},
		{"trivone", list(between(env("trivlist", `\item\R`))), 98.5},
		// No heading: it is set in a font, which this test does not load.
		{"biblio", `\def\section#1#2{}\begin{thebibliography}{9}\bibitem{a}\R ` + center + ` \bibitem{b}\R\end{thebibliography}`, 98.5},
		{"trivtwo", list(between(triv)), 118.5},
		{"itemize", env("itemize", between(center)), 98.5},
		{"enumerate", env("enumerate", between(center)), 98.5},
		{"trivparskip", `\setlength\parskip{4pt plus 2pt minus 1pt}` + triv, 78.5},
		{"thminlist", list(between(env("thm", `\R`))), 98.5},
		{"trivinitemize", env("itemize", between(triv)), 118.5},
	})
}

// The kernel's theorem (latex.ltx, \@thm) is a trivlist. tectonic:
//
//	CASE thmpar ht=50.5pt; CASE thmhmode ht=58.5pt; CASE thmtwice ht=72.5pt;
//	CASE thmblank ht=72.5pt; CASE thmstar ht=50.5pt; CASE thmskip ht=64.5pt;
//	CASE thmvspace ht=73.5pt; CASE thminthm ht=70.5pt; CASE thmlist ht=70.5pt;
//	CASE thmnext ht=62.5pt; CASE thmnextpar ht=74.5pt;
//
// The last: \@endtheorem is \endtrivlist, so the line straight after is not
// indented and the two 95pt rules of thmnext share it.
func TestKernelTheoremSpace(t *testing.T) {
	const thm = `\begin{thm}\R\end{thm}`
	in := func(body string) string { return `\begin{thm}` + body + `\end{thm}` }
	checkHeights(t, `\newtheorem{thm}{T}\newtheorem*{star}{S}`, []heightCase{
		{"thmpar", thm, 50.5},
		{"thmhmode", `\R` + thm, 58.5},
		{"thmtwice", thm + thm, 72.5},
		{"thmblank", thm + `\par` + thm, 72.5},
		{"thmstar", `\begin{star}\R\end{star}`, 50.5},
		{"thmskip", `\parskip7pt ` + thm, 64.5},
		{"thmvspace", `\vspace{20pt}` + thm + `\vspace{3pt}`, 73.5},
		{"thminthm", in(`\R\begin{center}\R\end{center}`), 70.5},
		{"thmlist", in(`\R\begin{itemize}\item\R\end{itemize}`), 70.5},
		{"thmnext", `\parindent15pt \tolerance10000 \def\S{\leavevmode\vrule width95pt height6.5pt depth1.5pt\relax}` + thm + "\n" + `\S\hskip3.33pt plus1.66pt minus1.11pt \S`, 62.5},
		// The control: a blank line ends the flush, and the rules take two lines.
		{"thmnextpar", `\parindent15pt \tolerance10000 \def\S{\leavevmode\vrule width95pt height6.5pt depth1.5pt\relax}` + thm + `\par \S\hskip3.33pt plus1.66pt minus1.11pt \S`, 74.5},
	})
}

// amsthm replaces the trivlist's skips by \thm@preskip and \thm@postskip, which
// are \topsep and, in the remark style, half of it (amsthm.sty, \@thm,
// \thm@space@setup, \th@remark). tectonic, with \usepackage{amsthm}:
//
//	CASE thm ht=46.5pt; CASE two ht=66.5pt; CASE after ht=58.5pt;
//	CASE defn ht=46.5pt; CASE rem ht=38.5pt; CASE rems ht=38.5pt;
//	CASE remafter ht=50.5pt; CASE thmskip ht=53.5pt; CASE vspace ht=69.5pt;
//	CASE inthm ht=66.5pt; CASE list ht=66.5pt; CASE inlist ht=94.5pt;
func TestAmsthmTheoremSpace(t *testing.T) {
	env := func(name, body string) string { return `\begin{` + name + `}` + body + `\end{` + name + `}` }
	thm := env("thm", `\R`)
	rem := env("rem", `\R`)
	preamble := `\usepackage{amsthm}\newtheorem{thm}{T}` +
		`\theoremstyle{definition}\newtheorem{defn}{D}` +
		`\theoremstyle{remark}\newtheorem{rem}{R}\newtheorem*{rems}{R}` +
		`\theoremstyle{plain}`
	checkHeights(t, preamble, []heightCase{
		{"thm", thm, 46.5},
		{"two", thm + thm, 66.5},
		{"after", `\R` + thm, 58.5},
		{"defn", env("defn", `\R`), 46.5},
		{"rem", rem, 38.5},
		{"rems", env("rems", `\R`), 38.5},
		{"remafter", `\R` + rem, 50.5},
		{"thmskip", `\parskip7pt ` + thm, 53.5},
		{"vspace", `\vspace{20pt}` + thm + `\vspace{3pt}`, 69.5},
		{"inthm", env("thm", `\R`+env("center", `\R`)), 66.5},
		{"list", env("thm", `\R`+env("itemize", `\item\R`)), 66.5},
		{"inlist", env("description", `\item[A]\R `+thm+` \item[B]\R`), 94.5},
	})

	// proof is a trivlist with \topsep6pt plus 6pt (amsthm.sty, \proof), so its
	// space merges with the one a theorem leaves. tectonic:
	//
	//	CASE thmproof ht=66.5pt; CASE proof ht=46.5pt; CASE proofarg ht=46.5pt;
	//	CASE proofmid ht=58.5pt; CASE proofpars ht=60.5pt;
	//	CASE proofvs ht=69.5pt; CASE thmtext ht=58.5pt;
	proof := env("proof", `\R`)
	checkHeights(t, preamble, []heightCase{
		{"thmproof", thm + proof, 66.5},
		{"proof", proof, 46.5},
		{"proofarg", `\begin{proof}[P]\R\end{proof}`, 46.5},
		{"proofmid", `\R` + proof, 58.5},
		{"proofpars", `\parskip7pt ` + proof, 60.5},
		{"proofvs", `\vspace{20pt}` + proof + `\vspace{3pt}`, 69.5},
		{"thmtext", thm + `\R`, 58.5},
	})
}

// A list opens its space at the first \item, so a list that starts another
// item's text adds none (ltlists.dtx, \@item and \@noparitem); and \medskip is a
// \vspace (ltspace.dtx). tectonic:
//
//	CASE dnoitem ht=50.5pt; CASE dnoitemb ht=50.5pt; CASE medcenter ht=68.5pt;
//	CASE bigbetween ht=94.5pt; CASE medmed ht=54.5pt; CASE smallbig ht=57.5pt;
//	CASE t ht=76.5pt; CASE centermid ht=118.5pt; CASE dn ht=50.5pt;
func TestNoParItemSpace(t *testing.T) {
	env := func(name, body string) string { return `\begin{` + name + `}` + body + `\end{` + name + `}` }
	center := env("center", `\R`)
	checkHeights(t, "", []heightCase{
		{"dnoitem", env("description", `\item `+center), 50.5},
		{"dnoitemb", env("description", `\item[] `+center), 50.5},
		{"medcenter", `\R\par\medskip` + center, 68.5},
		{"bigbetween", center + `\bigskip` + center, 94.5},
		{"medmed", `\R\par\medskip\medskip\R`, 54.5},
		{"smallbig", `\R\par\smallskip\bigskip\R`, 57.5},
		{"t", env("itemize", `\item\R\par\trivlist\item\relax\R\endtrivlist`), 76.5},
		{"centermid", env("itemize", `\item\R `+center+` \R\item\R`), 118.5},
		{"dn", env("description", `\item[A]`+env("itemize", `\item\R`)), 50.5},
	})
}

// After a heading (\@afterheading, so \if@nobreak) a theorem, list, center or
// proof that follows takes \@outerparskip in place of \@topsep (\@nbitem), even
// with a \label in between, and the next heading keeps its own space. \H is that
// heading without its fonts. tectonic, amsthm loaded:
//
//	CASE headthm ht=60.4pt; CASE headlist ht=62.4pt; CASE headcenter ht=62.4pt;
//	CASE headproof ht=60.4pt; CASE headthmtwo ht=82.29999pt;
func TestSpaceAfterHeading(t *testing.T) {
	preamble := `\usepackage{amsthm}\theoremstyle{definition}\newtheorem{defn}{D}` +
		`\makeatletter\def\H{\par\noindent\R\par\nobreak\vskip9.9pt \@afterheading}\makeatother`
	defn := `\begin{defn}\R\end{defn}`
	checkHeights(t, preamble, []heightCase{
		{"headthm", `\H\label{a}\par` + defn, 60.4},
		{"headlist", `\H\begin{list}{}{}\item\R\end{list}`, 62.4},
		{"headcenter", `\H\begin{center}\R\end{center}`, 62.4},
		{"headproof", `\H\begin{proof}\R\end{proof}`, 60.4},
		{"headthmtwo", `\H` + defn + `\H`, 82.29999},
	})
}

// A theorem, a proof and a theorem in a row: the run 2604.03842 is made of.
// tectonic:
//
//	CASE corproofcor ht=86.5pt; CASE proofcor ht=66.5pt;
func TestTheoremProofRun(t *testing.T) {
	cor := `\begin{cor}\R\end{cor}`
	proof := `\begin{proof}\R\end{proof}`
	checkHeights(t, `\usepackage{amsthm}\newtheorem{cor}{C}`, []heightCase{
		{"corproofcor", cor + proof + cor, 86.5},
		{"proofcor", proof + cor, 66.5},
	})
}

// latex.ltx's \@tabular opens with \leavevmode, so a tabular met in vertical mode
// takes \parskip like any paragraph. In a center (which \maketitle's author block
// is) its absence left the block one \parskip short. tectonic:
//
//	CASE tabpar ht=42.5pt; CASE tabstar ht=42.5pt; CASE tabcenter ht=96.5pt;
//	CASE vskipcenter ht=62.5pt;
func TestTabularStartsParagraph(t *testing.T) {
	checkHeights(t, `\setlength{\parskip}{6pt}\setlength{\parindent}{0pt}`, []heightCase{
		// [t], because no font is loaded here and the default [c] centres on the
		// math axis a font gives.
		{"tabpar", `\begin{tabular}[t]{c}\R\end{tabular}`, 42.5},
		{"tabstar", `\begin{tabular*}{100pt}[t]{c}\R\end{tabular*}`, 42.5},
		{"tabcenter", `\vskip 10pt \begin{center}\R\par\vskip 16pt \begin{tabular}[t]{c}\R\end{tabular}\par\end{center}`, 96.5},
		{"vskipcenter", `\vskip 10pt \begin{center}\R\end{center}`, 62.5},
	})
}
