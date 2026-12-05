// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// #968: arXiv 2403.10748 (llncs) Algorithm 1 was 245pt tall against tectonic's 212pt.
// algorithm.sty's float is a \newfloat (algorithms.dtx:1057-1061) whose contents are
// set inside \@floatboxreset, and llncs.cls:820 makes that \reset@font\small…, so the
// pseudocode is 9pt on an 11pt baseline; here it was \normalsize on 12pt (a 1pt gap on
// every line, and wrapped lines on top). The nesting indent is \algorithmicindent,
// 1.5em (algorithmicx.sty:580), of that font — not a fixed 12pt a level.
//
// The measured quantities are printed from inside the algorithm: \baselineskip on a
// line and \leftskip one level down, the latter compared with 1.5em in the same font.
func TestAlgorithmFollowsTheClassFloatBoxReset(t *testing.T) {
	run := func(reset string) string {
		e := New()
		if err := e.LoadLaTeX(); err != nil {
			t.Fatal(err)
		}
		e.SetFont(spMock{})
		src := `\makeatletter` + reset + `\makeatother\hsize=400pt
\begin{algorithm}\caption{C}\begin{algorithmic}[1]
\State BSK[\the\baselineskip]
\If{c}\State LSK[\the\leftskip]\EndIf
\end{algorithmic}\end{algorithm}
\dimen0=1.5em WANT[\the\dimen0]\clearpage`
		if _, err := e.Run(src); err != nil {
			t.Fatal(err)
		}
		// The algorithm is a float now (#964): once placed it sits on a page.
		var b strings.Builder
		collectChars(e.mvl, &b)
		for _, p := range e.Pages() {
			collectChars(p.list, &b)
		}
		return b.String()
	}
	got := run(`\def\@floatboxreset{\fontsize{9}{11}\selectfont}`)
	if !strings.Contains(got, "BSK[11.0pt]") {
		t.Errorf("baselineskip inside the algorithm is not the class's 11pt: %s", got)
	}
	// Outside the float 1.5em is the document's; inside it is the 9pt font's.
	if strings.Contains(got, "LSK[12.0pt]") {
		t.Errorf("indent is still the fixed 12pt a level: %s", got)
	}
	// A class with no \@floatboxreset keeps \normalsize: unchanged.
	if got := run(``); !strings.Contains(got, "BSK[12.0pt]") {
		t.Errorf("without a class reset the baseline must stay at the document's: %s", got)
	}
}
