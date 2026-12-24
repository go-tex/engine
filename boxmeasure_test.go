package engine

import (
	"strings"
	"testing"
)

func wantProbes(t *testing.T, src string, lines ...string) {
	t.Helper()
	out, _ := runLaTeX(t, src)
	for _, line := range lines {
		if !strings.Contains(out, line) {
			t.Errorf("missing %q (pdflatex value) in %s", line, out)
		}
	}
}

// geometry.sty:764 sets \textwidth, so a wrapfigure, which narrows \hsize only,
// leaves \textwidth at the geometry value; \newgeometry and \restoregeometry
// (geometry.sty:1118-1144) move it.
func TestGeometrySetsTextwidthSeenInsideWrapfigure(t *testing.T) {
	wantProbes(t, `\documentclass{article}\usepackage{wrapfig}\usepackage[textwidth=400pt]{geometry}
\newcommand\PR[1]{\typeout{PROBE #1 tw=\the\textwidth\space hs=\the\hsize;}}
\begin{document}
\begin{wrapfigure}{r}{120pt}\PR{wf}\caption{c}\end{wrapfigure}
Text\par
\newgeometry{textwidth=300pt}
\begin{wrapfigure}{r}{120pt}\PR{new}\caption{c}\end{wrapfigure}
Text\par
\restoregeometry
\begin{wrapfigure}{r}{120pt}\PR{rest}\caption{c}\end{wrapfigure}
\end{document}`,
		"PROBE wf tw=400.0pt hs=120.0pt;",
		"PROBE new tw=300.0pt hs=120.0pt;",
		"PROBE rest tw=400.0pt hs=120.0pt;",
	)
}

// geometry.sty:1118-1129 \Gm@changelayout sets \columnwidth, which \@footnotetext
// (latex.ltx:13187) makes the footnote's \hsize.
func TestFootnoteWidthFollowsNewGeometry(t *testing.T) {
	wantProbes(t, `\documentclass{article}\usepackage[textwidth=400pt]{geometry}
\newcommand\PR[1]{\typeout{PROBE #1 hs=\the\hsize\space cw=\the\columnwidth;}}
\begin{document}
A\footnote{\PR{pre}}
\newgeometry{textwidth=300pt}
B\footnote{\PR{new}}
\restoregeometry
C\footnote{\PR{rest}}
\end{document}`,
		"PROBE pre hs=400.0pt cw=400.0pt;",
		"PROBE new hs=300.0pt cw=300.0pt;",
		"PROBE rest hs=400.0pt cw=400.0pt;",
	)
}

// \@footnotetext runs \@parboxrestore, whose \linewidth\hsize (latex.ltx:11821)
// gives the note the column width whatever surrounds the \footnote.
func TestFootnoteLinewidthInsideWrapfigure(t *testing.T) {
	const body = `
\newcommand\PR[1]{\typeout{PROBE #1 lw=\the\linewidth;}}
\begin{document}
\begin{wrapfigure}{r}{120pt}x\footnote{\PR{wf}}\PR{after}\caption{c}\end{wrapfigure}
\end{document}`
	wantProbes(t, `\documentclass{article}\usepackage{wrapfig}`+body,
		"PROBE wf lw=345.0pt;", "PROBE after lw=120.0pt;")
	wantProbes(t, `\documentclass[twocolumn]{article}\usepackage{wrapfig}`+body,
		"PROBE wf lw=229.5pt;", "PROBE after lw=120.0pt;")
}

// verbatim closes its own \begin group; multicols' column width must not sit in a
// group that this can close.
func TestMulticolsLinewidthSurvivesVerbatim(t *testing.T) {
	wantProbes(t, `\documentclass{article}\usepackage{multicol}
\newcommand\PR[1]{\typeout{PROBE #1 lw=\the\linewidth\space hs=\the\hsize;}}
\begin{document}
\begin{minipage}{200pt}\begin{multicols}{2}
\begin{verbatim}
x
\end{verbatim}
\PR{mc}
\end{multicols}\PR{after}\end{minipage}
\end{document}`,
		"PROBE mc lw=95.0pt hs=95.0pt;",
		"PROBE after lw=200.0pt hs=200.0pt;",
	)
}

// \@startpbox (latex.ltx:12290) does \setlength\hsize{#1}\@arrayparboxrestore, so a
// p cell states its own \hsize and \linewidth, even inside a wrapfigure{0pt} whose
// \hsize is zero.
func TestParagraphCellSetsItsMeasure(t *testing.T) {
	for _, w := range []string{"0pt", "120pt"} {
		wantProbes(t, `\documentclass{article}\usepackage{wrapfig}
\newcommand\PR[1]{\typeout{PROBE #1 lw=\the\linewidth\space hs=\the\hsize;}}
\begin{document}
\begin{wrapfigure}{r}{`+w+`}\begin{tabular}{p{80pt}}\PR{cell}\begin{minipage}{\hsize}\PR{inner}x\end{minipage}\end{tabular}\caption{c}\end{wrapfigure}
\begin{tabular}{p{80pt}}\PR{plain}x\end{tabular}\PR{after}
\end{document}`,
			"PROBE cell lw=80.0pt hs=80.0pt;",
			"PROBE inner lw=80.0pt hs=80.0pt;",
			"PROBE plain lw=80.0pt hs=80.0pt;",
			"PROBE after lw=345.0pt hs=345.0pt;",
		)
	}
}
