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
	got, _ = braceRun(t, `\twocolumn[{one \@firstoftwo{X}} two\par]`)
	if want, _ := braceRun(t, `\twocolumn[{one \par} two\par]`); got != want {
		t.Error("the abandoned call did not end the paragraph before closing the group")
	}
	// Outside the band the call keeps the brace, as before.
	if _, d := braceRun(t, `{one \@firstoftwo{X}} two`); len(d.ExtraBrace) != 0 {
		t.Errorf("a call outside the band was abandoned: %v", d.ExtraBrace)
	}
}

// Outside the band the look for a } does not read the input at all: a space in
// front of the brace is still there for whoever reads next.
func TestNoLookForAnExtraBraceOutsideTheBand(t *testing.T) {
	e := New()
	e.back(tok{cat: catEnd})
	e.back(tok{cat: catSpace})
	if e.extraBraceEndsCall() {
		t.Error("a call outside the band was abandoned")
	}
	if next, ok := e.getNext(); !ok || next.cat != catSpace {
		t.Errorf("next token = %+v, want the space, unread", next)
	}
}

// At the end of the input there is no token to look at: the argument is empty.
func TestUndelimitedArgumentAtEndOfInputIsEmpty(t *testing.T) {
	if got := runExpr(t, `\def\eat#1{\message{[\detokenize{#1}]}}\eat`); got != "[]" {
		t.Errorf("argument at the end of input = %q, want []", got)
	}
}

// Inside the band too: at the end of the input nothing is looked at, so nothing
// is put back for the next reader.
func TestNoTokenIsPutBackAtEndOfInputInTheBand(t *testing.T) {
	e := New()
	e.inBoxGroup(func() {
		if e.extraBraceEndsCall() {
			t.Error("a call at the end of the input was abandoned")
		}
		if next, ok := e.getNext(); ok {
			t.Errorf("next token = %+v, want none", next)
		}
	})
}
