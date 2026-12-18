// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// printScaled is tex.web §103; these values are the ones the reference prints.
func TestPrintScaled(t *testing.T) {
	for _, c := range []struct {
		sp   int
		want string
	}{
		{0, "0.0"},
		{unity, "1.0"},
		{10 * unity, "10.0"},
		{1, "0.00002"},
		{unity / 2, "0.5"},
		{-unity * 3 / 2, "-1.5"},
		{unity * 643, "643.0"},
		{unity / 3, "0.33333"},
	} {
		if got := printScaled(c.sp); got != c.want {
			t.Errorf("printScaled(%d) = %q, want %q", c.sp, got, c.want)
		}
	}
}

func TestPrintTotals(t *testing.T) {
	p := pageSoFar{total: 10 * unity, stretch: [4]int{unity, 0, 2 * unity, 0}, shrink: unity / 2}
	if got, want := p.printTotals(), "10.0 plus 1.0 plus 2.0fill minus 0.5"; got != want {
		t.Errorf("printTotals = %q, want %q", got, want)
	}
}

// The goal line is printed ONCE per page (tex.web §987), with the page's real
// \maxdepth, and a search run with the trace off (the float placer's trials and
// retries) prints nothing.
func TestPageTraceGoalOncePerCommittedBreak(t *testing.T) {
	t.Setenv("GOTEX_TRACEPAGES", "1")
	list := []node{
		&boxNode{height: ptToSP(10), depth: ptToSP(2)}, glueNode{},
		&boxNode{height: ptToSP(10), depth: ptToSP(2)}, glueNode{},
	}
	e := New()
	e.setNamedSkip("topskip", glueSpec{})
	e.setNamedDimen("maxdepth", ptToSP(4))
	e.vsize = ptToSP(100)

	e.findPageBreakT(list, 0, false)
	if e.pageTraceBuf != nil {
		t.Fatalf("a trial search (trace=false) printed: %q", e.pageTraceBuf.String())
	}
	e.findPageBreakT(list, 0, true)
	got := e.pageTraceBuf.String()
	const goal = "%% goal height=100.0, max depth=4.0\n"
	if len(got) < len(goal) || got[:len(goal)] != goal {
		t.Fatalf("trace must open with %q, got %q", goal, got)
	}
	if n := strings.Count(got, "%% goal"); n != 1 {
		t.Errorf("%d goal lines for one page, want 1:\n%s", n, got)
	}
}
