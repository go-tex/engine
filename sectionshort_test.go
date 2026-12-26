// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// \section[Short]{Long} in LaTeX: Long is typeset, Short goes to BOTH the contents
// entry and the running mark. latex.ltx \@sect runs
//
//	\csname #1mark\endcsname{#7}   (#7 is [Short], :12796 and :12806)
//	\addcontentsline{toc}{#1}{\protect\numberline{\csname the#1\endcsname}{#7}}
//
// and typesets #8 (Long); \@startsection passes both through \@dblarg. The engine
// read the optional argument and threw it away, so the contents list and the mark
// both carried Long.
func TestSectioningShortTitleGoesToTocAndMark(t *testing.T) {
	for _, tc := range []struct {
		class, cmd string
		level      int
		shown      bool // within the default tocdepth; the entry is written either way
	}{
		{"article", "section", 1, true},
		{"article", "subsection", 2, true},
		{"article", "subsubsection", 3, true},
		{"article", "paragraph", 4, false},
		{"article", "subparagraph", 5, false},
		{"report", "chapter", 0, true},
		{"report", "section", 1, true},
		{"book", "part", -1, true},
		{"book", "chapter", 0, true},
	} {
		name := tc.class + "/" + tc.cmd
		// The mark records what it was handed; it is read back after the body, and
		// the starred form must not touch it.
		src := `\documentclass{` + tc.class + `}\makeatletter` +
			`\def\gotexseen{}\def\gotexmk#1{\xdef\gotexseen{\gotexseen<#1>}}` +
			`\let\` + tc.cmd + `mark\gotexmk\makeatother` +
			`\begin{document}\` + tc.cmd + `[ShortT]{LongTitle}Body.\` + tc.cmd +
			`*{StarT}\par\gotexseen\end{document}`
		e, err := compile([]byte(src), Options{Lenient: true})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if tc.cmd != "part" { // \part has no mark in the standard classes
			if got := mvlText(e.mvl); !strings.HasSuffix(got, "<ShortT>") {
				t.Errorf("%s: mark saw %q, want it to end <ShortT>", name, got)
			}
		}
		var titles []string
		for _, en := range e.tocEntries {
			titles = append(titles, en.title)
			if en.beyondDepth == tc.shown {
				t.Errorf("%s: beyondDepth = %v, want %v", name, en.beyondDepth, !tc.shown)
			}
			// The PDF bookmark (hyperref) takes the same Short title.
			if tc.cmd != "part" && en.plainTitle != "ShortT" {
				t.Errorf("%s: bookmark title %q, want ShortT", name, en.plainTitle)
			}
		}
		got := strings.Join(titles, "|")
		// \part writes its own \addcontentsline with the number inside the title.
		if tc.cmd == "part" {
			got = strings.TrimPrefix(got, `I\hspace {1em}`)
		}
		if got != "ShortT" {
			t.Errorf("%s: contents entries %q, want ShortT", name, got)
		}
	}
}
