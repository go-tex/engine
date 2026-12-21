// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"math"
	"strings"
	"testing"
)

// \framebox[W]{x} is W wide IN TOTAL, frame included. latex.ltx 14571-14585
// (\@iframebox) packs "\kern\fboxsep <content> \kern\fboxsep" to W, then frames it
// with \@frameb@x{\kern-\fboxrule} (14586-14606), whose two \kern-\fboxrule cancel
// the two \vrule@width\fboxrule: the box is W wide, and the content is aligned in
// the W-2\fboxsep between the paddings. The engine added 2(\fboxsep+\fboxrule) to W
// (36.8pt for [30pt]).
//
// pdflatex (TeX Live 2025, article, 10pt, \pagestyle{empty}), pdftotext xMin:
//
//	\framebox[50pt]{AA}BB     AA 151.203  BB 183.582
//	\framebox[50pt][l]{CC}DD  CC 136.757  DD 183.582
//	\framebox[50pt][r]{EE}FF  EE 167.032  FF 183.582
//	\fbox{GG}\framebox[50pt]{HH}II   GG 137.156  HH 173.613  II 205.992
//
// The engine's glyph origin sits about 0.6pt right of pdftotext's xMin.
func TestFrameboxWidthIsTheTotalWidth(t *testing.T) {
	src := `\documentclass{article}\pagestyle{empty}
\begin{document}
\noindent\framebox[50pt]{AA}BB

\noindent\framebox[50pt][l]{CC}DD

\noindent\framebox[50pt][r]{EE}FF

\noindent\fbox{GG}\framebox[50pt]{HH}II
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
		{"AA", 151.203}, {"BB", 183.582},
		{"CC", 136.757}, {"DD", 183.582},
		{"EE", 167.032}, {"FF", 183.582},
		{"GG", 137.156}, {"HH", 173.613}, {"II", 205.992},
	} {
		w, ok := got[c.word]
		if !ok {
			t.Errorf("%s: not on the page", c.word)
			continue
		}
		if math.Abs(w.x-c.x-0.6) > 0.8 {
			t.Errorf("%s at %.3f, pdflatex has %.3f", c.word, w.x, c.x)
		}
	}
}

// \makebox and \framebox in a moving argument. latex.ltx declares both with
// \DeclareRobustCommand; when they were plain macros, \@ifnextchar was expanded
// inside the \write of the title, and the heading either failed ("Undefined
// control sequence \mb@b") or vanished silently. Compiling is not enough: the
// heading must be on the page. Expected text: pdflatex (TeX Live 2025) for the
// \section forms, Tectonic 0.17.0 (same LaTeX kernel) for \framebox[W] in a
// title, \subsection and the captions, the caption standing above "text".
func TestMakeboxInSectionTitleCompiles(t *testing.T) {
	for _, c := range []struct{ body, want string }{
		{`\section{A \makebox{x} B}text`, "1 A x B text"},
		{`\section{\makebox{x}}text`, "1 x text"},
		{`\section{A \makebox[10pt]{x}}text`, "1 A x text"},
		{`\section*{A \makebox{x} B}text`, "A x B text"},
		{`\subsection{A \makebox{x} B}text`, "0.1 A x B text"},
		{`\section{A \protect\makebox{x} B}text`, "1 A x B text"},
		{`\section{A \framebox{x} B}text`, "1 A x B text"},
		{`\section{A \framebox[20pt]{x} B}text`, "1 A x B text"},
		{`\begin{figure}\caption{A \makebox{x} B}\end{figure}text`, "Figure 1: A x B text"},
		{`\begin{figure}\caption{A \makebox[20pt]{x} B}\end{figure}text`, "Figure 1: A x B text"},
		{`\begin{figure}\caption{A \framebox[20pt]{x} B}\end{figure}text`, "Figure 1: A x B text"},
	} {
		src := `\documentclass{article}\pagestyle{empty}\begin{document}` + c.body + `\end{document}`
		pages, err := CompileToSVGPages([]byte(src), Options{})
		if err != nil {
			t.Errorf("%s: %v", c.body, err)
			continue
		}
		var words []string
		for _, w := range svgWords(t, pages[0]) {
			words = append(words, w.text)
		}
		if got := strings.Join(words, " "); got != c.want {
			t.Errorf("%s: page reads %q, pdflatex %q", c.body, got, c.want)
		}
	}
}
