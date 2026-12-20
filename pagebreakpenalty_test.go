// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"fmt"
	"strings"
	"testing"
)

// pdflatex oracle for the probe below, measured with \tracingpages=1 on
// TeX Live (pdfTeX): page 1 ends after Line41; the minipage and "Tail one" (ONE
// two-line paragraph: the minipage line and "Tail one") go to page 2, and "Tail
// two" is a paragraph of its own. The cause was tex.web:17445: the
// two-line paragraph carries \clubpenalty+\widowpenalty (300) between its lines,
// so the break after "Tail one" costs 300 and the champion is before the minipage
// (pdflatex: "% t=559.8872 ... b=* p=0 c=*" fires with c=12 at t=490). Without the
// penalty the engine broke after the minipage.
func TestTwoLineParagraphAfterAMinipageBreaksBeforeIt(t *testing.T) {
	var sb strings.Builder
	sb.WriteString(`\documentclass{article}\raggedbottom\setlength{\parskip}{0pt plus 3pt}` +
		`\setlength{\parindent}{0pt}\begin{document}`)
	for i := 1; i <= 41; i++ {
		fmt.Fprintf(&sb, "Line%d\\par\n", i)
	}
	sb.WriteString(`\noindent\begin{minipage}[c]{\textwidth}\rule{1pt}{30pt}\par` +
		`\rule{1pt}{30pt}\end{minipage}` + "\nTail one\\par Tail two\\par\\end{document}")
	e, err := buildEngine(Options{Lenient: true}, true)
	if err != nil {
		t.Fatalf("buildEngine: %v", err)
	}
	if _, err := e.Run(sb.String()); err != nil {
		t.Fatalf("run: %v", err)
	}
	pages := e.Pages()
	if len(pages) != 2 {
		t.Fatalf("%d pages, want 2", len(pages))
	}
	// Page 1 holds the 41 text lines and nothing taller: the 60pt minipage is on page 2.
	tall := 0
	lines := 0
	for _, n := range pages[0].list {
		blk, ok := n.(*boxNode)
		if !ok || blk.kind != vbox {
			continue
		}
		for _, m := range blk.list {
			if b, ok := m.(*boxNode); ok {
				lines++
				if b.height > ptToSP(40) {
					tall++
				}
			}
		}
	}
	if lines != 41 {
		t.Errorf("page 1 has %d line boxes, want 41", lines)
	}
	if tall != 0 {
		t.Errorf("page 1 carries the minipage (%d tall boxes): the break must be before it", tall)
	}
}
