package engine

import (
	"strings"
	"testing"
)

// A footnote is set at \columnwidth, whatever box or float the \footnote is written
// in: latex.ltx \@footnotetext does \hsize\columnwidth. A minipage states its own
// \columnwidth, so a note written inside one (\@mpfootnotetext) keeps the box width.
// The values are pdflatex's.
func TestFootnoteIsSetAtTheColumnWidth(t *testing.T) {
	src := `\documentclass{article}\usepackage{wrapfig,multicol}
\makeatletter
\newcommand\PR[1]{\typeout{PROBE #1 hs=\the\hsize;}}
\begin{document}
A\footnote{\PR{plain}}

\begin{wrapfigure}{r}{120pt}x\footnote{\PR{wf120}}\caption{c}\end{wrapfigure}
\begin{wrapfigure}{r}{0pt}x\footnote{\PR{wf0}}\caption{c}\end{wrapfigure}

\begin{minipage}{120pt}x\footnote{\PR{mp}}\end{minipage}

\parbox{120pt}{x\footnotemark}\footnotetext{\PR{pbtext}}

\parbox{120pt}{x\footnotetext{\PR{pbin}}}

\begin{multicols}{2}
x\footnote{\PR{mc}}
\end{multicols}

\begin{minipage}{200pt}\begin{multicols}{2}x\footnote{\PR{mcmp}}\end{multicols}\end{minipage}
\end{document}`
	out, _ := runLaTeX(t, src)
	for _, line := range []string{
		"PROBE plain hs=345.0pt;",
		"PROBE wf120 hs=345.0pt;",
		"PROBE wf0 hs=345.0pt;",
		"PROBE mp hs=120.0pt;",
		"PROBE pbtext hs=345.0pt;",
		"PROBE pbin hs=345.0pt;",
		"PROBE mc hs=345.0pt;",
		"PROBE mcmp hs=200.0pt;",
	} {
		if !strings.Contains(out, line) {
			t.Errorf("missing %q (pdflatex value) in %s", line, out)
		}
	}
}

func TestFootnoteInTwoColumnIsSetAtTheColumnWidth(t *testing.T) {
	src := `\documentclass[twocolumn]{article}
\newcommand\PR[1]{\typeout{PROBE #1 hs=\the\hsize;}}
\begin{document}
A\footnote{\PR{tc}}

\begin{minipage}{100pt}x\footnote{\PR{tcmp}}\end{minipage}
\end{document}`
	out, _ := runLaTeX(t, src)
	for _, line := range []string{
		"PROBE tc hs=229.5pt;",
		"PROBE tcmp hs=100.0pt;",
	} {
		if !strings.Contains(out, line) {
			t.Errorf("missing %q (pdflatex value) in %s", line, out)
		}
	}
}
