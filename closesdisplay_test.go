// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// A display closed by a shorthand that labels it first. 2608.12463 (JHEP) writes
// every equation as \beq … \eeq{name}; each \eeq was read raw, so the scan ran to the
// next literal \end{equation} and the text in between never reached the page.
func TestAShorthandThatLabelsThenEndsClosesTheDisplay(t *testing.T) {
	for _, c := range []struct {
		name, defs, open, close, ref string
	}{
		{"equation, label from an argument", `\def\eeq#1{\label{#1}\end{equation}}`, `\begin{equation} a=b`, `\eeq{one}`, "1"},
		{"LaTeX definition with spaces", `\newcommand{\eeq}[1]{ \label {#1} \end{equation}}`, `\begin{equation} a=b`, `\eeq{one}`, "1"},
		{"end before the label", `\def\eeq#1{\end{equation}}`, `\begin{equation}\label{one} a=b`, `\eeq{unused}`, "1"},
		{"through another shorthand", `\def\ee{\end{equation}}\def\eeq#1{\label{#1}\ee}`, `\begin{equation} a=b`, `\eeq{one}`, "1"},
		{"starred tag", `\def\eeq#1{\tag*{T#1}\label{one}\end{equation}}`, `\begin{equation} a=b`, `\eeq{9}`, "T9"},
		{"tag", `\def\eeq#1{\tag{T#1}\label{one}\end{equation}}`, `\begin{equation} a=b`, `\eeq{9}`, "T9"},
		{"align", `\def\eal#1{\label{#1}\end{align}}`, `\begin{align} a&=b`, `\eal{one}`, "1"},
		{"eqnarray", `\def\eea#1{\label{#1}\end{eqnarray}}`, `\begin{eqnarray} a&=&b`, `\eea{one}`, "1"},
		{"nonumber", `\def\eeq{\nonumber\end{equation}}`, `\begin{equation} a=b`, `\eeq`, ""},
		{"notag", `\def\eeq{\notag\end{equation}}`, `\begin{equation} a=b`, `\eeq`, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := `\documentclass{article}\usepackage{amsmath}` + c.defs + `\begin{document}
BEFOREMARK
` + c.open + c.close + `
MIDDLEMARK
\begin{equation} c=d \end{equation}
AFTERMARK`
			if c.ref != "" {
				src += ` REF\ref{one}FER`
			}
			e, err := compile([]byte(src+"\n\\end{document}"), Options{Lenient: true})
			if err != nil {
				t.Fatalf("compile: %v", err)
			}
			txt := strings.ReplaceAll(mvlText(e.mvl), " ", "")
			for _, want := range []string{"BEFOREMARK", "MIDDLEMARK", "AFTERMARK"} {
				if !strings.Contains(txt, want) {
					t.Errorf("%s is missing from the page; got %q", want, txt)
				}
			}
			if c.ref != "" && !strings.Contains(txt, "REF"+c.ref+"FER") {
				t.Errorf("the label does not resolve to %q; got %q", c.ref, txt)
			}
			if n := len(e.groups); n != 0 {
				t.Errorf("%d group(s) still open at the end of the document, want 0", n)
			}
		})
	}
}

// Only the commands a display scanner takes out of the formula itself may stand before
// the \end. Anything else is content, and a macro holding content stays verbatim.
func TestClosesDisplayIsNarrow(t *testing.T) {
	e, err := compile([]byte(`\documentclass{article}
\def\labelled#1{\label{#1}\end{equation}}
\def\labelledtoken{\label x\end{equation}}
\def\nested#1{\label{a{#1}b}\end{equation}}
\def\starred{\tag*{x}\end{equation}}
\def\content#1{#1\end{equation}}
\def\comma{,\end{equation}}
\def\metadata#1{\label{#1}}
\def\inlabel{\label{\end}}
\def\thencontent#1{\label{#1}x\end{equation}}
\def\thenmacro#1{\label{#1}\alpha\end{equation}}
\def\cut{\label}
\def\cuttag{\tag}
\def\empty{}
\def\loopa{\loopb}\def\loopb{\loopa}
\begin{document}x\end{document}`), Options{Lenient: true})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	for cs, want := range map[string]bool{
		"labelled": true, "labelledtoken": true, "nested": true, "starred": true,
		"content": false, "comma": false, "metadata": false, "inlabel": false,
		"thencontent": false, "thenmacro": false, "cut": false, "cuttag": false,
		"empty": false, "loopa": false, "relax": false, "nosuchcsxyz": false,
	} {
		if got := e.closesDisplay(csTok(cs)); got != want {
			t.Errorf("closesDisplay(\\%s) = %v, want %v", cs, got, want)
		}
	}
}
