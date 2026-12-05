// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// ⭐ \bibliographystyle MUST REACH THE .aux, because natbib learns its brackets there.
//
// gotex:reference tectonic 0.17.0
//
//	\usepackage{natbib} ... \bibliographystyle{plainnat}
//	  \citep{k}  ->  "[Cosgrove, 1987]"   \citet{k} ->  "Cosgrove [1987]"
//	  (without \bibliographystyle: "(Cosgrove, 1987)" / "Cosgrove (1987)")
//
// LaTeX's \bibliographystyle writes \bibstyle{plainnat} to the .aux; the next pass
// replays it before \begin{document}, where natbib.sty:232 maps plainnat to square
// brackets. The engine accepted the command and wrote nothing, so every plainnat
// document printed ROUND brackets: wider citations, different line breaks, and a
// float that fell on another page (corpus paper 2204.01369, 25 pages against the
// reference's 26, from page 4 on).
func TestBibliographyStyleReachesNatbibThroughTheAux(t *testing.T) {
	const src = `\documentclass{article}
\usepackage{natbib}
\begin{document}
A \citep{k}. B \citet{k}.
\begin{thebibliography}{1}
\bibitem[Cosgrove(1987)]{k} Cosgrove.
\end{thebibliography}
\bibliographystyle{plainnat}
\end{document}`
	// compile(), not Run(): the style is replayed from the .aux of the first pass.
	ce, err := compile([]byte(src), Options{Lenient: true})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	page := pageText(ce)
	t.Logf("page text: %q", page)
	if strings.Contains(page, `\immediate`) {
		t.Fatalf("the .aux write was typeset instead of executed: %q", page)
	}
	if !strings.Contains(page, "[Cosgrove,1987]") && !strings.Contains(page, "[Cosgrove, 1987]") {
		t.Errorf("\\citep under plainnat is not in square brackets: %q", page)
	}
	if strings.Contains(page, "(Cosgrove") {
		t.Errorf("round brackets survived \\bibliographystyle{plainnat}: %q", page)
	}
}
