package engine

import "testing"

// A wrapfigure whose minipage holds listings read as tokens leaves a brace unbalanced
// inside the float (one lstnewenvironment body opens it, the next closes it). The
// box's \hsize must not outlive the float: a corpus paper went from 31 to 491 pages
// when the text after it was set one word per line.
func TestWrapfigureWithUnbalancedBraceKeepsTheTextWidth(t *testing.T) {
	src := `\documentclass{article}\usepackage{listings,wrapfig}
\lstnewenvironment{lstdiffminus}[1][]{\lstset{#1}}{}
\lstnewenvironment{lstcont}[1][]{\lstset{#1}}{}
\begin{document}Lead text.
\begin{wrapfigure}{R}{0pt}%
\footnotesize
\begin{minipage}{22.5em}
\begin{lstlisting}[style=number]
machine Node {
\end{lstlisting}
\begin{lstdiffminus}[style=number]
-   if (forMe >= 3) {
\end{lstdiffminus}
\begin{lstcont}[style=number]
      leader = id;
}
\end{lstcont}
\end{minipage}
\caption{Cap}
\end{wrapfigure}

Body body body body body body body body body body body body body body body body body body body body body body body body body body body body body body body body body.
\end{document}`
	pages, err := CompileToSVGPages([]byte(src), Options{Lenient: true})
	if err != nil || len(pages) == 0 {
		t.Fatalf("compile: pages=%d err=%v", len(pages), err)
	}
	lines := map[float64]int{}
	for _, w := range svgWords(t, pages[0]) {
		if w.text == "body" || w.text == "body." {
			lines[w.y]++
		}
	}
	if len(lines) > 6 {
		t.Fatalf("the paragraph after the float is set on %d lines: its \\hsize leaked", len(lines))
	}
}
