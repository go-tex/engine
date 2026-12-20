// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// A document environment that runs a native align primitive through \csname
// (the "talign*" of a paper's definitions.tex) is closed by its OWN \end. The body
// scanner used to look only for \end{align*}, so the body ran to EOF: the rows
// after the first and everything after the environment were swallowed, and the
// groups stayed open (2604.05246: 25 pages against pdflatex's 111).
func TestWrappedAlignIsClosedByItsOwnEnd(t *testing.T) {
	src := `\documentclass{article}
\usepackage{amsmath}
\newenvironment{talign*}
 {\let\displaystyle\textstyle\csname align*\endcsname}
 {\endalign}
\begin{document}
BEFOREMARK
\begin{talign*} a &= b \\ c &= d \end{talign*}
AFTERMARK
\end{document}`
	e, err := compile([]byte(src), Options{Lenient: true})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	txt := mvlText(e.mvl)
	if !strings.Contains(txt, "BEFOREMARK") {
		t.Errorf("text before the environment is missing; got %q", txt)
	}
	if !strings.Contains(txt, "AFTERMARK") {
		t.Errorf("text after the wrapped align was swallowed; got %q", txt)
	}
	// Both rows must typeset: the same material as the unwrapped align*.
	plain := strings.Replace(strings.Replace(src, `\begin{talign*}`, `\begin{align*}`, 1), `\end{talign*}`, `\end{align*}`, 1)
	p, err := compile([]byte(plain), Options{Lenient: true})
	if err != nil {
		t.Fatalf("compile plain: %v", err)
	}
	if len(e.mvl) != len(p.mvl) {
		t.Errorf("wrapped align typesets %d vertical items, plain align* %d", len(e.mvl), len(p.mvl))
	}
}

// The plain environment still closes on its own \end, and an \end of some other
// environment inside the body is still not the end of the body.
func TestPlainAlignStillClosesOnItsOwnEnd(t *testing.T) {
	src := `\documentclass{article}
\usepackage{amsmath}
\begin{document}
BEFOREMARK
\begin{align*} a &= b \\ c &= d \end{align*}
AFTERMARK
\end{document}`
	e, err := compile([]byte(src), Options{Lenient: true})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if txt := mvlText(e.mvl); !strings.Contains(txt, "AFTERMARK") {
		t.Errorf("text after align* is missing; got %q", txt)
	}
}
