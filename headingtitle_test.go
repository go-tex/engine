// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"regexp"
	"strings"
	"testing"
)

// latex.ltx \@sect and \@xsect hand the heading's title to the style as a brace
// group, so a style that ends in a one-argument macro receives the whole title:
// acmart's \subsubsection and \paragraph styles end in \@adddotafter. Without the
// braces the macro took the first letter alone, or the run ended there.
func TestAHeadingStyleTakesTheWholeTitleAsItsArgument(t *testing.T) {
	const pre = `\documentclass{article}\makeatletter
\def\mark#1{#1 ENDMARK}
\renewcommand\section{\@startsection{section}{1}{\z@}{12pt}{6pt}{\normalfont\mark}}
\renewcommand\paragraph{\@startsection{paragraph}{4}{\z@}{6pt}{-3pt}{\normalfont\mark}}
\makeatother\begin{document}
`
	tspan := regexp.MustCompile(`>([^<>]*)</tspan>`)
	for name, body := range map[string]string{
		"display":             `\section{Alpha Omega}`,
		"display starred":     `\section*{Alpha Omega}`,
		"display short title": `\section[Short]{Alpha Omega}`,
		"run-in":              `\paragraph{Alpha Omega}`,
		"run-in starred":      `\paragraph*{Alpha Omega}`,
		"run-in short title":  `\paragraph[Short]{Alpha Omega}`,
	} {
		t.Run(name, func(t *testing.T) {
			pages, err := CompileToSVGPages([]byte(pre+body+` Body words follow.

Lastword.
\end{document}
`), Options{})
			if err != nil {
				t.Fatal(err)
			}
			var words []string
			for _, m := range tspan.FindAllStringSubmatch(strings.Join(pages, ""), -1) {
				words = append(words, strings.TrimSpace(m[1]))
			}
			got := strings.Join(words, " ")
			// ENDMARK after the LAST word of the title: the macro had all of it.
			for _, want := range []string{"Alpha Omega ENDMARK", "Body words follow.", "Lastword."} {
				if !strings.Contains(got, want) {
					t.Errorf("the page has no %q: %q", want, got)
				}
			}
		})
	}
}

// A style ending in \uppercase takes the whole title, number included
// (ieeeaccess.cls): the characters change, the number stays.
func TestAnUppercaseHeadingStyleKeepsTheNumber(t *testing.T) {
	const pre = `\documentclass{article}\makeatletter
\renewcommand\section{\@startsection{section}{1}{\z@}{12pt}{6pt}{\normalfont\uppercase}}
\renewcommand\paragraph{\@startsection{paragraph}{4}{\z@}{6pt}{-3pt}{\normalfont\uppercase}}
\makeatother\setcounter{secnumdepth}{4}
\renewcommand\thesection{\Roman{section}}
\renewcommand\theparagraph{\thesection.\arabic{paragraph}}
\begin{document}
`
	tspan := regexp.MustCompile(`>([^<>]*)</tspan>`)
	for name, c := range map[string]struct{ body, want string }{
		"display":             {`\section{Alpha Omega}`, "I ALPHA OMEGA"},
		"display short title": {`\section[Short]{Alpha Omega}`, "I ALPHA OMEGA"},
		"display starred":     {`\section*{Alpha Omega}`, "ALPHA OMEGA"},
		"run-in":              {`\paragraph{Alpha Omega}`, ".1 ALPHA OMEGA"},
	} {
		t.Run(name, func(t *testing.T) {
			pages, err := CompileToSVGPages([]byte(pre+c.body+` Body words follow.
\end{document}
`), Options{})
			if err != nil {
				t.Fatal(err)
			}
			var words []string
			for _, m := range tspan.FindAllStringSubmatch(strings.Join(pages, ""), -1) {
				words = append(words, strings.TrimSpace(m[1]))
			}
			if got := strings.Join(words, " "); !strings.Contains(got, c.want) {
				t.Errorf("the page has no %q: %q", c.want, got)
			}
		})
	}
}
