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
