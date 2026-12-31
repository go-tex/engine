// Copyright (c) 2026, the go-tex authors
//
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// setrefRun compiles body in a bare article and returns its pages and messages.
func setrefRun(t *testing.T, body string) (string, string) {
	t.Helper()
	src := "\\documentclass{article}\\makeatletter\\begin{document}\n" + body + "\n\\end{document}\n"
	pages, d, err := CompileToSVGPagesDiag([]byte(src), Options{})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(pages, ""), d.Messages
}

// latex.ltx \@setref, on an \r@<key> nobody defined: bold ??, the warning, and
// the closing "There were undefined references". svjour3 reaches it through
// \let\safe@setref\@setref for every \thanksref.
func TestSetrefUndefined(t *testing.T) {
	got, msg := setrefRun(t, `\expandafter\@setref\csname r@nokey\endcsname\@firstoftwo{nokey} AFTER`)
	want, _ := setrefRun(t, `\mbox{\bfseries ??} AFTER`)
	if got != want {
		t.Error("the undefined reference is not a bold ?? followed by the text")
	}
	for _, w := range []string{
		"Reference `nokey' on page 1 undefined",
		"There were undefined references",
	} {
		if !strings.Contains(msg, w) {
			t.Errorf("messages %q lack %q", msg, w)
		}
	}
}

// The engine's \label writes no \newlabel: it keeps its own table. A class that
// builds \ref on \@setref (birkjour.cls:792-795) has to be answered from it, for
// a label already met and for one still ahead.
func TestSetrefEngineLabel(t *testing.T) {
	const ref = `\def\myref#1{\expandafter\@setref\csname r@#1\endcsname\@firstoftwo{#1}}` +
		`\def\mypage#1{\expandafter\@setref\csname r@#1\endcsname\@secondoftwo{#1}}`
	for name, body := range map[string][2]string{
		// \@setref ends what it sets with \null.
		"backward": {`\section{A}\label{s}See \myref{s}, p.~\mypage{s}.`, `\section{A}\label{s}See 1\null, p.~1\null.`},
		"forward":  {`See \myref{s}, p.~\mypage{s}.\section{A}\label{s}`, `See 1\null, p.~1\null.\section{A}\label{s}`},
	} {
		got, msg := setrefRun(t, ref+body[0])
		want, _ := setrefRun(t, ref+body[1])
		if got != want {
			t.Errorf("%s: the reference is not the label's number and page", name)
		}
		if strings.Contains(msg, "undefined") {
			t.Errorf("%s: warned: %q", name, msg)
		}
	}
}

// What \r@<key> a \newlabel already gave stays, and a label that recorded no
// text is still unresolved, as \ref has it.
func TestSetrefEngineLabelYields(t *testing.T) {
	const ref = `\def\myref#1{\expandafter\@setref\csname r@#1\endcsname\@firstoftwo{#1}}`
	got, _ := setrefRun(t, ref+`\section{A}\label{s}\newlabel{s}{{NUM}{PAG}}\myref{s}`)
	want, _ := setrefRun(t, ref+`\section{A}\label{s}\newlabel{s}{{NUM}{PAG}}NUM\null`)
	if got != want {
		t.Error("the engine's label replaced what \\newlabel defined")
	}
	_, msg := setrefRun(t, ref+`\label{early}\myref{early}`)
	if !strings.Contains(msg, "Reference `early'") {
		t.Errorf("a label with no text was not reported: %q", msg)
	}
}

// A defined one hands #2 the two halves of the label, and warns of nothing.
func TestSetrefDefined(t *testing.T) {
	for sel, want := range map[string]string{`\@firstoftwo`: "NUM", `\@secondoftwo`: "PAG"} {
		got, msg := setrefRun(t, `\newlabel{k}{{NUM}{PAG}}\expandafter\@setref\csname r@k\endcsname`+sel+`{k}`)
		plain, _ := setrefRun(t, want)
		if got != plain {
			t.Errorf("%s: want %s", sel, want)
		}
		if strings.Contains(msg, "undefined") {
			t.Errorf("%s: warned: %q", sel, msg)
		}
	}
}
