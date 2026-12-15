// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"fmt"
	"strings"
	"testing"
)

// pageStartBottomPages anchors one float per height in hs ([pos], rule heights in pt,
// no caption so the box is the rule) after `lines` lines of a 400pt column with
// \bottomfraction 0.5 (a 200pt \@botroom, exact in binary). The column is too full for
// the floats to take the bottom of page 1, so all of them are on \@deferlist when
// page 2 starts and the page-start pass decides who takes its bottom. It returns the
// page (0-based) of each.
func pageStartBottomPages(t *testing.T, pos string, lines int, hs ...int) []int {
	t.Helper()
	line := `\noindent\rule{1pt}{10pt}\par `
	var figs strings.Builder
	for _, h := range hs {
		fmt.Fprintf(&figs, `\begin{figure}[%s]\rule{10pt}{%dpt}\end{figure}`, pos, h)
	}
	got, pages := flatLandings(t,
		`\documentclass{article}`+
			`\setlength{\textheight}{400pt}\renewcommand{\bottomfraction}{0.5}`+
			`\setcounter{bottomnumber}{2}\begin{document}`+
			strings.Repeat(line, lines)+figs.String()+strings.Repeat(line, 150), 40)
	out := make([]int, len(hs))
	for i, h := range hs {
		at := indexOfHeight(got, h)
		if at < 0 {
			t.Fatalf("float of height %d not found: %v", h, got)
		}
		out[i] = pages[at]
	}
	return out
}

// \@flupdates (ltoutput.dtx:6116-6125) takes the height plus \textfloatsep off
// \@botroom for the first bottom float, so the second must satisfy
// \@botroom - h1 - \textfloatsep > h2 (\@flcheckspace, 6016-6018). 95 + 96 = 191 fits
// the 200pt room, 95 + 20 + 96 does not: the second float waits for page 3.
func TestPageStartBottomFloatsChargeTheSeparationBetweenThem(t *testing.T) {
	p := pageStartBottomPages(t, "b", 31, 95, 96)
	if p[0] != 1 {
		t.Fatalf("the first [b] float landed on page %d, want 2 (pages %v)", p[0]+1, p)
	}
	if p[1] <= p[0] {
		t.Errorf("both [b] floats share page %d although the second leaves no room after \\textfloatsep: pages %v", p[0]+1, p)
	}
}

// Control for the above: with \textfloatsep and \floatsep at zero the same floats
// fit together, so the failure above is the separation and nothing else.
func TestPageStartBottomFloatsShareThePageWithoutSeparations(t *testing.T) {
	line := `\noindent\rule{1pt}{10pt}\par `
	fig := func(h int) string { return fmt.Sprintf(`\begin{figure}[b]\rule{10pt}{%dpt}\end{figure}`, h) }
	got, pages := flatLandings(t,
		`\documentclass{article}`+
			`\setlength{\textheight}{400pt}\renewcommand{\bottomfraction}{0.5}`+
			`\setlength{\textfloatsep}{0pt}\setlength{\floatsep}{0pt}\setcounter{bottomnumber}{2}\begin{document}`+
			strings.Repeat(line, 31)+fig(95)+fig(96)+strings.Repeat(line, 150), 40)
	a, b := indexOfHeight(got, 95), indexOfHeight(got, 96)
	if a < 0 || b < 0 {
		t.Fatalf("floats not found: %v", got)
	}
	if pages[a] != 1 || pages[b] != 1 {
		t.Errorf("pages %d and %d, want both 2 (heights %v pages %v)", pages[a]+1, pages[b]+1, got, pages)
	}
}

// \@flcheckspace requires \@botroom > \ht\@currbox (ltoutput.dtx:6016-6018): a float
// exactly as high as the 200pt room is refused the bottom, one point less is taken.
func TestPageStartBottomFloatNeedsStrictlyMoreRoomThanItsHeight(t *testing.T) {
	if p := pageStartBottomPages(t, "b", 31, 199); p[0] != 1 {
		t.Fatalf("a 199pt [b] float landed on page %d, want 2", p[0]+1)
	}
	if p := pageStartBottomPages(t, "b", 31, 200); p[0] == 1 {
		t.Errorf("a [b] float exactly as high as \\@botroom took the bottom of page 2")
	}
}

