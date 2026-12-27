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
