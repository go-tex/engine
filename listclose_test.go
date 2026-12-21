// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// ⛔ A class that defines \itemize through \list but keeps the kernel's \enditemize
// (ceurart does) leaked one group per list: latex.ltx's \enditemize is \endlist,
// which closes what \list opened, and the engine's own closed only its own list.
// \@itemdepth stayed raised, so from the second list on the label was the
// second-level "–" instead of "•" (2508.00738, 2508.00749). pdflatex prints "•"
// for all three lists.
func TestListsOpenedThroughListAreClosedByTheKernelEnd(t *testing.T) {
	for _, env := range []string{"itemize", "enumerate"} {
		var def, want string
		switch env {
		case "itemize":
			def = `\def\itemize{\advance\@itemdepth\@ne
  \edef\@itemitem{labelitem\romannumeral\the\@itemdepth}%
  \expandafter\list\csname\@itemitem\endcsname{\def\makelabel##1{\hss\llap{##1}}}}`
			want = "\u2022"
		case "enumerate":
			def = `\def\enumerate{\advance\@enumdepth\@ne
  \edef\@enumctr{enum\romannumeral\the\@enumdepth}%
  \expandafter\list\csname label\@enumctr\endcsname{\usecounter{enumi}\def\makelabel##1{\hss\llap{##1}}}}`
			want = "1."
		}
		list := `\begin{` + env + `}\item Alfa\end{` + env + `}`
		e := runEI(t, `\documentclass{article}\makeatletter`+def+`\makeatother\begin{document}`+
			list+list+list+`\end{document}`)
		got := treeText(e)
		if n := strings.Count(got, want); n != 3 {
			t.Errorf("%s: %q printed %d times in three lists, want 3 (pdflatex): %q", env, want, n, got)
		}
		if env == "itemize" && strings.Contains(got, "\u2013") {
			t.Errorf("%s: the second-level bullet leaked into a top-level list: %q", env, got)
		}
	}
}

// ⛔ [itemsep=0pt,parsep=0pt] left \parsep alone: the key was ignored, and the gap
// between items was 15.94 where pdflatex has 11.96 (the same as nosep).
func TestParsepKeyIsHonoured(t *testing.T) {
	gap := func(opt string) int {
		e := runEI(t, `\documentclass{article}\begin{document}\begin{itemize}`+opt+
			`\item Alfa\item Bravo\end{itemize}\end{document}`)
		return glueBefore(e.mvl, 2)
	}
	def, nosep := gap(``), gap(`[nosep]`)
	both := gap(`[itemsep=0pt,parsep=0pt]`)
	if both != nosep {
		t.Errorf("[itemsep=0pt,parsep=0pt]: glue before item 2 %.2fpt, want %.2fpt (as nosep, "+
			"pdflatex's 11.96pt baseline distance)", spToPt(both), spToPt(nosep))
	}
	if def == nosep {
		t.Errorf("control: default and nosep give the same %.2fpt; the row cannot tell", spToPt(def))
	}
	if only := gap(`[parsep=0pt]`); only != gap(`[itemsep=\itemsep,parsep=0pt]`) {
		t.Errorf("parsep=0pt alone and with an explicit itemsep differ")
	}
}

// ⛔ A list closes the way ITS OPENER said, not the way the current \itemize looks.
// \enditemize used to compare \itemize with the kernel's copy, so any wrapper of the
// opener (\renewcommand{\itemize}{\olditemize...}, \renewenvironment, \appto) sent the
// kernel's list to \endlist: the gap after the list was 11.96pt where pdflatex has
// 19.93pt, and the outer item of a nested enumerate printed as a bullet.
func TestWrappedListOpenersStillCloseTheKernelList(t *testing.T) {
	wrappers := map[string]string{
		"renewcommand": `\let\olditemize\itemize\let\endolditemize\enditemize
\renewcommand{\itemize}{\olditemize\setlength{\itemsep}{0pt}}`,
		"renewenvironment": `\let\olditemize\itemize\let\endolditemize\enditemize
\renewenvironment{itemize}{\olditemize\setlength{\itemsep}{0pt}}{\endolditemize}`,
		"appto": `\usepackage{etoolbox}\appto\itemize{\setlength{\itemsep}{0pt}}`,
	}
	doc := func(pre string) *Engine {
		return runEI(t, `\documentclass{article}`+pre+`\begin{document}Intro.

\begin{itemize}\item Alfa\end{itemize}Charlie.\end{document}`)
	}
	want := glueBefore(doc("").mvl, 3)
	if want <= 0 {
		t.Fatalf("control: the plain list leaves %.2fpt after it", spToPt(want))
	}
	for name, pre := range wrappers {
		if got := glueBefore(doc(pre).mvl, 3); got != want {
			t.Errorf("%s: glue after the list %.2fpt, want the plain list's %.2fpt (an identity wrapper changes nothing in pdflatex)", name, spToPt(got), spToPt(want))
		}
	}
}

func TestWrappedEnumerateKeepsTheOuterLabelOfANestedList(t *testing.T) {
	e := runEI(t, `\documentclass{article}\let\oldenumerate\enumerate\let\endoldenumerate\endenumerate
\renewcommand{\enumerate}{\oldenumerate\setlength{\itemsep}{0pt}}
\begin{document}\begin{enumerate}\item A \begin{enumerate}\item a\end{enumerate}\item B\end{enumerate}\end{document}`)
	got := treeText(e)
	if !strings.Contains(got, "2.") || strings.Contains(got, "\u2022") {
		t.Errorf("outer label of item B lost: %q (pdflatex prints 1. (a) 2.)", got)
	}
}
