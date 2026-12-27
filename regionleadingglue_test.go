// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"math"
	"testing"
)

// The page builder deletes glue, kerns and penalties that arrive while the current
// page holds no box (tex.web §1000, "If the current page is empty and node p is to
// be deleted"). A mark or a whatsit is contributed and leaves the page empty, so it
// does not end the deleting. The start of a two-column region is such an empty page,
// and each column is one, so each takes its own \topskip (§1001).

// lastPageTop is the topmost baseline of the last of want pages.
func lastPageTop(t *testing.T, src string, want int) float64 {
	t.Helper()
	src = `\documentclass{article}\begin{document}` + src + `\end{document}`
	pages, err := CompileToSVGPages([]byte(src), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != want {
		t.Fatalf("%d pages, want %d for %q", len(pages), want, src)
	}
	return firstBaselineY(t, pages[want-1])
}

func TestColumnRegionDiscardsWhatPrecedesItsFirstBox(t *testing.T) {
	plain := lastPageTop(t, `first\par \twocolumn second`, 2)
	for name, lead := range map[string]string{
		"vskip":             `\vskip12pt `,
		"kern":              `\kern12pt `,
		"penalty then skip": `\penalty0 \vskip12pt `,
		"after a mark":      `\mark{m}\vskip12pt `,
		"after a special":   `\special{x}\vskip12pt `,
		"after a write":     `\write-1{x}\vskip12pt `,
		"after page style":  `\thispagestyle{empty}\markboth{a}{b}\vskip12pt `,
	} {
		got := lastPageTop(t, `first\par \twocolumn `+lead+`second`, 2)
		if math.Abs(got-plain) > 0.01 {
			t.Errorf("%s: first baseline %.2f, want %.2f", name, got, plain)
		}
	}
}

// \vspace* puts a rule before its glue, and a rule is a box to the page builder.
func TestColumnRegionKeepsVspaceStar(t *testing.T) {
	plain := lastPageTop(t, `first\par \twocolumn second`, 2)
	got := lastPageTop(t, `first\par \twocolumn \vspace*{12pt}second`, 2)
	if got-plain < 12 {
		t.Errorf("\\vspace*{12pt}: first baseline %.2f, plain %.2f, want at least 12 lower", got, plain)
	}
}

// Every column starts where a one-column page does: its first baseline is set by
// \topskip, however many lines the column holds.
func TestEachColumnTakesItsOwnTopskip(t *testing.T) {
	page := lastPageTop(t, `second`, 1)
	for name, src := range map[string]string{
		"one line":      `first\par \twocolumn second`,
		"three lines":   `first\par \twocolumn second\par two\par three`,
		"later columns": `first\par \twocolumn a\par b\newpage c\par d\newpage second\par e`,
	} {
		want := 2
		if name == "later columns" {
			want = 3
		}
		if got := lastPageTop(t, src, want); math.Abs(got-page) > 0.01 {
			t.Errorf("%s: first baseline %.2f, a one-column page has %.2f", name, got, page)
		}
	}
}
