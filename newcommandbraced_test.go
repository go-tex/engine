// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// \newcommand{\pnumber[1]}{...} is legal LaTeX: the braces delimit the argument of
// \new@command and vanish when it is substituted, so the call reads
// \newcommand\pnumber[1]{...}, a macro of ONE argument. 2607.17075 spells it so.
// The name reader used to drop everything after the control sequence, so the
// macro took no argument, typeset its body "P_{#1}" and left the real argument
// behind: page 1 held that text alone.
func TestNewcommandNameBracedWithItsArgumentCount(t *testing.T) {
	src := `\documentclass{article}
\newcommand{\pnumber[1]}{<<#1>>}
\newcommand{\plain}[1]{(#1)}
\renewcommand{\plain[1]}{{#1}}
\begin{document}
A\pnumber{XY}B \plain{ZW}C
\end{document}`
	e, err := compile([]byte(src), Options{Lenient: true})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	txt := mvlText(e.mvl)
	if !strings.Contains(txt, "A<<XY>>B") {
		t.Errorf(`\pnumber{XY} should typeset "<<XY>>"; got %q`, txt)
	}
	if !strings.Contains(txt, "ZWC") {
		t.Errorf(`\plain{ZW} (renewed with a braced count) should typeset "ZW"; got %q`, txt)
	}
	if strings.Contains(txt, "#1") {
		t.Errorf("the parameter leaked into the text: %q", txt)
	}
}

// A braced name with nothing after it still works, and a nested group after the
// name is handed back whole.
func TestNewcommandBracedNameAlone(t *testing.T) {
	src := `\documentclass{article}
\newcommand{\solo}{SOLO}
\newcommand{\duo[2]}{{#1|#2}}
\begin{document}
\solo \duo{a}{b}
\end{document}`
	e, err := compile([]byte(src), Options{Lenient: true})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	txt := mvlText(e.mvl)
	if !strings.Contains(txt, "SOLO") || !strings.Contains(txt, "a|b") {
		t.Errorf("want SOLO and a|b; got %q", txt)
	}
}
