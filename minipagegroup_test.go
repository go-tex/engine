// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"math"
	"testing"
)

// \centering, \raggedleft, \raggedright, \parindent and \parskip set inside a
// minipage, a \parbox, an \fbox{minipage} or a figure end with it: latex.ltx opens
// each box with \vbox\bgroup (\@iiiminipage 11855, \@iiiparbox) or \begingroup
// (\@float). The engine ran a minipage and a \parbox body outside any group, so
// \centering set the paragraph that held the box, and every paragraph after it,
// centred.
//
// pdflatex (TeX Live, article, 10pt, \pagestyle{empty}; margin 133.77pt, indent
// 14.94pt) on the document below gives these word origins (pdftotext xMin):
//
//	AA 191.054  BB 148.712  CC 233.948  DD 148.712  EE2 168.638
//	FF 148.712  FF2 148.712 (one line 11.955pt under FF)  GG 190.708
//	HH 148.712  II 198.177  JJ 148.712  KK 297.875  LL 148.712
//
// The engine's glyph origin sits about 0.6pt right of pdftotext's xMin (1.1pt for
// the figure's KK), hence the tolerance. EE, the first line of a minipage that
// sets \parindent itself, is not asserted: pdflatex indents it by 20pt and the
// engine's \noindent prefix does not (pre-existing).
func TestGroupedBoxesKeepTheirAlignmentToThemselves(t *testing.T) {
	src := `\documentclass{article}\pagestyle{empty}
\begin{document}
\begin{minipage}{100pt}\centering AA\end{minipage}

BB after one

\begin{minipage}{100pt}\raggedleft CC\end{minipage}

DD after two

\begin{minipage}{100pt}\raggedright\parindent=20pt\parskip=5pt EE\par EE2\end{minipage}

FF after three\par FF2

\parbox{100pt}{\centering GG}

HH after parbox

\fbox{\begin{minipage}{100pt}\centering II\end{minipage}}

JJ after fbox

\begin{figure}[h]\centering KK\end{figure}

LL after figure
\end{document}`
	pages, err := CompileToSVGPages([]byte(src), Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]svgWord{}
	for _, w := range svgWords(t, pages[0]) {
		if _, dup := got[w.text]; !dup {
			got[w.text] = w
		}
	}
	for _, c := range []struct {
		word string
		x    float64
	}{
		{"AA", 191.054}, {"BB", 148.712}, {"CC", 233.948}, {"DD", 148.712},
		{"EE2", 168.638}, {"FF", 148.712}, {"FF2", 148.712}, {"GG", 190.708},
		{"HH", 148.712}, {"II", 198.177}, {"JJ", 148.712}, {"KK", 297.875},
		{"LL", 148.712},
	} {
		w, ok := got[c.word]
		if !ok {
			t.Errorf("%s: not on the page", c.word)
			continue
		}
		if math.Abs(w.x-c.x) > 1.3 {
			t.Errorf("%s at x=%.3f, pdflatex has %.3f (an alignment leaked out of a box, or into one)", c.word, w.x, c.x)
		}
	}
	// \parskip=5pt set inside the minipage must not reach FF2: one line, 11.955pt.
	if d := got["FF2"].y - got["FF"].y; math.Abs(d-11.955) > 0.3 {
		t.Errorf("FF2 is %.3fpt under FF, pdflatex 11.955 (\\parskip leaked out of the minipage)", d)
	}
}

