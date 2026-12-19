// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import "testing"

// \tracingpages prints tex.web §987 and §1005-1006 lines. The fixture is the one of
// TestPageDepthIsNotChargedAgainstVsize (three boxes 10pt tall, 2pt deep, a zero glue
// after each, \vsize 34pt, \maxdepth 5pt), worked by hand from the WEB source:
// page_total at each glue is 10, 22, 34 (the depth is not charged), the badness is
// inf_bad twice and then 0 at the exact fit, and each is the new champion (c <=
// least_page_cost), hence the #.
func TestTracingPagesPrintsTheWebLines(t *testing.T) {
	e, err := buildEngine(Options{}, true)
	if err != nil {
		t.Fatalf("buildEngine: %v", err)
	}
	if _, err := e.Run(`\tracingpages=1 `); err != nil {
		t.Fatal(err)
	}
	e.setNamedSkip("topskip", glueSpec{})
	e.setNamedDimen("maxdepth", ptToSP(5))
	e.vsize = ptToSP(34)
	var l []node
	for i := 0; i < 3; i++ {
		l = append(l, &boxNode{height: ptToSP(10), depth: ptToSP(2)}, glueNode{})
	}
	if got := e.findPageBreak(l, 0); got != 5 {
		t.Fatalf("breaks at %d, want 5", got)
	}
	const want = "%% goal height=34.0, max depth=5.0\n" +
		"% t=10.0 g=34.0 b=10000 p=0 c=100000#\n" +
		"% t=22.0 g=34.0 b=10000 p=0 c=100000#\n" +
		"% t=34.0 g=34.0 b=0 p=0 c=0#"
	if got := trimNL(e.out.String()); got != want {
		t.Errorf("trace:\n%s\nwant:\n%s", got, want)
	}
}

// With \tracingpages=0 nothing is printed, which is the control of the test above.
func TestTracingPagesOffPrintsNothing(t *testing.T) {
	e, err := buildEngine(Options{}, true)
	if err != nil {
		t.Fatal(err)
	}
	e.setNamedSkip("topskip", glueSpec{})
	e.vsize = ptToSP(34)
	e.findPageBreak([]node{&boxNode{height: ptToSP(10)}, glueNode{}}, 0)
	if got := e.out.String(); got != "" {
		t.Errorf("printed %q with \\tracingpages=0", got)
	}
}

// print_scaled (§103) is the shortest decimal that reads back to the same sp.
func TestPrintScaled(t *testing.T) {
	for _, c := range []struct {
		sp   int
		want string
	}{{0, "0.0"}, {65536, "1.0"}, {-32768, "-0.5"}, {1, "0.00002"}, {ptToSP(547) + 7209, "547.11"}} {
		if got := printScaled(c.sp); got != c.want {
			t.Errorf("printScaled(%d)=%q want %q", c.sp, got, c.want)
		}
	}
}
