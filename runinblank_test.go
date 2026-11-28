// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import "testing"

// A run-in heading followed by a BLANK LINE still runs in. ltsect.dtx:495-509 sets
// \@noskipsec and lets the next paragraph's \everypar set the heading in place of the
// indent box, so the \par of the blank line (a no-op in vertical mode) changes nothing.
// \@gxhead set the heading at once instead, and the blank line then ended its paragraph:
// "RBF Interpolation" stood alone on a line with its text below it, one line lost per
// run-in heading (2403.10748: +1 page against tectonic).
func TestRunInHeadingSurvivesABlankLineAfterIt(t *testing.T) {
	src := []byte(`\documentclass{article}
\begin{document}
\section{A}
Intro.

\paragraph{Heading}

Alpha after the heading.

\paragraph{Second}
Beta without a blank line.
\end{document}
`)
	pages, err := CompileToSVGPages(src, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{"Heading", "Alpha"}, {"Second", "Beta"}} {
		h, ok1 := wordY(pages[0], pair[0])
		x, ok2 := wordY(pages[0], pair[1])
		if !ok1 || !ok2 {
			t.Fatalf("%q found %v, %q found %v: a heading or its text is missing", pair[0], ok1, pair[1], ok2)
		}
		if h != x {
			t.Errorf("%q is on baseline %.2f, the text after it on %.2f: not run in", pair[0], h, x)
		}
	}
}
