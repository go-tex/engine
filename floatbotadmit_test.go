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
		`\documentclass{article}\begin{document}`+
			`\setlength{\textheight}{400pt}\renewcommand{\bottomfraction}{0.5}`+
			`\setcounter{bottomnumber}{2}`+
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
		`\documentclass{article}\begin{document}`+
			`\setlength{\textheight}{400pt}\renewcommand{\bottomfraction}{0.5}`+
			`\setlength{\textfloatsep}{0pt}\setlength{\floatsep}{0pt}\setcounter{bottomnumber}{2}`+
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
				`\documentclass{article}\begin{document}`+
					`\setlength{\textheight}{400pt}\renewcommand{\bottomfraction}{0.5}`+
					`\setcounter{bottomnumber}{2}`+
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

// "!" ignores the \@botroom half of the test (ltoutput.dtx:6028-6035), so a [!b]
// float taller than \bottomfraction x \textheight takes the bottom at the page start,
// as it does in the page being built.
func TestPageStartUrgentBottomFloatIgnoresBottomfraction(t *testing.T) {
	if p := pageStartBottomPages(t, "!b", 31, 300); p[0] != 1 {
		t.Errorf("a 300pt [!b] float landed on page %d, want 2", p[0]+1)
	}
}
