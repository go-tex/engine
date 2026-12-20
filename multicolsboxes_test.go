package engine

import "testing"

// \linewidth inside multicols is the column width, whatever box or float surrounds
// the environment, and the box's own width is back when the environment ends. A
// \global\linewidth set inside a box survives the box. The values are pdflatex's.
func TestMulticolsInsideBoxesSetsLinewidth(t *testing.T) {
	src := `\documentclass{article}\usepackage{multicol,wrapfig}
\makeatletter
\newcommand\PR[1]{\typeout{PROBE #1 lw=\the\linewidth\space hs=\the\hsize;}}
\begin{document}
\begin{minipage}{200pt}\begin{multicols}{2}\PR{mp}\end{multicols}\PR{mpafter}\end{minipage}
\parbox{200pt}{\begin{multicols}{2}\PR{pb}\end{multicols}\PR{pbafter}}
\begin{minipage}{\textwidth}\begin{multicols}{2}\PR{mpfull}\end{multicols}\end{minipage}
\begin{minipage}{300pt}\begin{minipage}{200pt}\begin{multicols}{2}\PR{nest}\end{multicols}\PR{nestafter}\end{minipage}\end{minipage}
\begin{wrapfigure}{r}{200pt}\begin{multicols}{2}\PR{wf}\end{multicols}\PR{wfafter}\caption{c}\end{wrapfigure}
\begin{minipage}{200pt}\global\linewidth=33pt\end{minipage}\PR{glob}
\parbox{200pt}{\global\linewidth=44pt}\PR{globpb}
\end{document}`
	out, _ := runLaTeX(t, src)
	for _, line := range []string{
		"PROBE mp lw=95.0pt hs=95.0pt;",
		"PROBE mpafter lw=200.0pt hs=200.0pt;",
		"PROBE pb lw=95.0pt hs=95.0pt;",
		"PROBE pbafter lw=200.0pt hs=200.0pt;",
		"PROBE mpfull lw=167.5pt hs=167.5pt;",
		"PROBE nest lw=95.0pt hs=95.0pt;",
		"PROBE nestafter lw=200.0pt hs=200.0pt;",
		"PROBE wf lw=95.0pt hs=95.0pt;",
		"PROBE wfafter lw=200.0pt hs=200.0pt;",
		"PROBE glob lw=33.0pt hs=345.0pt;",
		"PROBE globpb lw=44.0pt hs=345.0pt;",
	} {
		if !containsStr(out, line) {
			t.Errorf("missing %q (pdflatex value)", line)
		}
	}
}
