// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const undefRefsBib = `@book{zeta, author={Zoe Zeta}, title={Last Book}, publisher={Press}, year={1999}}
@article{alpha, author={Anna Alpha}, title={First Paper}, journal={Journal of Things}, year={2001}, volume={3}, pages={1--9}}
`

func compileBibDoc(t *testing.T, body string) *Engine {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile(filepath.Join(dir, "refs.bib"), []byte(undefRefsBib), 0o644); err != nil {
		t.Fatal(err)
	}
	e, err := compile([]byte(`\documentclass{article}\begin{document}`+body+`\end{document}`),
		Options{Lenient: true})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return e
}

// pdflatex + bibtex 0.99d (TeX Live 2025): a key absent from the .bib prints "[?]"
// (latex.ltx \@citex: a bold "?" in an hbox, not "??") and the log says
// "LaTeX Warning: Citation `nokey' on page 1 undefined on input line N."
func TestCiteUndefinedPrintsOneQuestionMarkAndWarns(t *testing.T) {
	e := compileBibDoc(t, `Known \cite{zeta}, unknown \cite{nokey}, both \cite{zeta,nokey}.`+
		`\bibliographystyle{plain}\bibliography{refs}`)
	got := pageChars(e)
	if !strings.Contains(got, "[?]") || strings.Contains(got, "??") {
		t.Errorf("want [?] and no ?? ; page = %q", got)
	}
	if !strings.Contains(got, "[1,?]") {
		t.Errorf("want \"[1, ?]\" for the mixed citation; page = %q", got)
	}
	if strings.Contains(got, "latex@warning") || strings.Contains(got, "reset@font") {
		t.Errorf("the warning machinery leaked onto the page: %q", got)
	}
	msgs := e.Diagnostics().Messages
	if !strings.Contains(msgs, "LaTeX Warning: Citation `nokey' on page 1 undefined on input line 1.") {
		t.Errorf("missing the undefined-citation warning; messages = %q", msgs)
	}
	if strings.Contains(msgs, "Citation `zeta'") {
		t.Errorf("a defined key must not warn; messages = %q", msgs)
	}
}

// pdflatex 2025 (ccdps-4), cw.tex: the warning carries \thepage as it stands when
// the \cite is expanded — page 2 after a \newpage, not the 1 an unbuilt document
// reports — and \enddocument closes with "There were undefined references."
func TestCiteUndefinedNamesItsPageAndLineAndClosesWithTheSummary(t *testing.T) {
	e := compileBibDoc(t, "A \\cite{k1}.\n\\newpage\nB \\cite{k2}.\n\\clearpage\nC \\cite{zeta}.\n"+
		`\bibliographystyle{plain}\bibliography{refs}`)
	msgs := e.Diagnostics().Messages
	for _, want := range []string{
		"LaTeX Warning: Citation `k1' on page 1 undefined on input line 1.",
		"LaTeX Warning: Citation `k2' on page 2 undefined on input line 3.",
		"LaTeX Warning: There were undefined references.",
	} {
		if !strings.Contains(msgs, want) {
			t.Errorf("missing %q; messages = %q", want, msgs)
		}
	}
	if strings.Contains(msgs, "Citation `zeta'") {
		t.Errorf("a defined key must not warn; messages = %q", msgs)
	}
}

// No undefined citation, no summary: \G@refundefined stays false.
func TestNoSummaryWarningWhenEveryCitationResolves(t *testing.T) {
	e := compileBibDoc(t, `Known \cite{zeta}.\bibliographystyle{plain}\bibliography{refs}`)
	if msgs := e.Diagnostics().Messages; strings.Contains(msgs, "undefined references") {
		t.Errorf("unexpected summary warning; messages = %q", msgs)
	}
}

// The same document through pdflatex 2025: page numbers 1, 2, 3, 3, 4, 5 across a
// \newpage, a \clearpage with a float page, and paragraphs that span pages.
func TestCiteUndefinedPagesMatchPdflatexAcrossFloatsAndLongParagraphs(t *testing.T) {
	src := "\\documentclass{article}\n" +
		"\\makeatletter\n" +
		"\\def\\fill#1{\\@tempcnta=0 \\@whilenum\\@tempcnta<#1\\do{Filler line of text to occupy space in the paragraph and force breaking. \\advance\\@tempcnta by 1 }\\par}\n" +
		"\\makeatother\n" +
		"\\begin{document}\n" +
		"First \\cite{k1}.\n" +
		"\\newpage\n" +
		"Second \\cite{k2}.\n" +
		"\\clearpage\n" +
		"\\begin{figure}[p]\\rule{3cm}{5cm}\\caption{x}\\end{figure}\n" +
		"Third \\cite{k3}.\n" +
		"\\fill{30}\n" +
		"Fourth start \\cite{k4} \\fill{30}\n" +
		"Fifth \\cite{k5} \\fill{20}\n" +
		"\\newpage\n" +
		"Sixth \\cite{k6}.\n" +
		"\\end{document}\n"
	e, err := compile([]byte(src), Options{Lenient: true})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	msgs := e.Diagnostics().Messages
	for _, want := range []string{
		"LaTeX Warning: Citation `k1' on page 1 undefined on input line 6.",
		"LaTeX Warning: Citation `k2' on page 2 undefined on input line 8.",
		"LaTeX Warning: Citation `k3' on page 3 undefined on input line 11.",
		"LaTeX Warning: Citation `k4' on page 3 undefined on input line 13.",
		"LaTeX Warning: Citation `k5' on page 4 undefined on input line 14.",
		"LaTeX Warning: Citation `k6' on page 5 undefined on input line 16.",
		"LaTeX Warning: There were undefined references.",
	} {
		if !strings.Contains(msgs, want) {
			t.Errorf("missing %q; messages = %q", want, msgs)
		}
	}
}
