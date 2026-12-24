package engine

import (
	"strings"
	"testing"
)

// A \global assignment made inside a box environment survives it, as in
// pdflatex: the outer measure is restored from TeX's save stack, not by Go.
func TestGlobalLinewidthSurvivesMulticols(t *testing.T) {
	wantProbes(t, `\documentclass{article}\usepackage{multicol}
\newcommand\PR[1]{\typeout{PROBE #1 lw=\the\linewidth;}}
\begin{document}
\begin{multicols}{2}x \global\linewidth=33pt \end{multicols}\PR{after}
\end{document}`,
		"PROBE after lw=33.0pt;")
}

func TestGlobalColumnwidthSurvivesMinipage(t *testing.T) {
	wantProbes(t, `\documentclass{article}
\newcommand\PR[1]{\typeout{PROBE #1 cw=\the\columnwidth;}}
\begin{document}
\begin{minipage}{200pt}x \global\columnwidth=33pt \end{minipage}\PR{after}
\end{document}`,
		"PROBE after cw=33.0pt;")
}

// verbatim in a collected body (multicols reads its body up front) must not read
// on into the source that follows the environment.
func TestVerbatimInMulticolsDoesNotEatTheDocument(t *testing.T) {
	out, _ := runLaTeX(t, `\documentclass{article}\usepackage{multicol}
\begin{document}
\begin{multicols}{2}
\begin{verbatim}
x
\end{verbatim}
\end{multicols}
\typeout{PROBE reached}
\begin{verbatim}
later
\end{verbatim}
\end{document}`)
	if !strings.Contains(out, "PROBE reached") {
		t.Errorf("the source after multicols was read as verbatim: %s", out)
	}
}
