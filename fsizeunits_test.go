// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

func fsizeText(t *testing.T, src string) string {
	t.Helper()
	e, err := compile([]byte(src), Options{Lenient: true, Size: 10})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return stripSVGTags(strings.Join(e.RenderPages(e.renderMargin(0)), ""))
}

// \f@size is a BARE NUMBER in pt whatever unit the class wrote: \set@fontsize runs
// `\@defaultunits\@tempdimb#2pt\relax\@nnil \edef\f@size{\strip@pt\@tempdimb}`
// (latex.ltx:11032-11034, \strip@pt at 10078-10084). IEEEtran's compsoc option states
// its sizes in bp (`\@setfontsize\normalsize{10bp}{11.2bp}`), and IEEEtran.cls:1043
// then reads `\f@size pt`: with "10bp" in \f@size that typeset "ptpt…" before the
// first line. 10bp is 10.03749pt, which pdflatex prints.
func TestFontSizeIsABareNumberInPoints(t *testing.T) {
	text := fsizeText(t, `\documentclass{article}\makeatletter\begin{document}`+
		`\@setfontsize\normalsize{10bp}{11.2bp}[SIZE=\f@size]\end{document}`)
	if !strings.Contains(text, "SIZE=10.03749") {
		t.Errorf(`\f@size should read 10.03749 (pdflatex); the page reads %q`, firstN(text, 120))
	}
}

// \columnsep is a \newdimen in LaTeX, so `\advance\textwidth by \columnsep` adds it.
// Unread, the name stayed in the input and RAN as an assignment that swallowed the
// next macro's leading register, leaving that macro's "0pt" on the page: IEEEtran
// compsoc (`\advance\textwidth by \columnsep` then `\IEEEsetsidemargin{c}{0pt}`)
// shipped a 2-page "Hello world" where pdflatex ships 1.
func TestAdvanceByColumnsepReadsIt(t *testing.T) {
	text := fsizeText(t, `\documentclass{article}\makeatletter\newdimen\tmpd`+
		`\def\foo#1{\tmpd #1\relax}`+
		`\columnsep 12bp \textwidth 7in \advance\textwidth by \columnsep`+
		`\foo{0pt}\begin{document}HELLO\end{document}`)
	if strings.Contains(text, "0pt") {
		t.Errorf(`"0pt" leaked onto the page: %q`, firstN(text, 120))
	}
	if !strings.Contains(text, "HELLO") {
		t.Errorf("body text missing: %q", firstN(text, 120))
	}
}

// Both sides of scanDimenValue's control-sequence guard: a name that reads as a
// dimension (\columnsep, \columnseprule) and a literal that does not start with one.
func TestDimenFromNameAndFromLiteral(t *testing.T) {
	text := fsizeText(t, `\documentclass{article}\makeatletter\begin{document}`+
		`\columnsep 12pt \columnseprule 0.5pt \textwidth 7pt `+
		`\dimen0=\columnsep \dimen1=3pt \dimen2=\columnseprule `+
		`\advance\textwidth by \columnsep `+
		`[A=\the\dimen0][B=\the\dimen1][C=\the\dimen2][D=\the\textwidth]\end{document}`)
	for _, want := range []string{"A=12.0pt", "B=3.0pt", "C=0.5pt", "D=19.0pt"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %q", want, firstN(text, 160))
		}
	}
}
