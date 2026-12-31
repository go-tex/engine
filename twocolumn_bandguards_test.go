// Copyright (c) 2026, the go-tex authors
//
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// bandMessages compiles body in a two-column article and returns its messages.
func bandMessages(t *testing.T, body string) string {
	t.Helper()
	src := "\\documentclass[twocolumn]{article}\\makeatletter\\begin{document}\n" + body + "\n\\end{document}\n"
	_, d, err := CompileToSVGPagesDiag([]byte(src), Options{})
	if err != nil {
		t.Fatal(err)
	}
	return d.Messages
}

// The band is a box group, and leaving it restores the fence: a group opened
// after it closes as any other.
func TestBandRestoresTheGroupFence(t *testing.T) {
	msg := bandMessages(t, `\twocolumn[BAND]{\parindent=77pt x} \message{[\the\parindent]}`)
	if !strings.Contains(msg, "[10.0pt]") {
		t.Errorf("messages %q: the group after the band did not close", msg)
	}
}

// A float's box clears \everypar, so its first paragraph leaves the heading's
// \@nobreak to the text paragraph that follows, which stays unindented.
func TestFloatBoxLeavesTheHeadingsEverypar(t *testing.T) {
	const head = `\section{H}\begin{figure*}FIGURE\end{figure*}`
	if bandPages(t, head+`TEXT`) != bandPages(t, head+`\noindent TEXT`) {
		t.Error("the first paragraph after the heading is indented")
	}
}

// latex.ltx stores the running head's forms with \gdef, like the long ones.
func TestShortTitleAndAuthorAreGlobal(t *testing.T) {
	msg := bandMessages(t, `{\title[ST]{T}\author[SA]{A}}\message{[\@shorttitle/\@shortauthor]}`)
	if !strings.Contains(msg, "[ST/SA]") {
		t.Errorf("messages %q: the short forms did not leave the group", msg)
	}
}
