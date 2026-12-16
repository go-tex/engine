// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"fmt"
	"strings"
	"testing"
)

// fpsepPages sets two [p] figures of 250pt and h2 after 5 lines of a 400pt column and
// returns the page of each.
func fpsepPages(t *testing.T, opts, pre string, h2 int) []int {
	t.Helper()
	return fpsepPagesIn(t, `\documentclass`+opts+`{article}`, pre, h2)
}

func fpsepPagesIn(t *testing.T, classLine, pre string, h2 int) []int {
	t.Helper()
	line := `\noindent\rule{1pt}{10pt}\par `
	doc := classLine + `\setlength{\textheight}{400pt}` + pre +
		`\begin{document}` + strings.Repeat(line, 5) +
		`\begin{figure}[p]\rule{10pt}{250pt}\end{figure}` +
		fmt.Sprintf(`\begin{figure}[p]\rule{10pt}{%dpt}\end{figure}`, h2) +
		strings.Repeat(line, 120)
	got, pages := flatLandings(t, doc, 40)
	var have []int
	for _, h := range []int{250, h2} {
		i := indexOfHeight(got, h)
		if i < 0 {
			t.Fatalf("float %dpt not found: %v", h, got)
		}
		have = append(have, pages[i]+1)
	}
	return have
}

// \@ztryfc adds a later float to the float page while it still fits with \@fpsep between
// (latex.ltx 19190-19230), and \@fpsep is the class's: 8pt in size10.clo, 10pt in size12.clo,
// whatever a preamble sets (go-tex/engine#1033, reviewer note 2). The engine had 8pt written
// into floatplace.go, so a 12pt document and a \@fpsep=20pt document put on one page two
// floats that pdfTeX 3.141592653-2.6-1.40.26 (TeX Live 2025/dev/Debian) parts. pdfTeX,
// \textheight 400pt, a 250pt [p] float and a second [p] float of h2 after 5 lines:
//
//	10pt class          h2 141 (250+8+141=399)      pages 2,2
//	12pt class          h2 141 (250+10+141=401)     pages 2,7   \@fpsep 10pt
//	12pt class          h2 140 (250+10+140=400)     pages 2,2   equality fits
//	\@fpsep=20pt        h2 135 (250+20+135=405)     pages 2,6
//	\@fpsep=20pt        h2 130 (250+20+130=400)     pages 2,2
//
// The emulated revtex4-2 stated no \@fpsep, and a kernel register left at 0pt read as 0pt
// there (the 59-paper A/B moved 2608.02798, a revtex4-2 paper, by a page). The real class
// sets it per size: aps10pt4-2.rtx:129 8pt, aps11pt4-2.rtx:134 and aps12pt4-2.rtx:134
// 10pt, each plus 2fil, and the size is the last option that sets one. pdflatex + revtex4-2
// (TeX Live 2025/dev/Debian) prints \the\@fpsep for each list below.
//
// The emulated revtex places its floats through another path than the article's [p] pages,
// so the test reads the register the placement reads.
func TestFloatPageSeparationOfANativeClassFollowsItsSize(t *testing.T) {
	for _, c := range []struct {
		opts string
		want int // pt
	}{
		{"aps", 8},
		{"reprint,aps", 8},
		{"reprint,onecolumn,aps", 8},
		{"prl", 8},
		{"preprint,aps", 10},
		{"preprint,twocolumn", 10},
		{"aps,12pt", 10},
		{"11pt", 10},
		{"reprint,11pt", 10},
		{"reprint,12pt", 10},
		{"11pt,reprint", 8},
		{"12pt,reprint", 8},
		{"preprint,10pt", 8},
		{"10pt,preprint", 10},
		// the sor society option defaults to 12pt (sor4-2.rtx:577-595)
		{"sor", 10},
		{"sor,aps", 10},
		{"sor,prl", 10},
		{"sor,twocolumn", 10},
		{"sor,11pt", 10},
		{"11pt,sor", 10},
		{"preprint,sor", 10},
		{"aps,sor", 8},
		{"10pt,sor", 8},
		{"sor,10pt", 8},
		{"sor,reprint", 8},
		{"reprint,sor", 8},
		{"sor,preprint,10pt", 8},
		{"sor,reprint,12pt", 10},
	} {
		_, e := runLaTeX(t, `\documentclass[`+c.opts+`]{revtex4-2}\begin{document}x\end{document}`)
		if got := e.fpSep(); got != c.want*unity {
			t.Errorf("[%s]{revtex4-2}: \\@fpsep = %d sp, want %dpt", c.opts, got, c.want)
		}
	}
}

func TestFloatPageSeparationIsTheClassFpsep(t *testing.T) {
	const setSep = `\makeatletter\@fpsep=20pt\makeatother`
	for _, c := range []struct {
		name, opts, pre string
		h2              int
		want            []int
	}{
		{"10pt class", "", "", 141, []int{2, 2}},
		{"12pt class refuses 401", "[12pt]", "", 141, []int{2, 7}},
		{"12pt class admits 400", "[12pt]", "", 140, []int{2, 2}},
		{"fpsep 20pt refuses 405", "", setSep, 135, []int{2, 6}},
		{"fpsep 20pt admits 400", "", setSep, 130, []int{2, 2}},
	} {
		if have := fpsepPages(t, c.opts, c.pre, c.h2); fmt.Sprint(have) != fmt.Sprint(c.want) {
			t.Errorf("%s: floats landed on pages %v, want %v", c.name, have, c.want)
		}
	}
}
