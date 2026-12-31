// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// natbib's citation commands are robust: run inside the expansion that precedes a
// case shift, they lost the title from the citation onwards.
func TestACaseChangingHeadingKeepsCitationsWhole(t *testing.T) {
	plain := []string{`\cite{Abc}`, `\citep{Abc}`, `\citet{Abc}`, `\ref{sec:One}`}
	natbib := append([]string{
		`\citealp{Abc}`, `\citealt{Abc}`, `\citenum{Abc}`, `\citeauthor{Abc}`,
		`\citefullauthor{Abc}`, `\citeyear{Abc}`, `\citeyearpar{Abc}`,
		`\Citet{Abc}`, `\Citep{Abc}`, `\Citealt{Abc}`, `\Citealp{Abc}`, `\Citeauthor{Abc}`,
	}, plain...)
	for _, c := range []struct {
		name, preamble string
		commands       []string
	}{
		{"without natbib", "", plain},
		{"with natbib", `\usepackage[numbers]{natbib}`, natbib},
	} {
		for _, style := range []string{`\MakeUppercase`, `\MakeLowercase`} {
			for _, command := range c.commands {
				t.Run(c.name+" "+style+" "+command, func(t *testing.T) {
					got := strings.Join(pageWords(t, `\documentclass{article}`+c.preamble+`\makeatletter
\renewcommand\section{\@startsection{section}{1}{\z@}{12pt}{6pt}{\normalfont`+style+`}}
\makeatother\begin{document}
\section{One}\label{sec:One}
\section{Before `+command+` After}
Body text.
\begin{thebibliography}{9}
\bibitem[Doe(2001)]{Abc} A book.
\end{thebibliography}
\end{document}
`), " ")
					shift := strings.ToUpper
					if style == `\MakeLowercase` {
						shift = strings.ToLower
					}
					for _, want := range []string{shift("Before"), shift("After"), "Body"} {
						if !strings.Contains(got, want) {
							t.Errorf("the page has no %q: %q", want, got)
						}
					}
					if strings.Contains(got, "?") {
						t.Errorf("a key is unresolved: %q", got)
					}
				})
			}
		}
	}
}

// pdflatex prints "ONE declared AND made AND ARG X" for this: a robust command
// is not opened, so the text in its body keeps its case.
func TestACaseShiftLeavesTheBodyOfARobustCommandAlone(t *testing.T) {
	got := strings.Join(pageWords(t, `\documentclass{article}
\DeclareRobustCommand\declared{declared}
\newcommand\made{made}\MakeRobust\made
\newcommand\plain[1]{arg #1}
\begin{document}
\MakeUppercase{one \declared\ and \made\ and \plain{x}}
\end{document}
`), " ")
	for _, want := range []string{"ONE", "declared", "AND", "made", "ARG", "X"} {
		if !strings.Contains(got, want) {
			t.Errorf("the page has no %q: %q", want, got)
		}
	}
}

// A formula handed to \ensuremath keeps its letters.
func TestACaseShiftLeavesEnsuremathAlone(t *testing.T) {
	got := strings.Join(pageWords(t, `\documentclass{article}
\begin{document}
\MakeUppercase{word \protect\ensuremath{qjz} end}
\end{document}
`), "")
	got = strings.ReplaceAll(got, " ", "")
	if !strings.Contains(got, "qjz") || !strings.Contains(got, "END") {
		t.Errorf("the formula changed case: %q", got)
	}
}

// \markright is robust in latex.ltx: run by the expansion that precedes a case
// shift, it emptied the left mark.
func TestMarkrightInACaseChangingArgumentKeepsTheLeftMark(t *testing.T) {
	got := strings.Join(pageWords(t, `\documentclass{article}\pagestyle{myheadings}
\begin{document}
\markboth{leftside}{rightside}
\MakeUppercase{Before\markright{mine} After}

\makeatletter Now [\expandafter\@firstoftwo\@themark] [\expandafter\@secondoftwo\@themark] here.
\end{document}
`), " ")
	// The argument of the robust command is shifted, and it becomes the right mark.
	if !strings.Contains(got, "[leftside] [MINE]") {
		t.Errorf("the marks are wrong: %q", got)
	}
}
