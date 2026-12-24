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

// A size command inside an expanded argument keeps its text. latex.ltx's \large is
// robust, so \markboth, \edef and \write never run the conversion of \f@size; here
// \@setfontsize is a macro, and a conversion done in expandable macros
// (\@defaultunits…\remove@to@nnil) deleted the size and left "1212" in the head
// (2402.04711: \contentsname{\large …} printed "14.414.4").
func TestSizeCommandInAnExpandedArgumentKeepsItsText(t *testing.T) {
	text := fsizeText(t, `\documentclass[12pt]{book}\pagestyle{headings}\begin{document}`+
		`\markboth{\large MARKHEAD}{\large MARKHEAD}BODY\clearpage`+
		`\edef\x{\large EDEFTEXT}[E=\x]\end{document}`)
	if !strings.Contains(text, "MARKHEAD") || strings.Contains(text, "1212") {
		t.Errorf("the running head should read MARKHEAD, not the size: %q", firstN(text, 200))
	}
	if !strings.Contains(text, "EDEFTEXT") {
		t.Errorf("the \\edef lost the text after \\large: %q", firstN(text, 200))
	}
}

// \fontsize states the size as \@setfontsize does: 10bp is 10.03749, 12pt is 12.
func TestFontsizeStatesItsSizeAsABareNumber(t *testing.T) {
	text := fsizeText(t, `\documentclass{article}\makeatletter\begin{document}`+
		`\fontsize{10bp}{12bp}[A=\f@size]\fontsize{12pt}{14pt}[B=\f@size]`+
		`\fontsize{9.5}{11}[C=\f@size]\fontsize{\@xipt}{13}[D=\f@size]\end{document}`)
	for _, want := range []string{"A=10.03749", "B=12]", "C=9.5]", "D=10.95]"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %q", want, firstN(text, 200))
		}
	}
}

// \columnsep and \columnseprule are a full <dimen> as an internal quantity: a
// factor multiplies them, and an assignment is undone at the end of its group.
func TestColumnsepIsAFactorAndIsGrouped(t *testing.T) {
	text := fsizeText(t, `\documentclass{article}\makeatletter\begin{document}`+
		`\columnsep 10pt \columnseprule 0.4pt \dimen0=0.5\columnsep \dimen1=2\columnseprule `+
		`[A=\the\dimen0][B=\the\dimen1]`+
		`{\advance\columnsep by 5pt [C=\the\columnsep]\columnseprule 3pt }`+
		`[D=\the\columnsep][E=\the\columnseprule]`+
		`{\global\advance\columnsep by 1pt }[F=\the\columnsep]\end{document}`)
	for _, want := range []string{"A=5.0pt", "B=0.79999pt", "C=15.0pt", "D=10.0pt", "E=0.4pt", "F=11.0pt"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %q", want, firstN(text, 240))
		}
	}
}

// \columnsep and \columnseprule take every assignment form a \newdimen takes,
// and \global reaches each one: a group's end must put back a LOCAL change and
// leave a GLOBAL one (tex.web §1214; \setlength and \addtolength are macros in
// ltlength.dtx, so \global passes through them to the register).
func TestColumnsepEveryAssignmentFormHonoursGlobal(t *testing.T) {
	text := fsizeText(t, `\documentclass{article}\makeatletter\begin{document}`+
		`\columnsep 10pt \columnseprule 1pt `+
		`{\global\columnsep=20pt }[a=\the\columnsep]`+
		`{\global\columnseprule=2pt }[b=\the\columnseprule]`+
		`\columnsep 11pt {\global\advance\columnsep by 1pt }[c=\the\columnsep]`+
		`{\global\multiply\columnsep by 2 }[d=\the\columnsep]`+
		`{\global\divide\columnsep by 4 }[e=\the\columnsep]`+
		`{\setlength\columnsep{3pt}[f1=\the\columnsep]}[f=\the\columnsep]`+
		`{\global\setlength\columnsep{4pt}}[g=\the\columnsep]`+
		`{\addtolength\columnsep{1pt}[h1=\the\columnsep]}[h=\the\columnsep]`+
		`{\global\addtolength\columnsep{1pt}}[i=\the\columnsep]`+
		`{\global\columnsep=7pt \columnsep=8pt [j1=\the\columnsep]}[j=\the\columnsep]`+
		`{\columnsep=9pt \global\columnsep=6pt [k1=\the\columnsep]}[k=\the\columnsep]`+
		`{\global\columnseprule=3pt \advance\columnseprule by 1pt }[l=\the\columnseprule]`+
		`\end{document}`)
	for _, want := range []string{"a=20.0pt", "b=2.0pt", "c=12.0pt", "d=24.0pt", "e=6.0pt",
		"f1=3.0pt", "f=6.0pt", "g=4.0pt", "h1=5.0pt", "h=4.0pt", "i=5.0pt",
		"j1=8.0pt", "j=7.0pt", "k1=6.0pt", "k=6.0pt", "l=3.0pt"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %q", want, firstN(text, 400))
		}
	}
}

