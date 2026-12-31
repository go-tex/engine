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

// latex.ltx expands the other robust commands before it shifts: the text of a
// \DeclareRobustCommand or \MakeRobust macro changes case like any other.
func TestACaseShiftReachesTheTextOfARobustCommand(t *testing.T) {
	got := strings.Join(pageWords(t, `\documentclass{article}
\DeclareRobustCommand\declared{Declared}
\newcommand\made{Made}\MakeRobust\made
\begin{document}
\MakeUppercase{\declared\ and \made}
\end{document}
`), " ")
	for _, want := range []string{"DECLARED", "AND", "MADE"} {
		if !strings.Contains(got, want) {
			t.Errorf("the page has no %q: %q", want, got)
		}
	}
}
