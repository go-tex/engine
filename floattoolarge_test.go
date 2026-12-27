// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// A float no taller than \textheight keeps its height and depth; a taller one is
// recorded as exactly \textheight.
func TestClampFloatOnlyShrinksOversizedBoxes(t *testing.T) {
	for _, c := range []struct{ h, d, wantH, wantD int }{
		{60, 30, 60, 30},
		{70, 30, 70, 30},
		{80, 30, 100, 0},
	} {
		b := &boxNode{height: c.h, depth: c.d}
		clampFloat(b, 100)
		if b.height != c.wantH || b.depth != c.wantD {
			t.Errorf("clampFloat(%d+%d, 100) = %d+%d, want %d+%d", c.h, c.d, b.height, b.depth, c.wantH, c.wantD)
		}
	}
}

// \@largefloatcheck (latex.ltx:13075-13082) records a float taller than \textheight as
// exactly \textheight tall. Without it no float page accepts the float, it stays on
// \@deferlist, and every later float of its type waits behind it to the end of the
// document (2111.13456: 30 pages became 31).
func TestFloatTallerThanThePageDoesNotBlockTheQueue(t *testing.T) {
	body := wlines(1, 5, "") +
		`\begin{figure}[!htb]\rule{1pt}{2000pt}\end{figure}` + "\n" +
		`\begin{figure}[tbp]WFIG\end{figure}` + "\n" +
		wlines(6, 100, "") +
		`\clearpage` + "\n" +
		wlines(101, 200, "")
	src := `\documentclass{article}\begin{document}` + "\n" + body + `\end{document}`
	e, err := compile([]byte(src), Options{Lenient: true})
	if err != nil {
		t.Fatal(err)
	}
	at := -1
	for i, p := range e.Pages() {
		var b strings.Builder
		collectChars([]node{p}, &b)
		t.Logf("page %d: %d chars, fig=%v", i+1, len(b.String()), strings.Contains(b.String(), "WFIG"))
		if strings.Contains(b.String(), "WFIG") {
			at = i
		}
	}
	if at < 0 || at >= len(e.Pages())-1 {
		t.Errorf("the second figure is on page %d of %d, want it before the last page", at+1, len(e.Pages()))
	}
}