// \f@size for a fractional size in a physical unit, against REAL pdflatex.
//
// Oracle: pdfTeX 3.141592653-2.6-1.40.26 (TeX Live 2025/dev/Debian), run on
// offload-ccdps-4 (2026-12-24) over a file of
//
//	\documentclass{article}\makeatletter
//	\def\try#1{\fontsize{#1}{12}\typeout{FSIZE[#1]=\f@size}}
//	\begin{document}\try{5.37bp}\try{0.29cm}…\end{document}
//
// whose log lines are the "want" column below, verbatim. tex.web §458 rounds the
// decimal fraction to sp FIRST (round_decimals) and only then applies xn_over_d for
// the physical unit; a float product floor(v·65536) is a different number for
// 31 % of bp sizes, 68 % of mm, 98 % of cm and in (5.37bp is 5.39012, not 5.39014).
// The last rows are out of range or not a plain number: TeX caps at \maxdimen
// (16383.99998), reads "1e3" as 1 and leaves "e3" behind.
func TestFontSizeFractionalPhysicalUnitsMatchPdflatex(t *testing.T) {
	for _, c := range []struct{ size, want string }{
		{"5.37bp", "5.39012"}, {"0.29cm", "8.2511"}, {"5.04pc", "60.47992"},
		{"10bp", "10.03749"}, {"11.2bp", "11.24199"}, {"17bp", "17.06374"},
		{"22.5bp", "22.58437"}, {"12pt", "12"}, {"12", "12"}, {"9.5", "9.5"},
		{"7.3dd", "7.81107"}, {"6.1cc", "78.3247"}, {"7.77mm", "22.1078"},
		{"0.5in", "36.135"}, {"3.14159cm", "89.38678"}, {"8.5mm", "24.18483"},
		{"10.95", "10.95"}, {"14.4bp", "14.45398"}, {"20.74pc", "248.88007"},
		{"100000sp", "1.52588"},
		{"20000", "16383.99998"}, {"16383.99999", "16383.99998"},
		{"20000pt", "16383.99998"}, {"99999999999999999999", "16383.99998"},
		{"70000cm", "16383.99998"}, {"1e3", "1"},
	} {
		text := fsizeText(t, `\documentclass{article}\makeatletter\begin{document}`+
			`\@setfontsize\normalsize{`+c.size+`}{12}[SZ=\f@size]\end{document}`)
		if !strings.Contains(text, "SZ="+c.want+"]") {
			t.Errorf("\\f@size for %s: pdflatex says %s; the page reads %q", c.size, c.want, firstN(text, 120))
		}
	}
}

// A size that is not a number is kept as written, and NaN / Inf (which strconv
// reads as floats) are not sizes.
func TestFontSizeNotANumberIsKept(t *testing.T) {
	for _, s := range []string{"NaN", "Inf", "1e999"} {
		text := fsizeText(t, `\documentclass{article}\makeatletter\begin{document}`+
			`\@setfontsize\normalsize{`+s+`}{12}[SZ=\f@size]\end{document}`)
		if strings.Contains(text, "SZ=0]") || strings.Contains(text, "SZ=140737") {
			t.Errorf("%s became a size: %q", s, firstN(text, 120))
		}
	}
}
