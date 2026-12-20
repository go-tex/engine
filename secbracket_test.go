// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// \section[Short]{Long title} in the classes the engine serves from its built-in base
// (the paper does not bundle the class, and article/report/book are the only ones with
// a real class here): the base \section read no optional argument, so "[" became the
// title and "[Short]Long title" was typeset on the page, with a contents entry of "[".
//
// pdflatex, same source, \section[Short]{Long title}\subsection[ShortB]{LongB}
// \tableofcontents, on each class (the .toc it writes):
//
//	IEEEtran   \contentsline {section}{\numberline {I}Short}   {subsection}{...ShortB}
//	revtex4-2  \contentsline {section}{\numberline {I}Long title}   {subsection}{...LongB}
//	llncs      \contentsline {section}{\numberline {1}Short}   {subsection}{...ShortB}
//	acmart     \contentsline {section}{\numberline {1}Short}   {subsection}{...ShortB}
//	scrartcl   \contentsline {section}{\numberline {1}Short}   {subsection}{...ShortB}
//	memoir     \contentsline {section}{\numberline {0.1}Short}   {subsection}{ShortB}
//
// and the page carries the Long title only, never the brackets. revtex4-2 is the
// exception that lists Long in the contents. The numbering style of each class (I.,
// 1, 0.1) is the class's own and is not what this pins.
func TestSectionBracketInBaseClasses(t *testing.T) {
	for _, tc := range []struct {
		class     string
		sec, subs string // the contents titles pdflatex writes
	}{
		{"IEEEtran", "Short", "ShortB"},
		{"revtex4-2", "Long title", "LongB"},
		{"llncs", "Short", "ShortB"},
		{"acmart", "Short", "ShortB"},
		{"scrartcl", "Short", "ShortB"},
		{"memoir", "Short", "ShortB"},
	} {
		src := `\documentclass{` + tc.class + `}\begin{document}` +
			`\section[Short]{Long title}\subsection[ShortB]{LongB}\subsubsection[ShortC]{LongC}` +
			`\section*{StarT}\end{document}`
		e, err := compile([]byte(src), Options{Lenient: true})
		if err != nil {
			t.Fatalf("%s: %v", tc.class, err)
		}
		page := mvlText(e.mvl)
		if strings.ContainsAny(page, "[]") {
			t.Errorf("%s: page %q has the brackets typeset", tc.class, page)
		}
		for _, want := range []string{"Longtitle", "LongB", "LongC"} {
			if !strings.Contains(page, want) {
				t.Errorf("%s: page %q lacks %q", tc.class, page, want)
			}
		}
		var got []string
		for _, en := range e.tocEntries {
			got = append(got, en.title)
			if want := map[int]string{1: tc.sec, 2: tc.subs}[en.level]; en.plainTitle != want {
				t.Errorf("%s: bookmark %q, want %q", tc.class, en.plainTitle, want)
			}
		}
		if g, w := strings.Join(got, "|"), tc.sec+"|"+tc.subs; g != w {
			t.Errorf("%s: contents entries %q, want %q", tc.class, g, w)
		}
	}
}
