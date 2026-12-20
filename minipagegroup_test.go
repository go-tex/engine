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
