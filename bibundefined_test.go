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
	if !strings.Contains(msgs, "LaTeX Warning: Citation `nokey' on page 1 undefined on input line") {
		t.Errorf("missing the undefined-citation warning; messages = %q", msgs)
	}
	if strings.Contains(msgs, "Citation `zeta'") {
		t.Errorf("a defined key must not warn; messages = %q", msgs)
	}
}