// "!" skips only the \@botroom half of \@flcheckspace (ltoutput.dtx:6028-6035). The
// \@colroom half (6016) still holds: \@flupdates (6116-6125) has taken the 250pt top
// float and its \textfloatsep off \@colroom, so 400 - 250 - 20 = 130 leaves no room for
// a 200pt [!b] float, which waits for page 3 while the [t] float keeps page 2. Both
// kinds of [t] float (same type as the [!b] one, and another type) behave alike.
func TestPageStartUrgentBottomFloatStillFitsBesideTheTopFloats(t *testing.T) {
	for _, topEnv := range []string{"figure", "table"} {
		t.Run(topEnv, func(t *testing.T) {
			line := `\noindent\rule{1pt}{10pt}\par `
			got, pages := flatLandings(t,
				`\documentclass{article}`+
					`\setlength{\textheight}{400pt}\renewcommand{\bottomfraction}{0.5}`+
					`\setcounter{bottomnumber}{2}\begin{document}`+
					strings.Repeat(line, 31)+
					`\begin{`+topEnv+`}[t]\rule{10pt}{250pt}\end{`+topEnv+`}`+
					`\begin{figure}[!b]\rule{10pt}{200pt}\end{figure}`+
					strings.Repeat(line, 150), 40)
			a, b := indexOfHeight(got, 250), indexOfHeight(got, 200)
			if a < 0 || b < 0 {
				t.Fatalf("floats not found: %v", got)
			}
			if pages[a] != 1 {
				t.Errorf("the 250pt [t] %s landed on page %d, want 2 (pages %v)", topEnv, pages[a]+1, pages)
			}
			if pages[b] != 2 {
				t.Errorf("the 200pt [!b] figure landed on page %d, want 3 (pages %v)", pages[b]+1, pages)
			}
		})
	}
}

// topThenBangPages anchors a [t] float of height top (in environment topEnv) and a
// [!b] figure of height bang after 31 lines of a 400pt column, so both wait for
// page 2, and returns their 0-based pages.
func topThenBangPages(t *testing.T, topEnv string, top, bang int) (int, int) {
	t.Helper()
	line := `\noindent\rule{1pt}{10pt}\par `
	got, pages := flatLandings(t,
		`\documentclass{article}`+
			`\setlength{\textheight}{400pt}\renewcommand{\bottomfraction}{0.5}`+
			`\setcounter{bottomnumber}{2}\begin{document}`+
			strings.Repeat(line, 31)+
			fmt.Sprintf(`\begin{%s}[t]\rule{10pt}{%dpt}\end{%s}`, topEnv, top, topEnv)+
			fmt.Sprintf(`\begin{figure}[!b]\rule{10pt}{%dpt}\end{figure}`, bang)+
			strings.Repeat(line, 150), 40)
	a, b := indexOfHeight(got, top), indexOfHeight(got, bang)
	if a < 0 || b < 0 {
		t.Fatalf("floats not found: %v", got)
	}
	return pages[a], pages[b]
}

// twoFloatPages anchors two floats (each given as a LaTeX environment with its
// placement and height) after 31 lines of a 400pt column and returns their 0-based pages.
func twoFloatPages(t *testing.T, extra, env1, pos1 string, h1 int, env2, pos2 string, h2 int) (int, int) {
	t.Helper()
	line := `\noindent\rule{1pt}{10pt}\par `
	got, pages := flatLandings(t,
		`\documentclass{article}`+
			`\setlength{\textheight}{400pt}\renewcommand{\bottomfraction}{0.5}`+
			`\setcounter{bottomnumber}{2}`+extra+`\begin{document}`+
			strings.Repeat(line, 31)+
			fmt.Sprintf(`\begin{%s}[%s]\rule{10pt}{%dpt}\end{%s}`, env1, pos1, h1, env1)+
			fmt.Sprintf(`\begin{%s}[%s]\rule{10pt}{%dpt}\end{%s}`, env2, pos2, h2, env2)+
			strings.Repeat(line, 150), 40)
	a, b := indexOfHeight(got, h1), indexOfHeight(got, h2)
	if a < 0 || b < 0 {
		t.Fatalf("floats not found: %v", got)
	}
	return pages[a], pages[b]
}

// LaTeX tests each float in \@deferlist order against the \@colroom ALL the earlier
// floats left, "!" ones included. After a 180pt [!b] float \@colroom is 400-180-20 =
// 200, which is not > 120 + \@textmin (80) + \textfloatsep (20): the [t] table waits for
// page 3, as it does in v0.333.0.
func TestPageStartTopFloatBehindAnUrgentBottomFloatKeepsItsTextMinimum(t *testing.T) {
	a, b := twoFloatPages(t, ``, "figure", "!b", 180, "table", "t", 120)
	if a != 1 || b != 2 {
		t.Errorf("[!b] 180pt and [t] 120pt landed on pages %d and %d, want 2 and 3", a+1, b+1)
	}
}

