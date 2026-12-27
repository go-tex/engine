// Copyright (c) 2026, the go-tex authors
//
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"math"
	"regexp"
	"strconv"
	"testing"
)

// \@topnewpage sets the \twocolumn[...] argument in a box of its own:
// \vbox{\hsize\textwidth \@parboxrestore \col@number\@ne #1 ...}
// (latex.ltx:18765-18806). A declaration made in the argument therefore ends with
// it, and the paragraphs in it start with \@parboxrestore's \parindent 0pt.
func TestTwocolumnBandIsAGroup(t *testing.T) {
	at2 := func(top string) string {
		t.Helper()
		src := "\\documentclass[twocolumn]{article}\\begin{document}\n" +
			top + "\n\\noindent BODY\\par\\noindent NEXT\n\\end{document}\n"
		pages, err := CompileToSVGPages([]byte(src), Options{})
		if err != nil {
			t.Fatal(err)
		}
		return string(pages[0])
	}
	at := func(band string) string {
		t.Helper()
		return at2("\\twocolumn[" + band + "]")
	}
	place := func(svg, word string) (x, y float64) {
		t.Helper()
		re := regexp.MustCompile(`<tspan[^>]*\sx="([0-9.]+)[^"]*"[^>]*\sy="([0-9.]+)"[^>]*>` + word + `\s*</tspan>`)
		m := re.FindStringSubmatch(svg)
		if m == nil {
			t.Fatalf("no %s in %s", word, svg)
		}
		x, _ = strconv.ParseFloat(m[1], 64)
		y, _ = strconv.ParseFloat(m[2], 64)
		return x, y
	}

	for _, decl := range []string{`\Huge`, `\centering`} {
		leaked := at(decl + ` BAND\par`)
		// Not braces: the delimited argument [{...}] loses them.
		grouped := at(`\begingroup` + decl + ` BAND\par\endgroup`)
		for _, word := range []string{"BODY", "NEXT"} {
			x, y := place(leaked, word)
			wx, wy := place(grouped, word)
			if math.Abs(x-wx) > 0.02 || math.Abs(y-wy) > 0.02 {
				t.Errorf("after \\twocolumn[%s BAND\\par], %s is at (%.2f, %.2f), want (%.2f, %.2f)", decl, word, x, y, wx, wy)
			}
		}
	}

	// article.cls's \maketitle: \ifnum\col@number=\@ne \@maketitle
	// \else \twocolumn[\@maketitle]\fi.
	title := func(body string) float64 {
		t.Helper()
		_, y := place(at2(`\title{T}\author{A}\date{D}`+body), "BODY")
		return y
	}
	if got, want := title(`\twocolumn[\maketitle]`), title(`\maketitle`); math.Abs(got-want) > 0.02 {
		t.Errorf("BODY is at y %.2f after \\twocolumn[\\maketitle], want %.2f as after \\maketitle", got, want)
	}

	x, _ := place(at(`BAND\par`), "BAND")
	want, _ := place(at(`\noindent BAND\par`), "BAND")
	if math.Abs(x-want) > 0.02 {
		t.Errorf("the band's paragraph starts at x %.2f, want %.2f: no \\parindent in the band", x, want)
	}

	// \parskip is zero in the band too, whatever the document's is.
	step := func(before string) float64 {
		t.Helper()
		svg := at2(before + `\twocolumn[BAND\par TWO\par]`)
		_, first := place(svg, "BAND")
		_, second := place(svg, "TWO")
		return second - first
	}
	if got, want := step(`\setlength\parskip{30pt}`), step(""); math.Abs(got-want) > 0.02 {
		t.Errorf("the band's paragraphs are %.2f apart under \\parskip 30pt, want %.2f: no \\parskip in the band", got, want)
	}
}
