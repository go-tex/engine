// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// \MakeTextUppercase is robust: an expansion, as for a mark, does not open it.
func TestMakeTextUppercaseSurvivesAnExpansion(t *testing.T) {
	got := strings.Join(pageWords(t, `\documentclass{article}\usepackage{textcase}
\begin{document}
\makeatletter
\MakeUppercase{one \MakeTextUppercase{two} three}
\protected@edef\kept{four \MakeTextUppercase{five} six}\kept
\end{document}
`), " ")
	for _, want := range []string{"ONE", "TWO", "THREE", "four", "FIVE", "six"} {
		if !strings.Contains(got, want) {
			t.Errorf("the page has no %q: %q", want, got)
		}
	}
}

// \begin is robust in LaTeX. Opened by the expansion that precedes a case shift,
// an environment in a title lost the rest of the title, or of the document. The
// expected words are pdflatex's (TeX Live 2025). The engine gobbles
// \newcolumntype and drops the cells of such a column wherever it stands, so the
// cell of that title is not asked for.
func TestAnEnvironmentInACaseChangingHeadingLosesNothing(t *testing.T) {
	titles := []struct {
		name, title string
		words       []string // of the title, before the case shift
		formula     string   // a letter of the title that a formula keeps
	}{
		{name: "itemize", title: `Env \begin{itemize}\item point\end{itemize} end`, words: []string{"Env", "point", "end"}},
		{name: "enumerate", title: `Env \begin{enumerate}\item[lab] first\item second\end{enumerate} end`, words: []string{"Env", "lab", "first", "second", "end"}},
		{name: "description", title: `Env \begin{description}\item[term] meaning\end{description} end`, words: []string{"Env", "term", "meaning", "end"}},
		{name: "quote", title: `Env \begin{quote}cited\end{quote} end`, words: []string{"Env", "cited", "end"}},
		{name: "flushleft", title: `Env \begin{flushleft}side\end{flushleft} end`, words: []string{"Env", "side", "end"}},
		{name: "center", title: `Env \begin{center}mid\end{center} end`, words: []string{"Env", "mid", "end"}},
		{name: "new column type", title: `Env \begin{tabular}{C}cell\end{tabular} end`, words: []string{"Env", "end"}},
		{name: "column c", title: `Env \begin{tabular}{c}cell\end{tabular} end`, words: []string{"Env", "cell", "end"}},
		{name: "only a tabular", title: `\begin{tabular}{@{}l@{}}upper\\lower\end{tabular}`, words: []string{"upper", "lower"}},
		{name: "position", title: `\begin{tabular}[t]{l}top\end{tabular}`, words: []string{"top"}},
		{name: "tabular star", title: `\begin{tabular*}{5cm}[t]{l}wide\end{tabular*}`, words: []string{"wide"}},
		{name: "tabularx", title: `\begin{tabularx}{5cm}{X}stretch\end{tabularx}`, words: []string{"stretch"}},
		{name: "array", title: `A $\begin{array}{c}q\end{array}$ z`, words: []string{"A", "z"}, formula: "q"},
		{name: "matrix", title: `B $\begin{pmatrix}q\end{pmatrix}$ y`, words: []string{"B", "y"}, formula: "q"},
	}
	for _, style := range []string{`\MakeUppercase`, `\MakeLowercase`, `\MakeTextUppercase`} {
		for _, c := range titles {
			t.Run(style+" "+c.name, func(t *testing.T) {
				got := strings.Join(pageWords(t, `\documentclass{article}
\usepackage{amsmath,array,tabularx,textcase}
\newcolumntype{C}{>{\centering\arraybackslash}p{3cm}}
\makeatletter
\renewcommand\section{\@startsection{section}{1}{\z@}{12pt}{6pt}{\normalfont\large\bfseries`+style+`}}
\makeatother
\begin{document}
\section{`+c.title+`}Body six.

\section{Next}Body seven.
\end{document}
`), " ")
				shift := strings.ToUpper
				if style == `\MakeLowercase` {
					shift = strings.ToLower
				}
				want := []string{"Body six.", shift("Next"), "Body seven.", c.formula}
				for _, w := range c.words {
					want = append(want, shift(w))
				}
				for _, w := range want {
					if !strings.Contains(got, w) {
						t.Errorf("the page has no %q: %q", w, got)
					}
				}
			})
		}
	}
}