// Expected pages come from pdfTeX 3.141592653-2.6-1.40.26 (TeX Live 2025/dev/Debian)
// run on the same input (31 lines of 12pt, a [t] figure, a [!b] 40pt table, 150 more
// lines, \textheight 400pt, \topfraction 0.9, written to a .tex file with \end{document}
// and a \write of \thepage inside each float); \show of \@addtonextcol, \@flcheckspace and
// \@flsettextmin gives the code behind them (ltoutput.dtx:5963-5983, 6016).
//
// \@colroom (400) must EXCEED \@textmin + height + \textfloatsep. With \textfraction 0.25
// (exact in TeX: 16384/65536) \@textmin is 100pt, so a 280pt [t] float needs 400 > 400,
// which is false: pdfTeX defers it every page (\@testfp refuses a float with no p bit)
// until the float page at the end of the document, page 7, while the [!b] table, which
// needs no text minimum, takes page 2. A 279pt float passes and sits on page 2.
func TestPageStartTopFloatNeedsColroomStrictlyAboveItsTextMinimum(t *testing.T) {
	extra := `\renewcommand{\topfraction}{0.9}\renewcommand{\textfraction}{0.25}`
	a, b := twoFloatPages(t, extra, "figure", "t", 280, "table", "!b", 40)
	if a != 6 || b != 1 {
		t.Errorf("[t] 280pt and [!b] 40pt landed on pages %d and %d, want 7 and 2 (pdfTeX)", a+1, b+1)
	}
	a, b = twoFloatPages(t, extra, "figure", "t", 279, "table", "!b", 40)
	if a != 1 || b != 1 {
		t.Errorf("[t] 279pt and [!b] 40pt landed on pages %d and %d, want 2 and 2 (pdfTeX)", a+1, b+1)
	}
}

// \textfraction 0.2 is 13107/65536 in TeX, so \@textmin is 79.99878pt of a 400pt column,
// not 80pt: pdfTeX (TeX Live 2025) sets a 300pt [t] float on page 2 because
// 400 > 300 + 79.99878 + 20 holds by 0.00122pt. The same fraction makes the 360pt
// \topfraction 0.9 room 359.99756pt (go-tex/engine#1032).
func TestPageStartTextFractionIsScaledArithmeticLikeTeX(t *testing.T) {
	a, b := twoFloatPages(t, `\renewcommand{\topfraction}{0.9}`, "figure", "t", 300, "table", "!b", 40)
	if a != 1 || b != 1 {
		t.Errorf("[t] 300pt and [!b] 40pt landed on pages %d and %d, want 2 and 2 (pdfTeX)", a+1, b+1)
	}
}

// After a 180pt [!b] float \@colroom is 400-180-20 = 200, and a 110pt [t] table needs
// 110 + \@textmin (80) + \textfloatsep (20) = 210 > 200 (6016): it waits for page 3.
// Charging no separation against the remaining room would leave 220 and admit it.
func TestPageStartTopFloatChargesTheSeparationOfEarlierFloatsAgainstColroom(t *testing.T) {
	a, b := twoFloatPages(t, ``, "figure", "!b", 180, "table", "t", 110)
	if a != 1 || b != 2 {
		t.Errorf("[!b] 180pt and [t] 110pt landed on pages %d and %d, want 2 and 3", a+1, b+1)
	}
}

// With \topfraction 0.9 two [t] floats (150, 135) and a 40pt [!b] float all fit page 2:
// the second [t] float sees 400-150-20 = 230 > 135 + 80 + \floatsep (12) = 227, and
// the [!b] float then sees 230-135-12 = 83 > 40 + 20. Charging \textfloatsep (20) for
// the second [t] float too would need 235 > 230 and push it to page 3.
func TestPageStartSecondTopFloatPaysFloatsepNotTextfloatsep(t *testing.T) {
	line := `\noindent\rule{1pt}{10pt}\par `
	got, pages := flatLandings(t,
		`\documentclass{article}`+
			`\setlength{\textheight}{400pt}\renewcommand{\bottomfraction}{0.5}`+
			`\setcounter{bottomnumber}{2}\renewcommand{\topfraction}{0.9}\begin{document}`+
			strings.Repeat(line, 31)+
			`\begin{figure}[t]\rule{10pt}{150pt}\end{figure}`+
			`\begin{table}[t]\rule{10pt}{135pt}\end{table}`+
			`\begin{figure}[!b]\rule{10pt}{40pt}\end{figure}`+
			strings.Repeat(line, 150), 40)
	want := []int{150, 135, 40}
	for _, h := range want {
		i := indexOfHeight(got, h)
		if i < 0 {
			t.Fatalf("float %dpt not found: %v", h, got)
		}
		if pages[i] != 1 {
			t.Errorf("float %dpt landed on page %d, want 2 (heights %v)", h, pages[i]+1, want)
		}
	}
}

