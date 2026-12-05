// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import "testing"

// ⭐ A HEADING DIRECTLY AFTER A HEADING GETS NO BEFORE-SKIP: \if@nobreak.
//
// latex.ltx:12774-12778 (\@startsection):
//
//	\if@nobreak \everypar{}\else \addpenalty\@secpenalty\addvspace\@tempskipa \fi
//
// \@afterheading sets \@nobreaktrue and only a paragraph clears it, so in
// \section{Alpha}\subsection{Beta} the subsection adds neither its beforeskip nor
// its \penalty -300. Between the two heading boxes tectonic 0.17.0 leaves 9.913pt,
// the section's afterskip (2.3ex) alone. An unconditional \addvspace made it
// 14.007pt (go-tex/engine#985 review).
//
// gotex:reference tectonic 0.17.0 -- \section{Alpha}\subsection{Beta}, glue between
// the two heading boxes: 9.913pt
func TestHeadingAfterHeadingTakesNoBeforeSkip(t *testing.T) {
	e, err := buildEngine(Options{Lenient: true}, true)
	if err != nil {
		t.Fatalf("buildEngine: %v", err)
	}
	if _, err := e.Run(`\documentclass{article}\begin{document}` +
		`\section{Alpha}\subsection{Beta}\end{document}`); err != nil {
		t.Fatalf("run: %v", err)
	}

	var boxes []int
	for i, n := range e.mvl {
		if _, ok := n.(*boxNode); ok {
			boxes = append(boxes, i)
		}
	}
	if len(boxes) < 2 {
		t.Fatalf("expected the two heading boxes on the list, found %d", len(boxes))
	}
	first, second := boxes[0], boxes[1]

	// The list between the boxes is: \penalty 10000, the section's afterskip
	// (9.913pt), the subsection's \parskip (0pt plus 1pt), then TeX's own
	// \baselineskip glue before the second box, which is the LAST glue and is
	// not the heading skip this test owns, so it is left out of the sum.
	between := e.mvl[first+1 : second]
	last := -1
	for i, n := range between {
		if _, ok := n.(glueNode); ok {
			last = i
		}
	}
	var sum int
	for i, n := range between {
		switch v := n.(type) {
		case glueNode:
			if i != last {
				sum += v.spec.width
			}
		case penaltyNode:
			if v.penalty == -300 {
				t.Errorf("\\penalty -300 between the headings: the \\if@nobreak branch " +
					"must skip \\addpenalty\\@secpenalty")
			}
		}
	}
	const want = 9.913 * 65536
	if d := float64(sum) - want; d < -0.01*65536 || d > 0.01*65536 {
		t.Errorf("glue between \\section and \\subsection is %.3fpt, tectonic's is "+
			"9.913pt: \\@startsection ran \\addvspace although \\if@nobreak (latex.ltx:12774-12778)",
			float64(sum)/65536)
	}
}
