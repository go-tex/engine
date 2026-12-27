// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// A column switch belongs to the page. Inside a box the current vertical list is the
// box's own, so a switch there recorded positions in that list as page boundaries,
// and the next one sliced the list past its end.
//
// arXiv 2606.03479 and 2607.22534 both write \twocolumn[{\maketitle …}]. LaTeX sets
// the span inside a box with \col@number one (latex.ltx \@topnewpage), so
// \maketitle there runs \@maketitle in place instead of its own \twocolumn
// (article.cls); tectonic puts title and text together in the span.
func TestColumnSwitchInsideABoxLeavesThePageAlone(t *testing.T) {
	const head = `\documentclass[twocolumn]{article}\title{TITLEWORD}\author{AUTHORWORD}\begin{document}`
	box := func(body string) string {
		return head + `BEFORE.\par\begin{minipage}{3cm}` + body + `\end{minipage} AFTER.\end{document}`
	}
	for _, c := range []struct {
		name, src string
		once      []string // each must be on the pages exactly once
	}{
		// The hbox cases come first: without its guard they go wrong without
		// crashing, so an assertion reports it before a later case panics.
		{"twocolumn in an hbox", head + `BEFORE.\par\hbox{\twocolumn[INNER]} AFTER.\end{document}`,
			[]string{"BEFORE", "INNER", "AFTER"}},
		{"onecolumn in an hbox", head + `BEFORE.\par\hbox{\onecolumn INNER} AFTER.\end{document}`,
			[]string{"BEFORE", "INNER", "AFTER"}},
		{"maketitle in a span", head + `\twocolumn[{\maketitle SPANEND}] BODY.\end{document}`,
			[]string{"TITLEWORD", "AUTHORWORD", "SPANEND", "BODY"}},
		{"twocolumn in a span", head + `\twocolumn[{FIRST \twocolumn[INNER] LAST}] BODY.\end{document}`,
			[]string{"FIRST", "INNER", "LAST", "BODY"}},
		{"twocolumn in a minipage", box(`FIRST \twocolumn[INNER] LAST`),
			[]string{"BEFORE", "FIRST", "INNER", "LAST", "AFTER"}},
		// The box's list is longer than the page's, so the boundary \onecolumn
		// recorded from it was past the end of the page's list.
		{"onecolumn in a long minipage", box(`A\par B\par C\par D\par E\par F\par \onecolumn LAST`),
			[]string{"BEFORE", "LAST", "AFTER"}},
		{"double float in a minipage", box(`\begin{figure*}INNER\end{figure*}`),
			[]string{"BEFORE", "INNER", "AFTER"}},
		{"revtex body hook in a minipage", box(`KEPT\par\csname gotex@revtexbodytwocol\endcsname`),
			[]string{"BEFORE", "KEPT", "AFTER"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := c.src
			if strings.Contains(src, "revtexbodytwocol") {
				src = strings.Replace(src, `\documentclass[twocolumn]{article}`,
					`\documentclass[reprint,aps]{revtex4-2}`, 1)
			}
			e, err := compile([]byte(src), Options{Lenient: true})
			if err != nil {
				t.Fatal(err)
			}
			text := pageText(e)
			for _, w := range c.once {
				if n := strings.Count(text, w); n != 1 {
					t.Errorf("%q is on the pages %d times, want once: %q", w, n, text)
				}
			}
			// revtex opens its region from this hook alone, so from a box it
			// must open none.
			if strings.Contains(src, "revtex4-2") && len(e.colRegions) != 0 {
				t.Errorf("the hook took a box's list as the page's span: %+v", e.colRegions)
			}
			if len(e.colRegions) > 1 {
				t.Errorf("a switch inside a box opened a region: %+v", e.colRegions)
			}
			for _, r := range e.colRegions {
				if r.cols != 2 {
					t.Errorf("a switch inside a box changed the page's columns: %+v", e.colRegions)
				}
			}
		})
	}
}

// \includepdf leaves two-column mode for its pages and comes back; inside a box
// there is no page to leave.
func TestIncludepdfInsideABoxLeavesThePageColumnsAlone(t *testing.T) {
	var calls []int
	withStubPageRasterizer(t, &calls)
	e := New()
	if err := e.LoadLaTeX(); err != nil {
		t.Fatal(err)
	}
	e.SetFont(spMock{})
	if _, err := e.Run(`\twocolumn BEFORE\par\vbox{A\par B\par C\par D\par \includepdf[pages={1}]{testdata/stub.pdf}} AFTER`); err != nil {
		t.Fatal(err)
	}
	if len(e.colRegions) != 1 || e.colRegions[0].cols != 2 {
		t.Errorf("regions %+v, want the one two-column region", e.colRegions)
	}
	if len(calls) != 1 {
		t.Errorf("asked for %v, want the page", calls)
	}
}
