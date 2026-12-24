// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import "testing"

// A wrapfigure is one unbreakable box. After a heading (\nobreak) under a top float
// there is no breakpoint left before it, so the box ran off the foot of the page and
// its caption was lost (2406.13839). The page must be able to break before the box.
func TestWrapfigureThatDoesNotFitGoesToTheNextPage(t *testing.T) {
	src := `\documentclass{article}\pagestyle{empty}\usepackage{wrapfig}
\begin{document}
\begin{wrapfigure}{r}{0.5\linewidth}\rule{1pt}{10pt}\end{wrapfigure}
Lead text.
\newpage
\begin{figure}[t]\rule{1pt}{0.5\textheight}\end{figure}
\section{Heading}
\begin{wrapfigure}{r}{0.5\linewidth}\rule{1pt}{0.6\textheight}\caption{zulu}\end{wrapfigure}
Trailing text.
\end{document}`
	pages, err := CompileToSVGPages([]byte(src), Options{})
	if err != nil {
		t.Fatal(err)
	}
	// US letter is 792bp high and article's text ends well above 700.
	const foot = 700.0
	found := false
	for i, p := range pages {
		for _, w := range svgWords(t, p) {
			if w.text != "zulu" {
				continue
			}
			found = true
			if w.y > foot {
				t.Errorf("page %d: the caption is at y=%.1f, below the text block (%.0f)", i+1, w.y, foot)
			}
		}
	}
	if !found {
		t.Error("the second wrapfigure's caption was not output")
	}
}

// \vspace{-10mm} at the top of a wrapfigure pulls it up beside the preceding text in
// LaTeX. Here the box is a block of its own, so it was drawn over the heading above
// (2407.16940).
func TestWrapfigureNegativeVspaceDoesNotOverlapTheHeading(t *testing.T) {
	src := `\documentclass{article}\pagestyle{empty}\usepackage{wrapfig}
\begin{document}
\section{Heading}
\begin{wrapfigure}{r}{0.5\linewidth}\centering\vspace{-20mm}kilo\end{wrapfigure}
Trailing text.
\end{document}`
	pages, err := CompileToSVGPages([]byte(src), Options{})
	if err != nil {
		t.Fatal(err)
	}
	var head, body float64
	for _, w := range svgWords(t, pages[0]) {
		switch w.text {
		case "Heading":
			head = w.y
		case "kilo":
			body = w.y
		}
	}
	if head == 0 || body == 0 || body <= head {
		t.Errorf("heading baseline y=%.1f, wrapfigure text y=%.1f: want the text below", head, body)
	}
}
