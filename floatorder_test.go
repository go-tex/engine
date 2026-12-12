// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// floatLandings runs src with the float placer on and returns, for each page, the
// heights (in pt) of the outermost boxes at least minPt tall that are not the text
// block itself, in drawing order: a float shows up as its own box.
func floatLandings(t *testing.T, src string, minPt int) [][]int {
	t.Helper()
	t.Setenv("GOTEX_FLOATS", "1")
	e := New()
	if err := e.LoadLaTeX(); err != nil {
		t.Fatal(err)
	}
	e.SetFont(spMock{})
	if _, err := e.Run(src); err != nil {
		t.Fatal(err)
	}
	var walk func(list []node, out *[]int)
	walk = func(list []node, out *[]int) {
		for _, n := range list {
			b, ok := n.(*boxNode)
			if !ok {
				continue
			}
			if !b.textBlock && b.height >= minPt*unity {
				*out = append(*out, int(b.height/unity))
				continue
			}
			walk(b.list, out)
		}
	}
	var res [][]int
	for _, p := range e.Pages() {
		var hs []int
		walk(p.list, &hs)
		res = append(res, hs)
	}
	return res
}

func floatOrderDoc(floats string) string {
	line := `\noindent\rule{1pt}{10pt}\par `
	return `\documentclass{article}\begin{document}` + strings.Repeat(line, 4) +
		floats + strings.Repeat(line, 120)
}

// tallAndSmall returns the reading-order index and page of the first float at
// least 200pt tall and of the first one between 20 and 100pt.
func tallAndSmall(t *testing.T, doc string) (iTall, iSmall int, pages []int, hs []int) {
	t.Helper()
	for p, page := range floatLandings(t, doc, 20) {
		for _, h := range page {
			hs = append(hs, h)
			pages = append(pages, p)
		}
	}
	iTall, iSmall = -1, -1
	for i, h := range hs {
		if h >= 200 && iTall < 0 {
			iTall = i
		}
		if h >= 20 && h < 100 && iSmall < 0 {
			iSmall = i
		}
	}
	if iTall < 0 || iSmall < 0 {
		t.Fatalf("floats not found: heights %v", hs)
	}
	return
}

// ltoutput.dtx:4767 (\@addtonextcol), 4199: \@addtocurcol defers a float whose type is already on
// \@deferlist. Figure 2 is [b] and taller than \bottomfraction of the column, so it
// cannot go to the bottom and is deferred; figure 3 is [b] and small, would fit the
// bottom, and must NOT overtake it.
func TestSmallFloatDoesNotOvertakeADeferredFloatOfItsType(t *testing.T) {
	iTall, iSmall, pages, hs := tallAndSmall(t, floatOrderDoc(
		`\begin{figure}[b]\rule{10pt}{200pt}\caption{two}\end{figure}`+
			`\begin{figure}[b]\rule{10pt}{20pt}\caption{three}\end{figure}`))
	if iSmall < iTall {
		t.Errorf("figure 3 (page %d) was placed before the deferred figure 2 (page %d): %v",
			pages[iSmall]+1, pages[iTall]+1, hs)
	}
}

// \@currtype is a bit per float type (ltoutput.dtx:3871-3892, \@bitor): a TABLE is
// not blocked by a deferred FIGURE and may take the bottom of the page the figure
// could not.
func TestTableMayOvertakeADeferredFigure(t *testing.T) {
	iTall, iSmall, pages, hs := tallAndSmall(t, floatOrderDoc(
		`\begin{figure}[b]\rule{10pt}{200pt}\caption{fig}\end{figure}`+
			`\begin{table}[b]\rule{10pt}{20pt}\caption{tab}\end{table}`))
	if iSmall > iTall {
		t.Errorf("the table (page %d) did not pass the deferred figure (page %d): %v",
			pages[iSmall]+1, pages[iTall]+1, hs)
	}
}

// The same rule at the top: a figure restricted to [b] and too tall stays deferred,
// and a later figure that allows the top must not take the page's top ahead of it.
func TestTopFloatDoesNotOvertakeASkippedFloatOfItsType(t *testing.T) {
	iTall, iSmall, pages, hs := tallAndSmall(t, floatOrderDoc(
		`\begin{figure}[b]\rule{10pt}{200pt}\caption{two}\end{figure}`+
			`\begin{figure}[t]\rule{10pt}{20pt}\caption{three}\end{figure}`))
	if iSmall < iTall {
		t.Errorf("figure 3 (page %d) was placed before the deferred figure 2 (page %d): %v",
			pages[iSmall]+1, pages[iTall]+1, hs)
	}
}

// The \textfraction eviction defers the last top float again; a later float of its
// type that stayed on the bottom must go back with it (ltoutput.dtx:4767), or it
// lands ahead of the float it follows.
func TestEvictedTopFloatTakesLaterBottomFloatOfItsTypeBack(t *testing.T) {
	line := `\noindent\rule{1pt}{10pt}\par `
	iTall, iSmall, pages, hs := tallAndSmall(t,
		`\documentclass{article}\begin{document}`+strings.Repeat(line, 38)+
			`\begin{figure}[t]\rule{10pt}{340pt}\caption{two}\end{figure}`+
			`\begin{figure}[b]\rule{10pt}{40pt}\caption{three}\end{figure}`+
			strings.Repeat(line, 120))
	if iSmall < iTall {
		t.Errorf("figure 3 (page %d) was placed before the evicted figure 2 (page %d): %v",
			pages[iSmall]+1, pages[iTall]+1, hs)
	}
}

// A float that allows only the top never rides the bottom: with \topnumber 1 a
// deferred [t] float waits for the next page instead of taking the bottom slot it
// is not allowed.
func TestTopOnlyFloatNeverTakesTheBottom(t *testing.T) {
	line := `\noindent\rule{1pt}{10pt}\par `
	fig := `\begin{figure}[t]\rule{10pt}{40pt}\caption{f}\end{figure}`
	var hs, pages []int
	for p, page := range floatLandings(t,
		`\documentclass{article}\begin{document}\setcounter{topnumber}{1}`+strings.Repeat(line, 49)+
			fig+fig+fig+fig+strings.Repeat(line, 120), 40) {
		for _, h := range page {
			hs = append(hs, h)
			pages = append(pages, p)
		}
	}
	if len(hs) != 4 {
		t.Fatalf("want 4 floats, got heights %v", hs)
	}
	// The first pair is placed in the page being built; the last two are deferred to a
	// page start, where \topnumber 1 admits one and the bottom is closed to a [t] float.
	if pages[2] == pages[3] {
		t.Errorf("the last two top-only floats share page %d: pages %v", pages[2]+1, pages)
	}
}