// \begin{wrapfigure}{r}{w} opened its box with \parbox{w}\bgroup: a \parbox takes one
// token for its text, so the box held a lone \bgroup. Once the box body runs in a
// group of its own, that \bgroup opened a group the closing \endgroup then closed,
// and everything after the figure ran inside a group that never ended: on a corpus
// paper every \cite after the figure printed its key (`[][]key`). pdflatex prints
// the number whatever precedes the figure.
func TestWrapfigureLeavesNoGroupOpen(t *testing.T) {
	src := `\documentclass{article}\pagestyle{empty}\usepackage{wrapfig}
\begin{document}
\begin{thebibliography}{9}\bibitem{k} Someone.\end{thebibliography}
Some text
\begin{wrapfigure}{r}{0.3\textwidth}\centering FIG\end{wrapfigure}
more text cited \cite{k}.
\end{document}`
	pages, err := CompileToSVGPages([]byte(src), Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, w := range svgWords(t, pages[0]) {
		got[w.text] = true
	}
	if !got["[1]."] && !got["[1]"] {
		t.Errorf("\\cite after a wrapfigure did not resolve to [1]: words %v", got)
	}
}

// \@parboxrestore (latex.ltx:14647-14663, called by \parbox and \@iiiminipage) resets
// \parindent, \parskip, \leftskip, \rightskip, \everypar and sets \linewidth\hsize: the
// outer paragraph parameters do not reach the box's text.
//
// pdflatex (article, \pagestyle{empty}, then \parindent=20pt \parskip=5pt
// \leftskip=10pt \rightskip=7pt) on `\noindent\parbox{100pt}{PA one\par PA two\par
// \hspace*{\linewidth}PZ}` and the same text in a minipage gives (pdftotext xMin, yMin):
//
//	PA 143.731 124.696   PA(2) 143.731 136.651   PZ 243.357 148.606
//	MA 143.731 161.392   MA(2) 143.731 173.347   MZ 243.357 185.302
func TestParboxRestoreResetsTheParagraphParameters(t *testing.T) {
	src := `\documentclass{article}\pagestyle{empty}
\begin{document}
\parindent=20pt \parskip=5pt \leftskip=10pt \rightskip=7pt
\noindent\parbox{100pt}{PA one\par PA two\par\hspace*{\linewidth}PZ}

\noindent\begin{minipage}{100pt}MA one\par MA two\par\hspace*{\linewidth}MZ\end{minipage}
\end{document}`
	pages, err := CompileToSVGPages([]byte(src), Options{})
	if err != nil {
		t.Fatal(err)
	}
	var pa, ma []svgWord
	var pz, mz svgWord
	for _, w := range svgWords(t, pages[0]) {
		switch w.text {
		case "PA":
			pa = append(pa, w)
		case "MA":
			ma = append(ma, w)
		case "PZ":
			pz = w
		case "MZ":
			mz = w
		}
	}
	if len(pa) != 2 || len(ma) != 2 {
		t.Fatalf("PA x%d, MA x%d, want 2 each", len(pa), len(ma))
	}
	near := func(what string, got, want float64) {
		if math.Abs(got-want) > 1.3 {
			t.Errorf("%s = %.3f, pdflatex %.3f", what, got, want)
		}
	}
	near("PA(2).x", pa[1].x, 143.731)
	near("PA(2) - PA", pa[1].y-pa[0].y, 11.955)
	near("PZ.x", pz.x, 243.357)
	near("MA(2).x", ma[1].x, 143.731)
	near("MA(2) - MA", ma[1].y-ma[0].y, 11.955)
	near("MZ.x", mz.x, 243.357)
}

// \@totalleftmargin is part of \@arrayparboxrestore: in an itemize, a \parbox or a
// minipage starts at the item's text and its second paragraph at that same x.
// pdflatex (article, \pagestyle{empty}) gives LA, LA(2), LB and LB(2) at 158.675.
func TestParboxInAListKeepsItsParagraphsAligned(t *testing.T) {
	src := `\documentclass{article}\pagestyle{empty}
\begin{document}
\begin{itemize}\item\parbox{80pt}{LA one\par LA two}\item\begin{minipage}{80pt}LB one\par LB two\end{minipage}\end{itemize}
\end{document}`
	pages, err := CompileToSVGPages([]byte(src), Options{})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, w := range svgWords(t, pages[0]) {
		if w.text == "LA" || w.text == "LB" {
			n++
			if math.Abs(w.x-158.675) > 1.3 {
				t.Errorf("%s at x=%.3f, pdflatex 158.675", w.text, w.x)
			}
		}
	}
	if n != 4 {
		t.Errorf("%d LA/LB words, want 4", n)
	}
}

// wrapfig.sty sets only \hsize for the box (\WF@rapt: \setlength\hsize{#2}, then
// \@parboxrestore): \textwidth and \columnwidth stay the page's. A minipage would set
// them to the box width, so every \includegraphics[width=0.38\textwidth] inside a
// wrapfigure came out 2.5 times too small. A width of 0pt is the natural width of what
// precedes \caption (\wf@caption: \hsize\wd0), not a zero-width box.
//
// pdflatex (article, \pagestyle{empty}, wrapfig): \hbox to 0.5\textwidth{AAA\hfill BBB}
// in a wrapfigure of 100pt puts BBB 150.684pt right of AAA, the same box in a wraptable
// gives DDD 149.027pt right of CCC (\textwidth is 345pt: the hbox is 172.5pt wide); and
// in {r}{0pt} the caption of a 50pt box wraps at 50pt (alpha beta / gamma / delta ep-).
func TestWrapfloatKeepsTheTextWidthAndTakesTheNaturalWidth(t *testing.T) {
	src := `\documentclass{article}\pagestyle{empty}\usepackage{wrapfig}
\begin{document}
Lead text.
\begin{wrapfigure}{r}{100pt}\noindent\hbox to 0.5\textwidth{AAA\hfill BBB}\end{wrapfigure}
\par\bigskip\noindent
\begin{wraptable}{r}{100pt}\noindent\hbox to 0.5\textwidth{CCC\hfill DDD}\end{wraptable}
\par\bigskip\noindent
\begin{wrapfigure}{r}{0pt}\centering\hbox to 50pt{EEE\hfill}\caption{alpha beta gamma delta epsilon zeta}\end{wrapfigure}
\end{document}`
	pages, err := CompileToSVGPages([]byte(src), Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]svgWord{}
	for _, w := range svgWords(t, pages[0]) {
		if _, dup := got[w.text]; !dup {
			got[w.text] = w
		}
	}
	for _, c := range []struct {
		a, b string
		d    float64
	}{{"AAA", "BBB", 150.684}, {"CCC", "DDD", 149.027}} {
		if math.Abs((got[c.b].x-got[c.a].x)-c.d) > 1.3 {
			t.Errorf("%s-%s = %.3f, pdflatex %.3f (\\textwidth must stay the page's inside a wrap float)", c.b, c.a, got[c.b].x-got[c.a].x, c.d)
		}
	}
	// pdflatex breaks "Figure 1: / alpha beta / gamma / delta ep- / silon zeta"; the
	// engine's optimum differs (it hyphenates al-pha), a line-breaker matter outside
	// this test, so only the 50pt measure is asserted: the caption wraps into at least
	// four lines and every word starts within 50pt of the box's left edge.
	if got["zeta"].y-got["Figure"].y < 3*11 {
		t.Errorf("caption of a {0pt} wrapfigure: Figure y=%.3f zeta y=%.3f; pdflatex wraps at the 50pt natural width over five lines", got["Figure"].y, got["zeta"].y)
	}
	for _, w := range []string{"Figure", "beta", "gamma", "delta", "epsilon", "zeta"} {
		if d := got[w].x - got["EEE"].x; d < -1 || d > 50 {
			t.Errorf("%s starts %.1fpt from the box's left edge, outside the 50pt natural width", w, d)
		}
	}
}

// \wf@caption sets \hsize to \wd0 with no cap and no floor. pdflatex (same preamble):
// a {r}{0pt} wrapfigure whose part before \caption is a 500pt box keeps the whole
// caption on one line (Figure 1: alpha ... zeta at one y); with nothing before
// \caption the box is 0pt wide, "Figure 2:" stays on its line and the words follow one
// per line (al- / pha / beta / gamma / delta / ep- / silon / zeta).
func TestWrapfloatNaturalWidthIsNeitherCappedNorFloored(t *testing.T) {
	for _, c := range []struct {
		name, body string
		oneLine    bool
	}{
		{"wide", `\centering\hbox to 500pt{GGG\hfill}`, true},
		{"empty", ``, false},
	} {
		src := `\documentclass{article}\pagestyle{empty}\usepackage{wrapfig}
\begin{document}
Lead text.
\begin{wrapfigure}{r}{0pt}` + c.body + `\caption{alpha beta gamma delta epsilon zeta}\end{wrapfigure}
\end{document}`
		pages, err := CompileToSVGPages([]byte(src), Options{})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]svgWord{}
		for _, w := range svgWords(t, pages[0]) {
			if _, dup := got[w.text]; !dup {
				got[w.text] = w
			}
		}
		same := got["Figure"].y == got["zeta"].y
		if same != c.oneLine {
			t.Errorf("%s: Figure y=%.3f zeta y=%.3f; pdflatex has the caption on one line = %v", c.name, got["Figure"].y, got["zeta"].y, c.oneLine)
		}
		if !c.oneLine && got["beta"].y >= got["gamma"].y {
			t.Errorf("%s: beta y=%.3f gamma y=%.3f; pdflatex sets one word per line", c.name, got["beta"].y, got["gamma"].y)
		}
	}
}

// \gotex@wrapput is the internal tail of a wrapfigure; run on a void box it must not
// take the document down.
func TestWrapputWithoutAWrapfloatIsHarmless(t *testing.T) {
	src := `\documentclass{article}\pagestyle{empty}\usepackage{wrapfig}
\begin{document}
Before \makeatletter\gotex@wrapput\gotex@wfbox\makeatother after
\end{document}`
	var pages []string
	var err error
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Errorf("a bare \\gotex@wrapput panicked: %v", r)
			}
		}()
		pages, err = CompileToSVGPages([]byte(src), Options{})
	}()
	if err != nil || len(pages) == 0 {
		t.Fatalf("no page: %v", err)
	}
	found := false
	for _, w := range svgWords(t, pages[0]) {
		found = found || w.text == "after"
	}
	if !found {
		t.Error("text after a bare \\gotex@wrapput is missing")
	}
}
