// Copyright (c) 2026, the go-tex authors
//
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// braceRun compiles body leniently in a two-column article.
func braceRun(t *testing.T, body string) (string, Diagnostics) {
	t.Helper()
	src := "\\documentclass[twocolumn]{article}\\makeatletter\\begin{document}\n" + body + "\n\\end{document}\n"
	pages, d, err := CompileToSVGPagesDiag([]byte(src), Options{Lenient: true})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(pages, ""), d
}

// tex.web §395: a } where an undelimited argument should start is put back, \par
// is inserted before it and the call is abandoned. pdfTeX on the first case sets
// "A", BAND and the text after it, on one page.
func TestExtraBraceEndsUndelimitedCall(t *testing.T) {
	const tail = `\twocolumn[\setbox0=\vbox{\zz}\unvbox0 BAND\par]FOLLOWING TEXT.`
	got, d := braceRun(t, `\def\zz{\hbox{A \undefinedcs\@firstoftwo{X}}}`+tail)
	if want, _ := braceRun(t, `\def\zz{\hbox{A }}`+tail); got != want {
		t.Error("the abandoned call did not leave the box closed around \"A \"")
	}
	if len(d.ExtraBrace) != 1 {
		t.Errorf("the recovery was not reported: %v", d.ExtraBrace)
	}
	// The \par is real: in a paragraph it ends it.
	got, _ = braceRun(t, `{one \@firstoftwo{X}} two`)
	if want, _ := braceRun(t, `{one \par} two`); got != want {
		t.Error("the abandoned call did not end the paragraph before closing the group")
	}
}

// At the end of the input there is no token to look at: the argument is empty.
func TestUndelimitedArgumentAtEndOfInputIsEmpty(t *testing.T) {
	if got := runExpr(t, `\def\eat#1{\message{[\detokenize{#1}]}}\eat`); got != "[]" {
		t.Errorf("argument at the end of input = %q, want []", got)
	}
}
