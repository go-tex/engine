// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"math"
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

// \makebox in a numbered \section title: the short title (#5 of \@gxnum) is
// expanded unprotected, and a \leavevmode at the head of the kernel \makebox
// left "\mb@b" of the picture form behind ("Undefined control sequence \mb@b"
// at the end of the document). pdflatex compiles every one of these.
func TestMakeboxInSectionTitleCompiles(t *testing.T) {
	for _, body := range []string{
		`\section{A \makebox{x} B}`,
		`\section{\makebox{x}}`,
		`\section{A \makebox[10pt]{x}}`,
	} {
		src := `\documentclass{article}\begin{document}` + body + `\end{document}`
		if _, err := CompileToSVGPages([]byte(src), Options{}); err != nil {
			t.Errorf("%s: %v", body, err)
		}
	}
}
