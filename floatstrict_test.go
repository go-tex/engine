package engine

import (
	"fmt"
	"strings"
	"testing"
)

// strictFloat is one float of the page-start probes of go-tex/engine#1032: an
// environment, its placement and its height, anchored after 31 lines of a 400pt
// column with \bottomfraction 0.5 and \bottomnumber 2.
type strictFloat struct {
	env, pos string
	h        int
}

// strictLandings returns the page (1-based) of each float.
func strictLandings(t *testing.T, extra string, fls []strictFloat) []int {
	t.Helper()
	line := `\noindent\rule{1pt}{10pt}\par `
	// Everything but the body is in the preamble, as in the pdfTeX runs: \@colht is taken
	// from \textheight when the document starts, so a \setlength after \begin{document}
	// would not describe the page pdfTeX paginates.
	doc := `\documentclass{article}` +
		`\setlength{\textheight}{400pt}\renewcommand{\bottomfraction}{0.5}` +
		`\setcounter{bottomnumber}{2}` + extra + `\begin{document}` + strings.Repeat(line, 31)
	for _, f := range fls {
		doc += fmt.Sprintf(`\begin{%s}[%s]\rule{10pt}{%dpt}\end{%s}`, f.env, f.pos, f.h, f.env)
	}
	doc += strings.Repeat(line, 150)
	got, pages := flatLandings(t, doc, 40)
	var have []int
	for _, f := range fls {
		i := indexOfHeight(got, f.h)
		if i < 0 {
			t.Fatalf("float %dpt not found: %v", f.h, got)
		}
		have = append(have, pages[i]+1)
	}
	return have
}

func wantStrictPages(t *testing.T, extra string, fls []strictFloat, want []int) {
	t.Helper()
	if have := strictLandings(t, extra, fls); fmt.Sprint(have) != fmt.Sprint(want) {
		t.Errorf("floats %v landed on pages %v, want %v", fls, have, want)
	}
}

// \@startcolumn tries a FLOAT PAGE before it replays the column (latex.ltx 19137-19149,
// \@tryfcolumn): the first deferred float and every later one that still fits with \@fpsep
// make a page when they total more than \floatpagefraction of the column. A deferred 326pt
// and 216pt pair therefore shares a float page; replaying the column instead charged
// \@textmin to a page with no text and gave each its own (go-tex/engine#1032, found on
// 2607.17363). pdfTeX 3.141592653-2.6-1.40.26 (TeX Live 2025/dev/Debian), \textheight 731pt,
// three default-placement figures of 398, 326 and 216pt after k lines: pages 2,3,3 for
// k = 31 and 40, and 1,2,2 for k = 12.
func TestStartColumnMakesAFloatPageFromTheDeferredList(t *testing.T) {
	for _, c := range []struct {
		lines int
		want  []int
	}{{31, []int{2, 3, 3}}, {40, []int{2, 3, 3}}, {12, []int{1, 2, 2}}} {
		line := `\noindent\rule{1pt}{10pt}\par `
		doc := `\documentclass{article}\setlength{\textheight}{731pt}\begin{document}` + strings.Repeat(line, c.lines)
		for _, h := range []int{398, 326, 216} {
			doc += fmt.Sprintf(`\begin{figure}[tbp]\rule{10pt}{%dpt}\end{figure}`, h)
		}
		doc += strings.Repeat(line, 150)
		got, pages := flatLandings(t, doc, 40)
		var have []int
		for _, h := range []int{398, 326, 216} {
			i := indexOfHeight(got, h)
			if i < 0 {
				t.Fatalf("float %dpt not found: %v", h, got)
			}
			have = append(have, pages[i]+1)
		}
		if fmt.Sprint(have) != fmt.Sprint(c.want) {
			t.Errorf("after %d lines the floats landed on pages %v, want %v", c.lines, have, c.want)
		}
	}
}

// \@colnum is spent in \@deferlist order (ltoutput.dtx 6118): with \totalnumber 2, the
// [!b] float takes the first slot, the 50pt [t] float the second, and the 60pt [t] float
// finds \@colnum 0 and waits (go-tex/engine#1032, P3).
func TestPageStartTotalnumberIsSpentInListOrder(t *testing.T) {
	wantStrictPages(t, `\setcounter{totalnumber}{2}`,
		[]strictFloat{{"table", "!b", 40}, {"figure", "t", 50}, {"figure", "t", 60}}, []int{2, 2, 3})
}

