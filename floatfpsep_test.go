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
		// prl is a journal, not a society (reviewer of #1037)
		{"prl,sor", 10},
		{"prb,sor", 10},
		{"pra,sor", 10},
		// aip and aapm default to 12pt like sor (aip4-2.rtx, aapm4-2.rtx)
		{"aip", 10},
		{"aip,jcp", 10},
		{"aapm", 10},
		{"aip,preprint", 10},
		{"aip,reprint", 8},
		{"aip,10pt", 8},
		{"aip,11pt", 10},
		{"11pt,aip", 10},
		{"aip,sor", 10},
		{"sor,aip", 10},
		{"aapm,sor", 10},
		{"jcp", 8},
		{"rmp", 8},
	} {
		_, e := runLaTeX(t, `\documentclass[`+c.opts+`]{revtex4-2}\begin{document}x\end{document}`)
		if got := e.fpSep(); got != c.want*unity {
			t.Errorf("[%s]{revtex4-2}: \\@fpsep = %d sp, want %dpt", c.opts, got, c.want)
		}
		// revtex4-2.cls:6474-6482: every option list leaves the same fractions
		for _, f := range []struct {
			name string
			want float64
		}{
			{"topfraction", .9}, {"bottomfraction", .9}, {"textfraction", .1},
			{"floatpagefraction", .9}, {"dbltopfraction", .9}, {"dblfloatpagefraction", .9},
		} {
			if got := e.floatFraction(f.name, -1); got != f.want {
				t.Errorf("[%s]{revtex4-2}: \\%s = %v, want %v", c.opts, f.name, got, f.want)
			}
		}
	}
}

// The society defaults depend on the class version (pdflatex, TeX Live 2025/dev/Debian):
// there is no sor4-1.rtx, so revtex4-1 [sor] stays at 8pt where revtex4-2 gives 10 (the
// v0.334.4 candidate had moved it to 10); revtex4 has neither sor nor an aip default. The
// fractions are the same .9/.9/.1/.9/.9/.9 in all three classes.
func TestFloatPageSeparationOfRevtexFollowsTheClassVersion(t *testing.T) {
	for _, c := range []struct {
		class, opts string
		want        int
	}{
		{"revtex4-1", "sor", 8},
		{"revtex4-1", "prl,sor", 8},
		{"revtex4-1", "aip", 10},
		{"revtex4-1", "aip,jcp", 10},
		{"revtex4-1", "aip,reprint", 8},
		{"revtex4-1", "aps", 8},
		{"revtex4-1", "prl", 8},
		{"revtex4-1", "reprint", 8},
		{"revtex4-1", "preprint", 10},
		{"revtex4-1", "reprint,11pt", 10},
		{"revtex4-1", "11pt,reprint", 8},
		{"revtex4", "sor", 8},
		{"revtex4", "aip", 8},
		{"revtex4", "aps", 8},
		{"revtex4", "preprint", 10},
		{"revtex4", "11pt,reprint", 10},
		{"revtex4", "reprint,11pt", 10},
		{"revtex4", "12pt,reprint", 10},
		{"revtex4", "reprint,12pt", 10},
		{"revtex4", "11pt", 10},
		{"revtex4", "preprint,10pt", 8},
		{"revtex4", "10pt,preprint", 8},
		{"revtex4", "reprint,preprint", 10},
		{"revtex4", "preprint,reprint", 10},
	} {
		_, e := runLaTeX(t, `\documentclass[`+c.opts+`]{`+c.class+`}\begin{document}x\end{document}`)
		if got := e.fpSep(); got != c.want*unity {
			t.Errorf("[%s]{%s}: \\@fpsep = %d sp, want %dpt", c.opts, c.class, got, c.want)
		}
		if got := e.floatFraction("floatpagefraction", -1); got != .9 {
			t.Errorf("[%s]{%s}: \\floatpagefraction = %v, want .9", c.opts, c.class, got)
		}
	}
}

// elsarticle's journal types (1p/3p/5p) never load article's size file, which is where
// \@fpsep is set; pdflatex gives 10pt at 12pt and 8pt otherwise.
func TestElsarticleJournalTypeKeepsTheSizesFloatPageSeparation(t *testing.T) {
	for _, c := range []struct {
		opts string
		want int
	}{
		{"5p,12pt", 10}, {"12pt,5p", 10}, {"1p,12pt", 10}, {"3p,12pt", 10},
		{"5p,12pt,11pt", 10}, {"5p,11pt,12pt", 10}, {"preprint,12pt", 10},
		{"5p", 8}, {"5p,10pt", 8}, {"5p,11pt", 8}, {"3p,11pt", 8},
	} {
		_, e := runLaTeX(t, `\documentclass[`+c.opts+`]{elsarticle}\begin{document}x\end{document}`)
		if got := e.fpSep(); got != c.want*unity {
			t.Errorf("[%s]{elsarticle}: \\@fpsep = %d sp, want %dpt", c.opts, got, c.want)
		}
	}
}

// article-style classes keep the LARGEST declared size, not the last: pdflatex (TeX Live
// 2025/dev/Debian) prints \@fpsep 10pt for [12pt,11pt], [11pt,12pt], [10pt,12pt] and
// [12pt,10pt] alike, and 8pt for [11pt,10pt] and [10pt,11pt], in article and in elsarticle
// with or without a journal type (go-tex/engine#281 follow-up).
func TestArticleStyleClassKeepsTheLargestDeclaredSize(t *testing.T) {
	for _, class := range []string{"article", "elsarticle"} {
		for _, c := range []struct {
			opts string
			want int
		}{
			{"12pt,11pt", 10}, {"11pt,12pt", 10}, {"10pt,12pt", 10}, {"12pt,10pt", 10},
			{"11pt,10pt", 8}, {"10pt,11pt", 8}, {"12pt,11pt,10pt", 10},
			{"10pt,11pt,12pt", 10}, {"12pt", 10}, {"11pt", 8},
			{"5p,12pt,11pt", 10}, {"5p,11pt,12pt", 10}, {"5p,12pt,10pt", 10},
			{"5p,10pt,12pt", 10}, {"3p,11pt,12pt", 10}, {"preprint,12pt,11pt", 10},
			{"preprint,11pt,12pt", 10}, {"review,12pt,11pt", 10},
		} {
			_, e := runLaTeX(t, `\documentclass[`+c.opts+`]{`+class+`}\begin{document}x\end{document}`)
			if got := e.fpSep(); got != c.want*unity {
				t.Errorf("[%s]{%s}: \\@fpsep = %d sp, want %dpt", c.opts, class, got, c.want)
			}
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
