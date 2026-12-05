// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// go-tex/engine#964: an [h]/[!h] float is placed by \@addtocurcol (ltoutput.dtx:4125-4232)
// in the running column only when the room left on the page exceeds what the page
// already holds plus the float; otherwise it is deferred, `h` having been changed to
// `ht` by \@resethfps (ltoutput.dtx:5900-5914), so it lands WHOLE at the top of the
// next page. A float is never split. Witness: arXiv 2403.10748, an \begin{algorithm}[!h]
// set inline split across pages (34 pages against the reference's 33).

// hereRun compiles src with the placer on and returns the pages.
func hereRun(t *testing.T, src string) []*boxNode {
	t.Helper()
	t.Setenv("GOTEX_FLOATS", "1")
	e := New()
	if err := e.LoadLaTeX(); err != nil {
		t.Fatal(err)
	}
	e.SetFont(spMock{})
	if _, err := e.Run(`\documentclass{article}\begin{document}` + src); err != nil {
		t.Fatal(err)
	}
	return e.Pages()
}

// zBody is a float body of 20 text lines, each carrying "Zline": tall enough that
// set inline at the foot of a page it is split between two pages.
var zBody = strings.Repeat(`Zline\par `, 20)

// 60 repetitions fill about 370pt of the 550pt page, so the 240pt body no longer fits
// at the anchor.
var hereBefore = strings.Repeat(`Opening paragraph of some length to fill the page. `, 60) + `\par`

// zPages lists the 1-based pages that carry a Zline, and whether the first of them
// opens with it (no "Opening" text above it).
func zPages(pages []*boxNode) (on []int, atTop bool) {
	for pi, p := range pages {
		txt := mvlText(p.list)
		z := strings.Index(txt, "Zline")
		if z < 0 {
			continue
		}
		if len(on) == 0 {
			atTop = !strings.Contains(txt[:z], "Opening")
		}
		on = append(on, pi+1)
	}
	return
}

func checkWholeOnNextPage(t *testing.T, name string, pages []*boxNode) {
	t.Helper()
	on, atTop := zPages(pages)
	if len(on) != 1 {
		t.Fatalf("%s: the float is never split, it must sit on ONE page; it is on pages %v", name, on)
	}
	if on[0] < 2 {
		t.Errorf("%s: it should have been deferred past page 1, it is on page %d", name, on[0])
	}
	if !atTop {
		t.Errorf("%s: a deferred float goes to the TOP of its page, text precedes it", name)
	}
}

func TestFloatHereThatFitsStaysAtItsAnchor(t *testing.T) {
	for _, spec := range []string{"[h]", "[!h]"} {
		src := strings.Repeat(`Opening paragraph. `, 6) + `\par` +
			`\begin{figure}` + spec + `\rule{10pt}{60pt}\caption{Plot}\end{figure}` +
			strings.Repeat(`Closing paragraph. `, 6) + `\par`
		pages := hereRun(t, src)
		if len(pages) != 1 {
			t.Fatalf("%s: want one page, got %d", spec, len(pages))
		}
		txt := mvlText(pages[0].list)
		o, f, c := strings.Index(txt, "Opening"), strings.Index(txt, "Figure1:Plot"), strings.Index(txt, "Closing")
		if o < 0 || f < o || c < f {
			t.Errorf("%s: a float that fits must stay between its two paragraphs: %q", spec, txt)
		}
	}
}

func TestFloatHereTooTallLandsWholeOnTheNextPage(t *testing.T) {
	after := strings.Repeat(`Closing paragraph. `, 20) + `\par`
	for _, env := range []string{"figure", "algorithm"} {
		for _, spec := range []string{"[h]", "[!h]", "[h!]"} {
			src := hereBefore + `\begin{` + env + `}` + spec + zBody + `\caption{Tall}\end{` + env + `}` + after
			checkWholeOnNextPage(t, env+spec, hereRun(t, src))
		}
	}
}

