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

// #1003 review: floats sent back by the \textfraction eviction rejoin the queue at the
// place their anchor gives, not ahead of the floats of other types queued between
// them. Figure 2 [t] is evicted; the [p] table was anchored before figure 3 [b], so
// the end-of-document float page must draw figure 2, the table, figure 3.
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
	if fig3 < tab {
		t.Errorf("figure 3 (page %d) was drawn before the earlier table (page %d): %v", pages[fig3]+1, pages[tab]+1, hs)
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
