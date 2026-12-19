// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import "testing"

// applyBaselineStretch honors a native \renewcommand{\baselinestretch}{f} at
// \begin{document}: the active \baselineskip becomes the single-spaced reference
// times f. A value of 1 (or the default) changes nothing.
func TestBaselineStretchNativeApplied(t *testing.T) {
	cases := []struct {
		def  string
		want int // TeX-exact product of 786432sp (12pt) in scaled points
	}{
		{"", 786432}, // default \baselinestretch is 1
		{`\renewcommand{\baselinestretch}{1.5}`, 1179648},    // stretch
		{`\renewcommand{\baselinestretch}{0.9}`, 707784},     // compression
		{`\renewcommand{\baselinestretch}{1}`, 786432},       // explicit single: no-op
		{`\renewcommand{\baselinestretch}{garbage}`, 786432}, // malformed: unchanged
	}
	for _, c := range cases {
		e := New()
		e.LoadLaTeX()
		e.SetFont(spMock{})
		if _, err := e.Run(c.def + `\begin{document}Text.\end{document}`); err != nil {
			t.Fatalf("%q: %v", c.def, err)
		}
		if e.baselineskip != c.want {
			t.Errorf("def %q: baselineskip=%d, want %d (base %d)",
				c.def, e.baselineskip, c.want, e.baseBaselineskip)
		}
	}
}

// setspace's size-adjusted spacing is NOT clobbered by the \begin{document} hook:
// \onehalfspacing sets the baseline skip itself (explicitStretch), so
// applyBaselineStretch leaves it alone even though \baselinestretch may read 1.
func TestBaselineStretchDoesNotClobberSetspace(t *testing.T) {
	e := New()
	e.LoadLaTeX()
	e.SetFont(spMock{})
	if _, err := e.Run(`\onehalfspacing\begin{document}Text.\end{document}`); err != nil {
		t.Fatal(err)
	}
	if !e.explicitStretch {
		t.Fatal("\\onehalfspacing did not mark an explicit stretch")
	}
	want := 983040 // 12pt x 1.25 at the 10pt default, TeX-exact
	if e.baselineskip != want {
		t.Errorf("onehalfspacing baselineskip=%d, want the size-adjusted %d (not reset by the hook)",
			e.baselineskip, want)
	}
}