// The \floatsep charge decides a [!b] float behind two [t] floats (P12 of the #1031
// review). With \topfraction 0.9, [t] 150, [t] 135, [!b] 62: \@colroom after the two tops
// is 400 - 170 - 147 = 83 > 62 + 20, so LaTeX puts all three on page 2. Charging
// \textfloatsep (20) for the second top too leaves 75 and pushes the [!b] float to page 3.
func TestPageStartBottomFloatAfterTwoTopFloatsIsChargedFloatsepForTheSecond(t *testing.T) {
	line := `\noindent\rule{1pt}{10pt}\par `
	got, pages := flatLandings(t,
		`\documentclass{article}`+
			`\setlength{\textheight}{400pt}\renewcommand{\bottomfraction}{0.5}`+
			`\setcounter{bottomnumber}{2}\renewcommand{\topfraction}{0.9}\begin{document}`+
			strings.Repeat(line, 31)+
			`\begin{figure}[t]\rule{10pt}{150pt}\end{figure}`+
			`\begin{table}[t]\rule{10pt}{135pt}\end{table}`+
			`\begin{figure}[!b]\rule{10pt}{62pt}\end{figure}`+
			strings.Repeat(line, 150), 40)
	for _, h := range []int{150, 135, 62} {
		i := indexOfHeight(got, h)
		if i < 0 {
			t.Fatalf("float %dpt not found: %v", h, got)
		}
		if pages[i] != 1 {
			t.Errorf("float %dpt landed on page %d, want 2 (LaTeX gives 2 2 2)", h, pages[i]+1)
		}
	}
}

// \@colroom after a 150pt [t] float and its \textfloatsep is 400 - 150 - 20 = 230. A
// [!b] float is admitted when 230 > height + \@textmin (0 for "!") + \textfloatsep
// (6016, 6116-6125), so a 200pt one shares page 2 with the [t] float, as LaTeX does;
// the \textfraction eviction must not take the [t] float off a page LaTeX gives both.
func TestPageStartUrgentBottomFloatKeepsTheTopFloatLaTeXAdmitted(t *testing.T) {
	for _, topEnv := range []string{"figure", "table"} {
		a, b := topThenBangPages(t, topEnv, 150, 200)
		if a != 1 || b != 1 {
			t.Errorf("[t] %s 150pt and [!b] figure 200pt landed on pages %d and %d, want 2 and 2", topEnv, a+1, b+1)
		}
	}
}

// The separation is part of the colroom test: 230 is not > 220 + 20 (\textfloatsep),
// so a 220pt [!b] float waits for page 3 although 230 > 220.
func TestPageStartUrgentBottomFloatPaysItsSeparationAgainstColroom(t *testing.T) {
	if a, b := topThenBangPages(t, "figure", 150, 220); a != 1 || b != 2 {
		t.Errorf("[t] 150pt and [!b] 220pt landed on pages %d and %d, want 2 and 3", a+1, b+1)
	}
}

// The colroom test is strict (ltoutput.dtx:6016): 230 is not > 210 + 20, so a 210pt
// [!b] float, whose sum is exactly the room, waits for page 3.
func TestPageStartUrgentBottomFloatNeedsColroomStrictlyAboveItsRequirement(t *testing.T) {
	if a, b := topThenBangPages(t, "figure", 150, 210); a != 1 || b != 2 {
		t.Errorf("[t] 150pt and [!b] 210pt landed on pages %d and %d, want 2 and 3", a+1, b+1)
	}
	if a, b := topThenBangPages(t, "figure", 150, 209); a != 1 || b != 1 {
		t.Errorf("[t] 150pt and [!b] 209pt landed on pages %d and %d, want 2 and 2", a+1, b+1)
	}
}

// "!" ignores the \@botroom half of the test (ltoutput.dtx:6028-6035), so a [!b]
// float taller than \bottomfraction x \textheight takes the bottom at the page start,
// as it does in the page being built.
func TestPageStartUrgentBottomFloatIgnoresBottomfraction(t *testing.T) {
	if p := pageStartBottomPages(t, "!b", 31, 300); p[0] != 1 {
		t.Errorf("a 300pt [!b] float landed on page %d, want 2", p[0]+1)
	}
}

// \@deferlist order (go-tex/engine#1030): LaTeX tests the 220pt [!b] float first, with
// the whole \@colroom (400 > 220 + 0 + 20), and only then the 150pt [t] one, which
// finds 160 <= 150 + 80 + 20 and waits for page 3. A top loop that ran over the whole
// queue first charged the LATER [t] float to the [!b] test and swapped the pages.
func TestPageStartUrgentBottomFloatIsTestedBeforeALaterTopFloat(t *testing.T) {
	a, b := twoFloatPages(t, ``, "figure", "!b", 220, "table", "t", 150)
	if a != 1 || b != 2 {
		t.Errorf("[!b] 220pt and [t] 150pt landed on pages %d and %d, want 2 and 3", a+1, b+1)
	}
}
