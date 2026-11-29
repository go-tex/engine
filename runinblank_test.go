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

// A run-in heading still pending when the NEXT heading begins is set as a paragraph of
// its own: \@startsection opens with \if@noskipsec \leavevmode \fi (ltsect.dtx), so the
// pending heading is typeset (its \everypar fires) and ended by the \par that follows.
// Without that guard the second heading overwrote \@svsechd and the first one's words
// vanished from the page (2407.16940, two consecutive \paragraph with a blank line).
func TestPendingRunInHeadingIsSetBeforeTheNextHeading(t *testing.T) {
	src := []byte(`\documentclass{article}
\begin{document}
\section{A}
Intro.

\paragraph{FirstHeadingAlone}

\paragraph{SecondHeading} Beta runs in after the second.
\end{document}
`)
	pages, err := CompileToSVGPages(src, Options{})
	if err != nil {
		t.Fatal(err)
	}
	f, ok1 := wordY(pages[0], "FirstHeadingAlone")
	s, ok2 := wordY(pages[0], "SecondHeading")
	b, ok3 := wordY(pages[0], "Beta")
	if !ok1 || !ok2 || !ok3 {
		t.Fatalf("first heading found %v, second %v, text %v: content lost", ok1, ok2, ok3)
	}
	if f == s {
		t.Errorf("the first heading shares baseline %.2f with the second: it must stand alone at its paragraph start", f)
	}
	if s != b {
		t.Errorf("second heading on baseline %.2f, its text on %.2f: not run in", s, b)
	}
}

// \@item and \@trivlist both open with \if@noskipsec \leavevmode \fi (ltlists.dtx:596,
// 940): a run-in heading directly followed by a list keeps its text.
func TestRunInHeadingBeforeAListKeepsItsText(t *testing.T) {
	for name, body := range map[string]string{
		"itemize":   `\begin{itemize}\item ItemWord\end{itemize}`,
		"enumerate": `\begin{enumerate}\item ItemWord\end{enumerate}`,
	} {
		src := []byte(`\documentclass{article}
\begin{document}
\section{A}
Intro.

\paragraph{HeadingBeforeList}
` + body + `
\end{document}
`)
		pages, err := CompileToSVGPages(src, Options{})
		if err != nil {
			t.Fatal(err)
		}
		h, ok1 := wordY(pages[0], "HeadingBeforeList")
		i, ok2 := wordY(pages[0], "ItemWord")
		if !ok1 || !ok2 {
			t.Fatalf("%s: heading found %v, item %v: content lost", name, ok1, ok2)
		}
		if h == i {
			t.Errorf("%s: heading and item share baseline %.2f", name, h)
		}
	}
}