// The same shape with every number exact in TeX: \textfraction 0.25 makes \@textmin 100pt,
// so a [t] float of height h behind the 180pt [!b] float needs 200 > h + 100 + 20. At
// h = 80 that is 200 > 200, false: pdfTeX 3.141592653-2.6-1.40.26 (TeX Live 2025/dev/Debian)
// defers it to page 3; at 79 it sits on page 2 (go-tex/engine#1032, P6).
func TestPageStartTextminEqualityIsRefusedWhenExactInTeX(t *testing.T) {
	wantStrictPages(t, `\renewcommand{\textfraction}{0.25}`,
		[]strictFloat{{"figure", "!b", 180}, {"table", "t", 80}}, []int{2, 3})
	wantStrictPages(t, `\renewcommand{\textfraction}{0.25}`,
		[]strictFloat{{"figure", "!b", 180}, {"table", "t", 79}}, []int{2, 2})
}

// A [b] float that \@addtobot REFUSES stays on \@deferlist and never decrements \@colnum
// (ltoutput.dtx:6118), so it must not count against \totalnumber for the [t] floats behind
// it. With \totalnumber 2 and a 200pt \@botroom, the 210pt [b] figure is refused on every
// page and ends on the float page 7, while the two [t] tables both take page 2: pdfTeX
// 3.141592653-2.6-1.40.26 (TeX Live 2025/dev/Debian) gives 7, 2, 2 (go-tex/engine#1032).
func TestPageStartRefusedBottomFloatDoesNotSpendTotalnumber(t *testing.T) {
	wantStrictPages(t, `\setcounter{totalnumber}{2}`,
		[]strictFloat{{"figure", "b", 210}, {"table", "t", 50}, {"table", "t", 60}}, []int{7, 2, 2})
}

// The bottom float is tested against \@colroom as the top floats before it left it
// (\@flcheckspace, ltoutput.dtx:6000-6051): the 150pt [t] float takes 170pt of the 400pt
// column, so the 149pt [b] float needs 230 > 149 + \@textmin (80) + 20, which is false,
// and it waits for page 3 while the later 50pt [t] float of the other type joins the first
// on page 2. A replay that ignored \@colroom admitted the [b] float and pushed the last
// one off the page (go-tex/engine#1032, review of #1033). pdfTeX 3.141592653-2.6-1.40.26
// (TeX Live 2025/dev/Debian) gives 2, 3, 2 with \totalnumber 2.
func TestPageStartBottomFloatSeesTheRoomTopFloatsLeft(t *testing.T) {
	wantStrictPages(t, `\setcounter{totalnumber}{2}`,
		[]strictFloat{{"figure", "t", 150}, {"table", "b", 149}, {"figure", "t", 50}}, []int{2, 3, 2})
}

// A 100pt [t] float behind a 180pt [!b] float needs 400 - 180 - 20 = 200 > 100 + \@textmin
// + 20 (ltoutput.dtx:6016). \@textmin is \textfraction 0.2 of 400pt in TeX scaled
// arithmetic, 79.99878pt, so the test holds by 0.00122pt: pdfTeX 3.141592653-2.6-1.40.26
// (TeX Live 2025/dev/Debian) sets both on page 2 (and a 99pt one too), a 110pt or 120pt
// [t] float on page 3 (go-tex/engine#1032, P6). Comparing against 80pt exactly wrongly
// deferred the 100pt float.
func TestPageStartTextminIsScaledSoAnApparentTieAdmits(t *testing.T) {
	wantStrictPages(t, ``,
		[]strictFloat{{"figure", "!b", 180}, {"table", "t", 100}}, []int{2, 2})
	wantStrictPages(t, ``,
		[]strictFloat{{"figure", "!b", 180}, {"table", "t", 110}}, []int{2, 3})
}

// Same with a [!t] second float (P11): 200 > 160 + 80 + 20 is false.
func TestPageStartEvictionRefusesEqualityForABangTop(t *testing.T) {
	wantStrictPages(t, ``,
		[]strictFloat{{"figure", "!b", 200}, {"table", "!t", 160}}, []int{2, 3})
}

// \@colnum is spent in \@deferlist order (ltoutput.dtx:6118): with \totalnumber 1 the
// [b] float, first in the list, takes the only slot, and the later [!t] float is exempt
// from the count (\@flsetnum, ltoutput.dtx:5947-5953), so both sit on page 2. Counting
// the [!t] float against the [b] one would defer the [b] float (go-tex/engine#1032, P3).
// pdfTeX 3.141592653-2.6-1.40.26 (TeX Live 2025/dev/Debian) sets both on page 2.
func TestPageStartBottomFloatDoesNotCountTopFloatsBehindIt(t *testing.T) {
	wantStrictPages(t, `\setcounter{totalnumber}{1}`,
		[]strictFloat{{"table", "b", 40}, {"figure", "!t", 50}}, []int{2, 2})
}
