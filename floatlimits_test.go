// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"fmt"
	"strings"
	"testing"
)

// flatLandings flattens floatLandings into reading order, with the page of each box.
func flatLandings(t *testing.T, src string, minPt int) (hs, pages []int) {
	t.Helper()
	for p, page := range floatLandings(t, src, minPt) {
		for _, h := range page {
			hs = append(hs, h)
			pages = append(pages, p)
		}
	}
	return hs, pages
}

func indexOfHeight(hs []int, h int) int {
	for i, v := range hs {
		if v == h {
			return i
		}
	}
	return -1
}

// #1011. \@addtocurcol sends a float whose type is on \@botlist to \@addtobot
// (ltoutput.dtx:4204-4212) and \@addtotoporbot refuses it the top (4072-4079).
// Figure 1 is [b], leaves page 1 and takes the bottom of page 2 at its start;
// figure 2 [t] is anchored in page 2 and must not print above it.
func TestInPageTopFloatDoesNotPassAnEarlierFloatOfItsTypeOnTheBottom(t *testing.T) {
	line := `\noindent\rule{1pt}{10pt}\par `
	hs, pages := flatLandings(t,
		`\documentclass{article}\begin{document}`+strings.Repeat(line, 4)+
			`\begin{figure}[b]\rule{10pt}{60pt}\caption{one}\end{figure}`+
			strings.Repeat(line, 50)+
			`\begin{figure}[t]\rule{10pt}{30pt}\caption{two}\end{figure}`+
			strings.Repeat(line, 120), 40)
	one, two := indexOfHeight(hs, 84), indexOfHeight(hs, 54)
	if one < 0 || two < 0 {
		t.Fatalf("floats not found: heights %v", hs)
	}
	if two < one {
		t.Errorf("figure 2 (page %d) was drawn before figure 1 (page %d): %v", pages[two]+1, pages[one]+1, hs)
	}
}

// #1003 review, corrected by #1032: this input was once pinned to the order figure 2,
// table, figure 3 by an eviction heuristic that LaTeX does not have. pdfTeX
// 3.141592653-2.6-1.40.26 (TeX Live 2025) puts figure 2 [t] on page 2, figure 3 [b]
// on page 3 and the [p] table on page 6: the page-start replay of \@deferlist keeps
// figure 2 on the list, which blocks only its own type, so the table and figure 3
// are placed by their own rules. The engine must agree with those pages.
func TestEvictedFloatsRejoinTheQueueByAnchor(t *testing.T) {
	line := `\noindent\rule{1pt}{10pt}\par `
	hs, pages := flatLandings(t,
		`\documentclass{article}\begin{document}`+strings.Repeat(line, 38)+
			`\begin{figure}[t]\rule{10pt}{340pt}\caption{two}\end{figure}`+
			`\begin{table}[p]\rule{10pt}{100pt}\caption{tab}\end{table}`+
			`\begin{figure}[b]\rule{10pt}{40pt}\caption{three}\end{figure}`+
			strings.Repeat(line, 120), 40)
	t.Logf("heights %v pages %v", hs, pages)
	fig2, tab, fig3 := indexOfHeight(hs, 364), indexOfHeight(hs, 124), indexOfHeight(hs, 64)
	if fig2 < 0 || tab < 0 || fig3 < 0 {
		t.Fatalf("floats not found: heights %v", hs)
	}
	if pages[fig2]+1 != 2 || pages[fig3]+1 != 3 || pages[tab]+1 != 6 {
		t.Errorf("figure 2, figure 3, table on pages %d, %d, %d; pdfTeX gives 2, 3, 6",
			pages[fig2]+1, pages[fig3]+1, pages[tab]+1)
	}
}

// \@flsetnum raises a zero \@topnum to 1 for a "!" float (ltoutput.dtx:5947-5953), so
// \topnumber 1 does not keep a second [!t] float off the page's top.
func TestUrgentTopFloatsIgnoreTopnumber(t *testing.T) {
	line := `\noindent\rule{1pt}{10pt}\par `
	fig := `\begin{figure}[!t]\rule{10pt}{40pt}\caption{f}\end{figure}`
	hs, pages := flatLandings(t,
		`\documentclass{article}\begin{document}\setcounter{topnumber}{1}`+strings.Repeat(line, 20)+
			fig+fig+strings.Repeat(line, 120), 40)
	if len(hs) != 2 {
		t.Fatalf("want 2 floats, got heights %v", hs)
	}
	if pages[0] != pages[1] {
		t.Errorf("two [!t] floats were split over pages %v with \\topnumber 1", pages)
	}
}