// \@resethfps (ltoutput.dtx:5900-5914): a lone h / !h becomes ht / !ht; anything else
// is left alone.
func TestFloatSpecifierResetsALoneH(t *testing.T) {
	for in, want := range map[string]string{
		"h": "ht", "!h": "!ht", "h!": "h!t", "ht": "ht", "!ht": "!ht", "hb": "hb", "tbp": "tbp", "!t": "!t", "p": "p",
	} {
		if got := floatSpecifier(in); got != want {
			t.Errorf("floatSpecifier(%q) = %q, want %q", in, got, want)
		}
	}
}

// [h!] is [!h]: \@fpstype does not care about the order of the letters. A deferred one
// must be offered the top of the NEXT page, not wait for the end of the document
// (2406.13839: [h!] floats piled up and made 36 pages against the reference's 23).
func TestFloatHereBangAfterHDefersToTheNextPageTop(t *testing.T) {
	after := strings.Repeat(`Closing paragraph of some length to fill the page. `, 200) + `\par`
	for _, spec := range []string{"[!h]", "[h!]"} {
		src := hereBefore + `\begin{figure}` + spec + zBody + `\caption{Tall}\end{figure}` + after
		on, atTop := zPages(hereRun(t, src))
		if len(on) != 1 || on[0] != 2 || !atTop {
			t.Errorf("%s: the float should open page 2, got pages %v atTop=%v", spec, on, atTop)
		}
	}
}

// \newfloat types (float.sty) are floats too, so an [h] one of them defers whole.
func TestFloatHereNewfloatTypeGoesThroughTheFloat(t *testing.T) {
	src := `\newfloat{program}{tbp}{lop}` + hereBefore +
		`\begin{program}[h]` + zBody + `\caption{Tall}\end{program}` +
		strings.Repeat(`Closing paragraph. `, 20) + `\par`
	checkWholeOnNextPage(t, "program[h]", hereRun(t, src))
}

// A `center` at the top of a float body adds NO \topsep above it: \@xfloat runs
// \@floatboxreset, whose \@setminipage makes the first list skip its \addvspace
// (latex.ltx \@floatboxreset). Its closing \topsep stays. gotex:reference tectonic 0.17.0:
// a [htbp] figure holding \begin{center}…\caption…\end{center} sets the text after it
// 33.88pt under the caption, the same as \centering plus one \topsep (10pt) below. Before,
// the captured float box carried 10pt more above the figure: 9.9pt measured on arXiv
// 2204.01369, which pushed a page break and lost a page.
func TestCenterAtTheTopOfAHereFloatAddsNoTopsepAbove(t *testing.T) {
	doc := func(open, shut string) int {
		src := `Before.\par\begin{figure}[htbp]` + open + `\rule{10pt}{50pt}\caption{Plot}` + shut +
			`\end{figure}After.\par`
		pages := hereRun(t, src)
		if len(pages) != 1 {
			t.Fatalf("want one page, got %d", len(pages))
		}
		// the distance from the page top down to the line holding "After": descend into
		// the vertical boxes until a node of the list itself carries the text.
		list, h := pages[0].list, 0
		for {
			next := -1
			for i, n := range list {
				if strings.Contains(mvlText([]node{n}), "After") {
					next = i
					break
				}
				h += vContribution(n)
			}
			if next < 0 {
				t.Fatal("no After line on the page")
			}
			b, ok := list[next].(*boxNode)
			if !ok || b.kind != vbox || len(b.list) == 0 {
				return h
			}
			list = b.list
		}
	}
	withCenter := doc(`\begin{center}`, `\end{center}`)
	plain := doc(`\centering`, ``)
	if d := withCenter - plain; d < 9*65536 || d > 11*65536 {
		t.Errorf("center adds %.2fpt over \\centering, want the one closing \\topsep (10pt)", float64(d)/65536)
	}
}
