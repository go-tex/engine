// Copyright (c) the go-tex-engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import "testing"

// ⭐ A \section AFTER \maketitle LEAVES THE LARGER OF THE TWO SKIPS, NOT THEIR SUM.
//
// article.cls's \maketitle ends with `\vskip 1.5em` and then \thispagestyle{plain};
// \@startsection opens with \addpenalty\@secpenalty\addvspace\@tempskipa. The
// reference's list from the date to the heading holds 25.08499pt of glue in all: the
// centre environment's closing 10pt and the 15.08499pt beforeskip (3.5ex plus 1ex
// minus .2ex), which is the larger of it and \vskip 1.5em. The date-to-heading
// distance measured in tectonic's PDF is 43.39pt and ours is now 43.73pt (+15.3 before).
//
// ⛔ \thispagestyle appends nothing in LaTeX but this engine records it as a marker
// on the list, between the skip and the heading. \lastskip read 0 there, so
// \addpenalty and \addvspace saw no skip to take the maximum against, and the
// heading was set 15pt low: 2204.01369 lost a page of text by page 2 against
// tectonic 0.17.0 (its pages 2 to 6 now end on the same lines).
//
// gotex:reference tectonic 0.17.0 -- article.cls \maketitle then \section, glue
// between the date line and the heading (latex.ltx:6513-6539, ltsect.dtx:331)
func TestSectionAfterMaketitleTakesTheLargerSkip(t *testing.T) {
	e, err := buildEngine(Options{Lenient: true}, true)
	if err != nil {
		t.Fatalf("buildEngine: %v", err)
	}
	if _, err := e.Run(`\documentclass{article}\title{T}\author{A}\date{D}` +
		`\begin{document}\maketitle\section{Introduction}`); err != nil {
		t.Fatalf("run: %v", err)
	}

	// The control: the list must hold the title block's boxes and the heading's, or
	// the sum below would be taken over nothing.
	var boxes []int
	for i, n := range e.mvl {
		if _, ok := n.(*boxNode); ok {
			boxes = append(boxes, i)
		}
	}
	if len(boxes) < 4 {
		t.Fatalf("expected the title, author, date and heading boxes on the list, found %d", len(boxes))
	}
	date, heading := boxes[len(boxes)-2], boxes[len(boxes)-1]

	// The skip this test owns runs from the date to the glue that follows the heading's
	// \penalty -300; what comes after it is the heading's own box furniture.
	var sum int
	seenPenalty := false
	for _, n := range e.mvl[date+1 : heading] {
		switch v := n.(type) {
		case penaltyNode:
			if v.penalty == -300 {
				seenPenalty = true
			}
		case glueNode:
			sum += v.spec.width
			if seenPenalty {
				goto done
			}
		}
	}
done:
	if !seenPenalty {
		t.Fatalf("no \\penalty -300 between the date and the heading")
	}
	// 10pt of the centre environment's closing skip, then the beforeskip 15.08499pt
	// that absorbed \vskip 1.5em; before the fix the 15pt stayed and the sum was 40.08pt.
	const want = 655360 + 988610
	if d := sum - want; d < -300 || d > 300 {
		t.Errorf("glue between the date and the heading is %.5fpt, the reference's is "+
			"25.08499pt: the \\maketitle skip and the beforeskip were ADDED instead of "+
			"taking the larger", float64(sum)/65536)
	}
}