// \@addtotoporbot: a type already on \@midlist is sent to \@addtobot, not the top
// (ltoutput.dtx:4072-4079). The [h] figure is set in the text; the [t] figure after it
// must not be drawn above it.
func TestTopFloatDoesNotPassAnHereFloatOfItsType(t *testing.T) {
	line := `\noindent\rule{1pt}{10pt}\par `
	hs, pages := flatLandings(t,
		`\documentclass{article}\begin{document}`+strings.Repeat(line, 10)+
			`\begin{figure}[h]\rule{10pt}{40pt}\caption{here}\end{figure}`+
			strings.Repeat(line, 5)+
			`\begin{figure}[t]\rule{10pt}{30pt}\caption{top}\end{figure}`+
			strings.Repeat(line, 120), 40)
	here, top := indexOfHeight(hs, 64), indexOfHeight(hs, 54)
	if here < 0 || top < 0 {
		t.Fatalf("floats not found: heights %v", hs)
	}
	if top < here {
		t.Errorf("the [t] figure (page %d) was drawn before the [h] figure of its type (page %d): %v",
			pages[top]+1, pages[here]+1, hs)
	}
}

// #1009.\@addtotoporbot tests \@topnum>0 and \@flupdates decrements it
// (ltoutput.dtx:4066-4082): with \topnumber 1 the second [t] float anchored in the
// page being built is refused its top.
func TestInPageTopFloatsHonourTopnumber(t *testing.T) {
	line := `\noindent\rule{1pt}{10pt}\par `
	fig := `\begin{figure}[t]\rule{10pt}{40pt}\caption{f}\end{figure}`
	hs, pages := flatLandings(t,
		`\documentclass{article}\begin{document}\setcounter{topnumber}{1}`+strings.Repeat(line, 49)+
			fig+fig+fig+fig+strings.Repeat(line, 120), 40)
	if len(hs) != 4 {
		t.Fatalf("want 4 floats, got heights %v", hs)
	}
	if pages[0] == pages[1] {
		t.Errorf("the first two floats share page %d with \\topnumber 1: pages %v", pages[0]+1, pages)
	}
}

// pageStartFloats queues three floats at the foot of page 1, none of which fits there,
// so all three are on \@deferlist when page 2 starts: figures a and b without "!",
// then a table c with it. c is another type, so only the counts can keep it off.
// lines is the text above them, ha, hb, hc their rule heights in pt (the box adds 24).
func pageStartFloats(t *testing.T, pos, count string, lines, ha, hb, hc int) (a, b, c int) {
	t.Helper()
	line := `\noindent\rule{1pt}{10pt}\par `
	hs, pages := flatLandings(t,
		`\documentclass{article}\begin{document}\setcounter{`+count+`}{1}`+strings.Repeat(line, lines)+
			fmt.Sprintf(`\begin{figure}[%s]\rule{10pt}{%dpt}\caption{a}\end{figure}`, pos, ha)+
			fmt.Sprintf(`\begin{figure}[%s]\rule{10pt}{%dpt}\caption{b}\end{figure}`, pos, hb)+
			fmt.Sprintf(`\begin{table}[!%s]\rule{10pt}{%dpt}\caption{c}\end{table}`, pos, hc)+
			strings.Repeat(line, 120), 40)
	ia, ib, ic := indexOfHeight(hs, ha+24), indexOfHeight(hs, hb+24), indexOfHeight(hs, hc+24)
	if ia < 0 || ib < 0 || ic < 0 {
		t.Fatalf("floats not found: heights %v", hs)
	}
	t.Logf("heights %v pages %v", hs, pages)
	return pages[ia], pages[ib], pages[ic]
}

func TestPageStartUrgentTopFloatPassesFullTopnumber(t *testing.T) {
	a, b, c := pageStartFloats(t, "t", "topnumber", 44, 100, 110, 120)
	if a != c || b <= a {
		t.Errorf("pages a=%d b=%d c=%d, want a and c together and b later", a, b, c)
	}
}

