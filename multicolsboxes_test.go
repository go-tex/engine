package engine

import "testing"

// A multicols body that begins with an environment, or with a macro that expands to
// "[", is still inside the columns: the environment's group opens after multicols'.
// The values are pdflatex's.
func TestMulticolsBodyOpeningWithAnEnvironment(t *testing.T) {
	src := `\documentclass{article}\usepackage{multicol}
\makeatletter
\newcommand\PR[1]{\typeout{PROBE #1 lw=\the\linewidth\space hs=\the\hsize;}}
\def\optmac{[pre]}
\begin{document}
\begin{minipage}{200pt}\begin{multicols}{2}\begin{center}\PR{center}\end{center}\end{multicols}\PR{centerafter}\end{minipage}
\begin{minipage}{200pt}\begin{multicols}{2}\begin{itemize}\item x\end{itemize}\PR{itemize}\end{multicols}\PR{itemizeafter}\end{minipage}
\begin{minipage}{200pt}\begin{multicols}{2}\begin{quote}\PR{quote}\end{quote}\end{multicols}\PR{quoteafter}\end{minipage}
\begin{minipage}{200pt}\begin{multicols}{2}\begin{equation}x\end{equation}\PR{equation}\end{multicols}\PR{equationafter}\end{minipage}
\begin{minipage}{200pt}\begin{multicols}{2}\begin{multicols}{2}\PR{nestmc}\end{multicols}\end{multicols}\PR{nestmcafter}\end{minipage}
\begin{minipage}{200pt}\begin{multicols}{2}\optmac\PR{macro}\end{multicols}\PR{macroafter}\end{minipage}
\end{document}`
	out, _ := runLaTeX(t, src)
	for _, line := range []string{
		"PROBE center lw=95.0pt hs=95.0pt;",
		"PROBE centerafter lw=200.0pt hs=200.0pt;",
		"PROBE itemize lw=95.0pt hs=95.0pt;",
		"PROBE itemizeafter lw=200.0pt hs=200.0pt;",
		"PROBE quote lw=45.0pt hs=95.0pt;",
		"PROBE quoteafter lw=200.0pt hs=200.0pt;",
		"PROBE equation lw=95.0pt hs=95.0pt;",
		"PROBE equationafter lw=200.0pt hs=200.0pt;",
		"PROBE nestmc lw=42.5pt hs=42.5pt;",
		"PROBE nestmcafter lw=200.0pt hs=200.0pt;",
		"PROBE macro lw=95.0pt hs=95.0pt;",
		"PROBE macroafter lw=200.0pt hs=200.0pt;",
	} {
		if !containsStr(out, line) {
			t.Errorf("missing %q (pdflatex value) in %s", line, out)
		}
	}
}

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
