// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import "testing"

// setspace.sty:516-531: \spacing is \par\begingroup\setstretch{#1}, and
// \restore@spacing, the end of the environment, is
//
//	\par \vskip\parskip \vskip\baselineskip \endgroup \vskip-\parskip \vskip-\baselineskip
//
// so the environment ends the open paragraph at both ends, and the glue after it
// is the baselineskip of the group (stretched) taken back at the outer one. The
// engine issued no \par, so text that runs into \begin{spacing} or \end{spacing}
// stayed single-spaced, and it put no glue after the environment.
//
// pdfTeX 1.40.26 (TeX Live 2025, offload-ccdps-4), article 10pt + setspace,
//
//	\noindent Aaaa one\begin{spacing}{2}Bbbb two\par Cccc three\end{spacing}Dddd four\par
//	Eeee five\par Ffff six
//
// pdftotext -bbox yMin of the six lines: 127.850956 151.760956 175.671956 199.581956
// 211.536956 223.491956, that is gaps 23.910 23.911 23.910 11.955 11.955.
func TestSpacingEnvironmentEndsTheParagraphAndLeavesItsGap(t *testing.T) {
	src := `\documentclass{article}\usepackage{setspace}\begin{document}\noindent
Aaaa one\begin{spacing}{2}Bbbb two\par Cccc three\end{spacing}Dddd four\par Eeee five\par Ffff six\end{document}`
	pages, err := CompileToSVGPages([]byte(src), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 {
		t.Fatalf("%d pages, want 1", len(pages))
	}
	ys := baselineYs(t, pages[0])
	// The SVG is in TeX points (pdftotext's big points x 72.27/72): 24pt and 12pt.
	want := []float64{24, 24, 24, 12, 12}
	if len(ys) < len(want)+1 { // the page number's baseline follows the six lines
		t.Fatalf("%d baselines %v, want %d", len(ys), ys, len(want)+1)
	}
	for i, w := range want {
		if got := ys[i+1] - ys[i]; got < w-0.02 || got > w+0.02 {
			t.Errorf("gap %d = %.3fpt, want %.3f (baselines %v)", i+1, got, w, ys)
		}
	}
}

// The gap after the environment on its own, \par on both sides so only the glue
// of \restore@spacing is measured. pdfTeX 1.40.26, 12pt report + setspace,
//
//	\noindent Aaaa one\par\begin{spacing}{2}Bbbb two\par\end{spacing}\noindent Cccc three\par
//	\noindent Dddd four
//
// pdftotext -bbox yMin: 129.457091 158.348091 187.240091 201.686091, gaps 28.891
// 28.892 14.446 (29.0pt, 29.0pt, 14.5pt). The engine had 14.5pt after the environment.
func TestSpacingEnvironmentGapAfterIt(t *testing.T) {
	src := `\documentclass[12pt]{report}\usepackage{setspace}\begin{document}\noindent
Aaaa one\par\begin{spacing}{2}Bbbb two\par\end{spacing}\noindent Cccc three\par\noindent Dddd four\end{document}`
	pages, err := CompileToSVGPages([]byte(src), Options{})
	if err != nil {
		t.Fatal(err)
	}
	ys := baselineYs(t, pages[0])
	want := []float64{29, 29, 14.5}
	if len(ys) < len(want)+1 {
		t.Fatalf("%d baselines %v", len(ys), ys)
	}
	for i, w := range want {
		if got := ys[i+1] - ys[i]; got < w-0.02 || got > w+0.02 {
			t.Errorf("gap %d = %.3fpt, want %.3f (baselines %v)", i+1, got, w, ys)
		}
	}
}