func TestPageStartUrgentBottomFloatPassesFullBottomnumber(t *testing.T) {
	a, b, c := pageStartFloats(t, "b", "bottomnumber", 42, 60, 70, 54)
	if a != c || b <= a {
		t.Errorf("pages a=%d b=%d c=%d, want a and c together and b later", a, b, c)
	}
}

// floatPageOf returns the page (0-based) the 54pt figure lands on, for a run
// that sets `pre` in the preamble and anchors one float of `place` after four
// lines of a long document. The figure being absent is a failure, never an
// answer: a float is deferred, not lost.
func floatPageOf(t *testing.T, pre, place string) int {
	t.Helper()
	p, _ := floatPageAndPages(t, pre, place)
	return p
}

// floatPageAndPages is floatPageOf plus the number of pages the run produced.
func floatPageAndPages(t *testing.T, pre, place string) (page, total int) {
	t.Helper()
	line := `\noindent\rule{1pt}{10pt}\par `
	hs, pages := flatLandings(t,
		`\documentclass{article}`+pre+`\begin{document}`+strings.Repeat(line, 4)+
			`\begin{figure}[`+place+`]\rule{10pt}{30pt}\caption{one}\end{figure}`+
			strings.Repeat(line, 120), 40)
	i := indexOfHeight(hs, 54)
	if i < 0 {
		t.Fatalf("pre %q place %q: the figure is on no page", pre, place)
	}
	for _, p := range pages {
		total = max(total, p+1)
	}
	return pages[i], total
}

// totalnumber = 0 does not lose a float nor bound a float page: ltoutput.dtx
// defers it (4183-4184, 4328-4334) and \@doclearpage flushes it through
// \@makefcolumn (1879-1880, 6264-6275), whose \@tryfcolumn..\@ztryfc (3792-3971)
// look at \@colht only. The run must end, with the figure present.
func TestFloatCountZeroTotalDefersTheFloatToAFloatPage(t *testing.T) {
	_, ctl := floatPageAndPages(t, "", "t")
	for _, place := range []string{"t", "htbp"} {
		t.Run(place, func(t *testing.T) {
			got, total := floatPageAndPages(t, `\setcounter{totalnumber}{0}`, place)
			if got == 0 {
				t.Errorf("[%s] float with totalnumber = 0 is on page 1", place)
			}
			if total > ctl+3 {
				t.Errorf("[%s] run has %d pages, control has %d", place, total, ctl)
			}
		})
	}
}

