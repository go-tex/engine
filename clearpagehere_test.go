// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// go-tex/engine#985 review: arXiv 2308.07586 repeats
//
//	\clearpage \begin{table}[h] … \end{table} \clearpage
//
// In LaTeX each [h] table is set on the empty page \clearpage leaves, and the second
// \clearpage ends that page before any later text (\@doclearpage, ltoutput.dtx).
// Every table was captured at the same anchor, deferred without a here-test, and
// stacked with the text that followed (40 pages became 39).

func hereTable(n string) string {
	return `\begin{table}[h]\rule{10pt}{150pt}\caption{Cap` + n + `}\end{table}`
}

func pagesHolding(pages []*boxNode, needle string) []int {
	var on []int
	for i, p := range pages {
		if strings.Contains(mvlText(p.list), needle) {
			on = append(on, i+1)
		}
	}
	return on
}

// \@addtocurcol (ltoutput.dtx:4150-4182): an [h] float whose own sum fits the column
// (colroom > reqcolroom) but not with the \intextsep above it is NOT set here; with `h`
// become `ht` it goes on to \@addtotoporbot (ltoutput.dtx:4296-4300) and takes the top
// of THIS page, the text after it flowing to the next (go-tex/engine#1024).
func TestHereFloatThatMissesByIntextsepIsDeferred(t *testing.T) {
	src := strings.Repeat(`Opening paragraph of some length to fill the page. `, 51) + `\par ` +
		`\begin{figure}[h]\rule{10pt}{100pt}\caption{ZZ}\end{figure}` +
		strings.Repeat(`Closing paragraph. `, 30) + `\par`
	pages := hereRun(t, src)
	if len(pages) != 2 {
		t.Fatalf("want 2 pages (text, then the deferred float), got %d", len(pages))
	}
	p1, p2 := mvlText(pages[0].list), mvlText(pages[1].list)
	if !strings.Contains(p1, "Figure1") || strings.Contains(p1, "Closing") {
		t.Errorf("page 1 must hold the float at its top and not the closing text: %q", p1)
	}
	if strings.Contains(p2, "Figure1") || !strings.Contains(p2, "Closing") {
		t.Errorf("page 2 must hold the text pushed off page 1: %q", p2)
	}
}

// The room arithmetic can pass while the page breaker, which also charges the page's
// footnotes, refuses the trial (the break falls at or before the anchor). Such a float
// is not set here: setting it there would end the page BEFORE it and drag the text
// after it onto the next page. Removing the `trialEnd > at+1` guard does that. It
// takes the top of the page instead (ltoutput.dtx:4296-4300).
func TestHereFloatRefusedByTheTrialBreakIsNotSetHere(t *testing.T) {
	src := strings.Repeat(`Opening paragraph of some length to fill the page. `, 34) + `\par `
	for i := 0; i < 6; i++ {
		src += `Footnoted text.\footnote{A note that is quite long and takes a line or two of the page bottom.}\par `
	}
	src += `\begin{figure}[h]\rule{10pt}{100pt}\caption{ZZ}\end{figure}` +
		strings.Repeat(`Closing paragraph. `, 30) + `\par`
	pages := hereRun(t, src)
	if len(pages) != 2 {
		t.Fatalf("want 2 pages (all the text, then the float), got %d", len(pages))
	}
	p1, p2 := mvlText(pages[0].list), mvlText(pages[1].list)
	if !strings.Contains(p1, "Figure1") || strings.Contains(p1, "Closing") {
		t.Errorf("page 1 must hold the float at its top and not the closing text: %q", p1)
	}
	if strings.Contains(p2, "Figure1") || !strings.Contains(p2, "Closing") {
		t.Errorf("page 2 must hold the text pushed off page 1: %q", p2)
	}
}

// A float written right before \clearpage belongs to the page it ends: set here when
// it fits (the barrier's own index is its anchor), not sent to a float page.
func TestHereFloatBeforeClearpageStaysOnItsPage(t *testing.T) {
	src := `Intro paragraph.\par` + hereTable("A") + `\clearpage Closing paragraph.\par`
	pages := hereRun(t, src)
	on := pagesHolding(pages, "CapA")
	if len(on) != 1 || on[0] != 1 {
		t.Errorf("the table fits page 1 and must stay there, got pages %v of %d", on, len(pages))
	}
}

// The flush a \clearpage forces is bounded by the page cap like every other emitter of
// float pages: a document with more floats waiting than maxPages must stop at the cap.
func TestClearpageFlushStopsAtThePageCap(t *testing.T) {
	src := strings.Repeat(`\begin{figure}[t]\rule{10pt}{400pt}\caption{F}\end{figure}`, maxPages+200) + `\clearpage Tail.`
	t.Setenv("GOTEX_FLOATS", "1")
	e := New()
	if err := e.LoadLaTeX(); err != nil {
		t.Fatal(err)
	}
	e.SetFont(spMock{})
	if _, err := e.Run(`\documentclass{article}\begin{document}` + src); err != nil {
		t.Fatal(err)
	}
	if n := len(e.Pages()); n != maxPages {
		t.Errorf("got %d pages, want the cap %d", n, maxPages)
	}
	if n := e.skippedCS["gotex@pagelimit"]; n != 1 {
		t.Errorf("the cap was recorded %d times, want exactly once (the flush stops at it)", n)
	}
}

func TestClearpageIsolatesHereTables(t *testing.T) {
	src := `Intro paragraph.\par\clearpage` + hereTable("A") + `\clearpage` + hereTable("B") +
		`\clearpage` + hereTable("C") + `\clearpage Closing paragraph.\par`
	pages := hereRun(t, src)
	for _, c := range []string{"CapA", "CapB", "CapC"} {
		on := pagesHolding(pages, c)
		if len(on) != 1 {
			t.Fatalf("%s on pages %v, want one", c, on)
		}
		txt := mvlText(pages[on[0]-1].list)
		if strings.Contains(txt, "Intro") || strings.Contains(txt, "Closing") {
			t.Errorf("%s: its page must hold nothing but the table, got %q", c, txt)
		}
	}
	if len(pages) != 5 {
		t.Errorf("want 5 pages (text, 3 tables, text), got %d", len(pages))
	}
}
