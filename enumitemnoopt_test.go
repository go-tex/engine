// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"reflect"
	"testing"
)

// doEnumitemOpt consumes the list body token first and re-pushes it as
// `<PRE> body {<POST>}`. When no option changes anything, PRE and POST are
// empty and the output is `body {}`. An early return on "no options" would drop
// the body token, so the list would lose its level defaults (indent, nested
// label, spacing). This pins that contract (#1060): a list opened with no
// bracket, an empty [], keys that set none of text, indent or spacing, or an
// unknown key typesets exactly the list's own defaults.
//
// What is asserted, and only this: each line's text, each line's leading
// \leftskip (the indent), and the vertical glue before each line. The keys
// font and align DO change the label's font and alignment in enumitem; this
// test does not look at either, which is why they are only "ignored" as far as
// text, indent and glue go.
//
// Provenance of the expected values: they were READ FROM THE ENGINE's output
// and checked for plausibility, not taken from pdfTeX. The indent is the mock
// font's \leftmargini (24pt) and, nested, twice that. The glue under the article
// fixture decomposes as the mock font's 3pt interline glue plus latex.ltx's
// article defaults: first item 3 + \topsep 8 + \parsep 4 = 15pt, later items
// 3 + \itemsep 4 + \parsep 4 = 11pt. The nested-level 11pt and the nested
// labels are as the engine reports them (the level defaults of #1060), not
// derived here.
type noOptLine struct {
	skip int
	glue int
	text string
}

func noOptLines(nodes []node) []noOptLine {
	sk := lineLeftskips(nodes)
	gl := itemLeadGlue(nodes)
	out := make([]noOptLine, len(sk))
	for i := range sk {
		out[i] = noOptLine{sk[i].skip, gl[i].glue, sk[i].text}
	}
	return out
}

var noOptVariants = []struct{ name, opt string }{
	{"no bracket", ``},
	{"empty bracket", `[]`},
	{"font and align", `[font=\bfseries, align=left]`},
	{"unknown key", `[widest=99]`},
}

// itemize, enumerate and description, in the mock-font fixture (all three kinds
// go through doEnumitemOpt, and the indent and nested label of each depends on
// the body token surviving).
func TestEnumitemNoEffectiveOptionsKeepsLevelDefaults(t *testing.T) {
	const pt = unity
	cases := []struct {
		kind, items string
		want        []noOptLine
	}{
		{"itemize", `\item a\item b\begin{itemize}\item c\end{itemize}`, []noOptLine{
			{24 * pt, 0, "•a"}, {24 * pt, 3 * pt, "•b"}, {48 * pt, 3 * pt, "--c"}}},
		{"enumerate", `\item a\item b\begin{enumerate}\item c\end{enumerate}`, []noOptLine{
			{24 * pt, 0, "1.a"}, {24 * pt, 3 * pt, "2.b"}, {48 * pt, 3 * pt, "(a)c"}}},
		{"description", `\item[X] a\item[Y] b\begin{description}\item[Z] c\end{description}`, []noOptLine{
			{24 * pt, 0, "Xa"}, {24 * pt, 3 * pt, "Yb"}, {48 * pt, 3 * pt, "Zc"}}},
	}
	for _, c := range cases {
		for _, v := range noOptVariants {
			e := runEI(t, `\begin{`+c.kind+`}`+v.opt+c.items+`\end{`+c.kind+`}`)
			if got := noOptLines(e.mvl); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%s %s: lines (indent, glue, text) = %v, want %v", c.kind, v.name, got, c.want)
			}
		}
	}
}

// Same invariant under an article fixture, where \topsep, \itemsep and \parsep
// are non-zero, so a mutant that zeroes the spacing fails against the fixed
// glue. Only itemize and enumerate: under this fixture description takes a
// bracket as literal text, which is a separate defect this test does not pin.
func TestEnumitemNoEffectiveOptionsKeepsSpacing(t *testing.T) {
	const pt = unity
	cases := []struct {
		kind string
		want []noOptLine
	}{
		{"itemize", []noOptLine{{24 * pt, 15 * pt, "•a"}, {24 * pt, 11 * pt, "•b"}, {48 * pt, 11 * pt, "–c"}}},
		{"enumerate", []noOptLine{{24 * pt, 15 * pt, "1.a"}, {24 * pt, 11 * pt, "2.b"}, {48 * pt, 11 * pt, "(a)c"}}},
	}
	for _, c := range cases {
		for _, v := range noOptVariants {
			src := `\documentclass{article}\usepackage{enumitem}\begin{document}\begin{` + c.kind + `}` + v.opt +
				`\item a\item b\begin{` + c.kind + `}\item c\end{` + c.kind + `}\end{` + c.kind + `}`
			e := runEI(t, src)
			if got := noOptLines(e.mvl); !reflect.DeepEqual(got, c.want) {
				t.Errorf("%s %s: lines (indent, glue, text) = %v, want %v", c.kind, v.name, got, c.want)
			}
		}
	}
}