// A count set to 0 refuses its area: ltoutput.dtx tests `\ifnum \@topnum>\z@`
// (4068), `\@botnum>\z@` (4020) and `\@colnum>\z@` (4184, 4766). floatCount read
// 0 as "unset" and gave the class default back, so `\setcounter{topnumber}{0}`
// changed nothing.
func TestFloatCountsSetToZeroRefuseTheirArea(t *testing.T) {
	for _, c := range []struct{ name, pre string }{
		{"topnumber", `\setcounter{topnumber}{0}`},
		{"totalnumber", `\setcounter{totalnumber}{0}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := floatPageOf(t, "", "t"); got != 0 {
				t.Fatalf("control: the [t] float is on page %d, want 0", got+1)
			}
			// With the count at 0 the float is deferred off page 1 (to a float
			// page or the end), never lost.
			if got := floatPageOf(t, c.pre, "t"); got == 0 {
				t.Errorf("%s = 0 and the [t] float is still on page 1", c.name)
			}
		})
	}
}

// \@flsetnum raises a zero to one for a "!" float only (5947-5953): the other
// floats stay refused, this one does not.
func TestFloatCountZeroDoesNotRefuseABangFloat(t *testing.T) {
	if got := floatPageOf(t, `\setcounter{topnumber}{0}`, "!t"); got != 0 {
		t.Errorf("a [!t] float with topnumber = 0 is on page %d, want 1", got+1)
	}
}

// Zero is honoured, a counter that does not exist keeps the default, and a
// negative count is no looser than zero (\ifnum \@topnum>\z@ fails for both).
func TestFloatCountValues(t *testing.T) {
	for _, c := range []struct {
		pre  string
		want int
	}{
		{``, 2},
		{`\setcounter{topnumber}{0}`, 0},
		{`\setcounter{topnumber}{-3}`, 0},
		{`\setcounter{topnumber}{5}`, 5},
	} {
		e := compiledPre(t, c.pre)
		if got := e.floatCount("topnumber", 99); got != c.want {
			t.Errorf("%q: topnumber = %d, want %d", c.pre, got, c.want)
		}
	}
	// Every counter on the path, not only topnumber.
	for _, name := range []string{"topnumber", "bottomnumber", "totalnumber"} {
		e := compiledPre(t, `\setcounter{`+name+`}{0}`)
		if got := e.floatCount(name, 99); got != 0 {
			t.Errorf("%s set to 0 reads %d", name, got)
		}
	}
	if got := compiledPre(t, ``).floatCount("nosuchcounter", 7); got != 7 {
		t.Errorf("a counter that does not exist = %d, want the default 7", got)
	}
}

func compiledPre(t *testing.T, pre string) *Engine {
	t.Helper()
	e, err := compile([]byte("\\documentclass{article}"+pre+"\n\\begin{document}x\\end{document}"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// floatsOnPages runs a figure-only body and returns the page of every box of
// height h, plus the number of pages.
func floatsOnPages(t *testing.T, pre, body string, h int) (on []int, total int) {
	t.Helper()
	hs, pages := flatLandings(t, `\documentclass{article}`+pre+`\begin{document}`+body, 40)
	for i, v := range hs {
		if v == h {
			on = append(on, pages[i])
		}
	}
	for _, p := range pages {
		total = max(total, p+1)
	}
	return on, total
}

// A float page is filled by height, not by \totalnumber: ltoutput.dtx
// \@tryfcolumn..\@ztryfc (3792-3971) look at \@colht only. Five 61pt [p]
// figures with the default counters share ONE float page (3+2 when capped).
func TestFloatPageIsNotCappedByTotalnumber(t *testing.T) {
	line := `\noindent\rule{1pt}{10pt}\par `
	fig := `\begin{figure}[p]\rule{10pt}{61pt}\end{figure}`
	on, _ := floatsOnPages(t, "", strings.Repeat(line, 2)+strings.Repeat(fig, 5)+strings.Repeat(line, 120), 61)
	if len(on) != 5 {
		t.Fatalf("figures present: %v, want 5", on)
	}
	for _, p := range on {
		if p != on[0] {
			t.Fatalf("figures on pages %v, want all on one float page", on)
		}
	}
}

// \clearpage flushes the deferred floats through \@makefcolumn (1879-1880,
// 6264-6275) whatever \totalnumber says: a float at least \floatpagefraction
// tall is present and the run ends.
func TestFloatCountZeroTotalSurvivesClearpage(t *testing.T) {
	line := `\noindent\rule{1pt}{10pt}\par `
	on, total := floatsOnPages(t, `\setcounter{totalnumber}{0}`,
		strings.Repeat(line, 3)+`\begin{figure}[p]\rule{10pt}{400pt}\end{figure}`+`\clearpage `+strings.Repeat(line, 20), 400)
	if len(on) != 1 {
		t.Fatalf("figure present %d times, want 1", len(on))
	}
	if total > 6 {
		t.Errorf("%d pages, want a handful", total)
	}
}

// #1014. \@addtobot (ltoutput.dtx:4009-4048) is tried for a float anchored in the
// page being built whenever its top is refused or not allowed: the float sits at the
// bottom of THAT page, not at the start of the next.
func bottomFloatPage(t *testing.T, pre, pos, rule string, lines int, h int) (hs, pages []int, at int) {
	t.Helper()
	line := `\noindent\rule{1pt}{10pt}\par `
	hs, pages = flatLandings(t,
		`\documentclass{article}\begin{document}`+pre+strings.Repeat(line, lines)+
			`\begin{figure}[`+pos+`]\rule{10pt}{`+rule+`pt}\caption{f}\end{figure}`+
			strings.Repeat(line, 150), 40)
	at = indexOfHeight(hs, h)
	if at < 0 {
		t.Fatalf("float of height %d not found: %v", h, hs)
	}
	return hs, pages, at
}

func TestInPageBottomFloatTakesTheBottomOfItsOwnPage(t *testing.T) {
	_, pages, at := bottomFloatPage(t, "", "b", "30", 20, 54)
	if pages[at] != 0 {
		t.Errorf("a [b] float anchored on page 1 landed on page %d", pages[at]+1)
	}
}

// A [tb] float whose top is refused (\toproom, here a tiny \topfraction) goes to the
// bottom (4102-4108).
func TestInPageTopRefusedFloatFallsBackToTheBottom(t *testing.T) {
	_, pages, at := bottomFloatPage(t, `\renewcommand{\topfraction}{0.05}`, "tb", "30", 20, 54)
	if pages[at] != 0 {
		t.Errorf("a [tb] float with a tiny \\topfraction landed on page %d", pages[at]+1)
	}
}

// \@addtobot does not run for a float that may not go to the bottom (fpstype bit 4).
func TestInPageTopOnlyFloatNeverTakesTheBottom(t *testing.T) {
	_, pages, at := bottomFloatPage(t, `\renewcommand{\topfraction}{0.05}`, "t", "30", 20, 54)
	if pages[at] == 0 {
		t.Errorf("a [t] float with a tiny \\topfraction was set at the bottom of page 1")
	}
}

// \@botnum>0 (4020): \bottomnumber 1 leaves room for one float on the bottom.
func TestInPageBottomFloatsHonourBottomnumber(t *testing.T) {
	line := `\noindent\rule{1pt}{10pt}\par `
	fig := `\begin{figure}[b]\rule{10pt}{20pt}\caption{f}\end{figure}`
	for _, tc := range []struct {
		pre  string
		same bool
	}{{`\setcounter{bottomnumber}{1}`, false}, {`\setcounter{bottomnumber}{2}`, true}} {
		hs, pages := flatLandings(t,
			`\documentclass{article}\begin{document}`+tc.pre+strings.Repeat(line, 20)+
				fig+fig+strings.Repeat(line, 150), 40)
		if len(hs) != 2 {
			t.Fatalf("want 2 floats, got %v", hs)
		}
		if got := pages[0] == pages[1]; got != tc.same {
			t.Errorf("%s: floats on pages %v, same page = %v, want %v", tc.pre, pages, got, tc.same)
		}
	}
}

// \@botroom is \bottomfraction of the column and must strictly exceed the height
// (6016-6018): a 250pt float exceeds the 0.3 default and is not set at the bottom,
// but a "!" float ignores it (6028-6035).
func TestInPageBottomFloatHonoursBottomfraction(t *testing.T) {
	_, pages, at := bottomFloatPage(t, "", "b", "250", 20, 274)
	if pages[at] == 0 {
		t.Errorf("a [b] float taller than \\bottomfraction was set on page 1")
	}
	_, pages, at = bottomFloatPage(t, "", "!b", "250", 20, 274)
	if pages[at] != 0 {
		t.Errorf("a [!b] float landed on page %d, want 1", pages[at]+1)
	}
}

// "!" floats are exempt from \bottomnumber (\@flsetnum, 5947-5953).
func TestInPageUrgentBottomFloatsIgnoreBottomnumber(t *testing.T) {
	line := `\noindent\rule{1pt}{10pt}\par `
	fig := `\begin{figure}[!b]\rule{10pt}{20pt}\caption{f}\end{figure}`
	hs, pages := flatLandings(t,
		`\documentclass{article}\begin{document}\setcounter{bottomnumber}{1}`+strings.Repeat(line, 20)+
			fig+fig+strings.Repeat(line, 150), 40)
	if len(hs) != 2 || pages[0] != 0 || pages[1] != 0 {
		t.Errorf("two [!b] floats with \\bottomnumber 1: heights %v pages %v", hs, pages)
	}
}

// \@bitor\@currtype\@deferlist (4185): a float never passes an earlier float of its
// type still waiting. The [p] figure is deferred; the [b] one after it must not take
// the bottom of page 1.
func TestInPageBottomFloatDoesNotPassADeferredFloatOfItsType(t *testing.T) {
	line := `\noindent\rule{1pt}{10pt}\par `
	hs, pages := flatLandings(t,
		`\documentclass{article}\begin{document}`+strings.Repeat(line, 10)+
			`\begin{figure}[p]\rule{10pt}{60pt}\caption{p}\end{figure}`+
			strings.Repeat(line, 10)+
			`\begin{figure}[b]\rule{10pt}{30pt}\caption{b}\end{figure}`+
			strings.Repeat(line, 150), 40)
	p, b := indexOfHeight(hs, 84), indexOfHeight(hs, 54)
	if p < 0 || b < 0 {
		t.Fatalf("floats not found: %v", hs)
	}
	if pages[b] == 0 || b < p {
		t.Errorf("the [b] float passed the deferred [p] float of its type: heights %v pages %v", hs, pages)
	}
}

// \@flcheckspace charges \textfloatsep to \@reqcolroom for the first bottom float
// (6008-6009, 6016): at 39 lines the page-so-far, the 54pt box and the separation
// still fit the column, at 40 lines the box alone would fit (baseOK) but with the
// separation it does not, so the float waits for page 2.
func TestInPageBottomFloatChargesTheTextFloatSep(t *testing.T) {
	_, pages, at := bottomFloatPage(t, "", "b", "30", 39, 54)
	if pages[at] != 0 {
		t.Errorf("39 lines: the [b] float landed on page %d, want 1", pages[at]+1)
	}
	_, pages, at = bottomFloatPage(t, "", "b", "30", 40, 54)
	if pages[at] != 1 {
		t.Errorf("40 lines: the [b] float landed on page %d, want 2", pages[at]+1)
	}
}

// \@botroom must STRICTLY exceed the float height (6016-6018): with a 216pt column and
// \bottomfraction 0.25 the room is exactly the 54pt box, and the float waits; a
// hair more room takes it. (0.25 and 216 are exact in binary, so no rounding hides
// the equality.)
func TestInPageBottomFloatNeedsStrictlyMoreRoomThanItsHeight(t *testing.T) {
	pre := func(f string) string {
		return `\setlength{\textheight}{216pt}\renewcommand{\bottomfraction}{` + f + `}`
	}
	_, pages, at := bottomFloatPage(t, pre("0.25"), "b", "30", 4, 54)
	if pages[at] == 0 {
		t.Errorf("a float exactly as high as \\@botroom was set on page 1")
	}
	_, pages, at = bottomFloatPage(t, pre("0.26"), "b", "30", 4, 54)
	if pages[at] != 0 {
		t.Errorf("a float with room to spare landed on page %d, want 1", pages[at]+1)
	}
}

// #1024. \@addtocurcol (ltoutput.dtx:4182-4308): once the float passes the first room
// test, a float that is not set here (\@midlist, 4218-4227) is handed to
// \@addtotoporbot (4296-4300), which tries the top and then \@addtobot, and only a
// float refused by all of them reaches \@deferlist (4334). A failed `h` trial must
// therefore not defer the float while `t` or `b` would still take it on this page.
//
// The window where `h` fails and `t`/`b` succeed is a few points wide (\intextsep
// against \textfloatsep), so the test sweeps the anchor's position and the float's
// height and asserts the implication that holds at every point: a float that the bare
// [b] (or [t]) specifier puts on page 1 is on page 1 for [htb] ([ht]) too.
func TestHereFloatThatDoesNotFitFallsThroughToTheOtherAreas(t *testing.T) {
	for _, tc := range []struct{ here, only string }{{"htb", "b"}, {"ht", "t"}} {
		onPage1 := 0
		for lines := 30; lines <= 52; lines++ {
			for _, rule := range []int{30, 34, 38, 42} {
				r := fmt.Sprint(rule)
				_, pOnly, atOnly := bottomFloatPage(t, "", tc.only, r, lines, rule+24)
				_, pHere, atHere := bottomFloatPage(t, "", tc.here, r, lines, rule+24)
				if pOnly[atOnly] != 0 {
					continue
				}
				onPage1++
				if pHere[atHere] != 0 {
					t.Errorf("[%s], %d lines, %dpt rule: [%s] lands on page 1 but [%s] on page %d",
						tc.here, lines, rule, tc.only, tc.here, pHere[atHere]+1)
				}
			}
		}
		if onPage1 == 0 {
			t.Errorf("the sweep never placed [%s] on page 1: it tests nothing", tc.only)
		}
	}
}

// #1024 review. The top branch needs \@colroom > page so far + float + \textfloatsep
// (ltoutput.dtx:6007-6016) besides \@toproom. The last anchor line for which an [ht]
// float still takes the top of page 1 must therefore stop earlier with the default
// 20pt \textfloatsep than with none.
func TestHereFloatTopNeedsTheTextFloatSepInColroom(t *testing.T) {
	last := func(pre string) int {
		best := -1
		for lines := 30; lines <= 52; lines++ {
			_, pages, at := bottomFloatPage(t, pre, "ht", "30", lines, 54)
			if pages[at] == 0 {
				best = lines
			}
		}
		return best
	}
	withSep, noSep := last(""), last(`\setlength{\textfloatsep}{0pt}`)
	if withSep < 30 {
		t.Fatalf("[ht] never took the top of page 1 (last line %d)", withSep)
	}
	if noSep <= withSep {
		t.Errorf("last anchor line with the top taken: %d with 20pt \\textfloatsep, %d with 0pt; the separation must cost room", withSep, noSep)
	}
}

// bottomSeps(n) is \textfloatsep + (n-1)\floatsep (ltoutput.dtx:6121-6123) and
// zero for an empty bottom list: no float, no separation to keep.
func TestBottomSepsIsTheTextFloatSepThenTheFloatSeps(t *testing.T) {
	e := New()
	if err := e.LoadLaTeX(); err != nil {
		t.Fatal(err)
	}
	ts, fs := e.textFloatSep(), e.floatSep()
	if ts == 0 || fs == 0 || ts == fs {
		t.Fatalf("the defaults cannot tell the two apart: \\textfloatsep %d, \\floatsep %d", ts, fs)
	}
	for n, want := range []int{0, ts, ts + fs, ts + 2*fs} {
		if got := e.bottomSeps(n); got != want {
			t.Errorf("bottomSeps(%d) = %s, want %s", n, spToStr(got), spToStr(want))
		}
	}
	if got := e.bottomSeps(-1); got != 0 {
		t.Errorf("bottomSeps(-1) = %s, want 0", spToStr(got))
	}
}

// #1025. \@flupdates (ltoutput.dtx:6116-6125) takes the height plus \textfloatsep
// off \@colroom for the first bottom float and the height plus \floatsep for each
// one after it (6121-6123), and \@flcheckspace (6007-6009) charges the separation
// of the float being tried on top of that. The room kept for the bottom list must
// therefore be the heights + \textfloatsep + (n-1)\floatsep, not the heights +
// \textfloatsep.
//
// Three [b] floats share one anchor. The last anchor line at which all three still
// stand on page 1 is the room the bottom list leaves: a \floatsep of 100pt must cost
// it two separations (both between the three floats), and the reservation that
// missed them cost one.
func TestInPageBottomReservationChargesTheFloatSepBetweenFloats(t *testing.T) {
	line := `\noindent\rule{1pt}{10pt}\par `
	fig := `\begin{figure}[b]\rule{10pt}{20pt}\caption{f}\end{figure}`
	lastFit := func(floatsep string) int {
		last := -1
		for n := 1; n <= 45; n++ {
			hs, pages := flatLandings(t,
				`\documentclass{article}\begin{document}\setcounter{bottomnumber}{3}`+
					`\renewcommand{\bottomfraction}{0.9}\setlength{\floatsep}{`+floatsep+`}`+
					strings.Repeat(line, n)+fig+fig+fig+strings.Repeat(line, 150), 40)
			if len(hs) == 3 && pages[0] == 0 && pages[1] == 0 && pages[2] == 0 {
				last = n
			}
		}
		return last
	}
	none, wide := lastFit("0pt"), lastFit("100pt")
	if none < 0 || wide < 0 {
		t.Fatalf("no anchor line puts three [b] floats on page 1: 0pt %d, 100pt %d", none, wide)
	}
	// A line is about 12pt: two separations of 100pt are 16 lines, one is 8.
	if got := none - wide; got < 14 {
		t.Errorf("\\floatsep 100pt costs %d lines of anchor (0pt: %d, 100pt: %d), want about 16: the separations between the bottom floats are not all reserved",
			got, none, wide)
	}
}
