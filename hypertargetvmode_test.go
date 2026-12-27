// Copyright (c) 2026, the go-tex authors
//
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"bytes"
	"strings"
	"testing"
)

// lastWordBaseline returns the baseline of the first tspan holding word on the
// only page of src.
func lastWordBaseline(t *testing.T, src, word string) float64 {
	t.Helper()
	pages, err := CompileToSVGPages([]byte(src), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 {
		t.Fatalf("got %d pages, want 1", len(pages))
	}
	y, ok := wordY(string(pages[0]), word)
	if !ok {
		t.Fatalf("word %q not found", word)
	}
	return y
}

// An EMPTY \hypertarget between paragraphs is an anchor and nothing else:
// hyperref.sty's \hyper@@anchor emits a \pdfdest whatsit through \Hy@raisedlink,
// which never says \leavevmode, so no paragraph is opened and nothing below it
// moves. It used to open one, costing a blank line per target.
func TestEmptyHypertargetInVerticalModeTakesNoRoom(t *testing.T) {
	const pre = `\documentclass{article}\begin{document}`
	const post = "\\end{document}\n"
	cases := []struct{ name, plain, anchored string }{
		{
			"before a heading, mid page",
			"PARA\n\n\\vspace{10pt}\n\\section{HEAD}\n",
			"PARA\n\n\\vspace{10pt}\n\\hypertarget{x}{}\n\\section{HEAD}\n",
		},
		{
			"two targets in a row",
			"PARA\n\n\\vspace{10pt}\n\\section{HEAD}\n",
			"PARA\n\n\\vspace{10pt}\n\\hypertarget{x}{}\n\\hypertarget{y}{}\n\\section{HEAD}\n",
		},
		{
			"between two paragraphs",
			"PARA\n\nHEAD\n",
			"PARA\n\n\\hypertarget{x}{}\n\nHEAD\n",
		},
		{
			"at the top of the document",
			"HEAD\n",
			"\\hypertarget{x}{}\n\nHEAD\n",
		},
	}
	for _, c := range cases {
		want := lastWordBaseline(t, pre+c.plain+post, "HEAD")
		got := lastWordBaseline(t, pre+c.anchored+post, "HEAD")
		if got != want {
			t.Errorf("%s: baseline %v with the empty target, %v without", c.name, got, want)
		}
	}
}

// The destination survives being placed as a whatsit: an id in SVG, a named
// destination in PDF.
func TestEmptyHypertargetInVerticalModeKeepsItsDestination(t *testing.T) {
	src := "\\documentclass{article}\\begin{document}\n" +
		"\\hyperlink{a&b}{go}\n\n\\hypertarget{a&b}{}\n\nHEAD\n\\end{document}\n"
	pages, err := CompileToSVGPages([]byte(src), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if svg := string(pages[0]); !strings.Contains(svg, `<g id="a&amp;b"></g>`) {
		t.Errorf("SVG lacks the empty destination: %s", svg)
	}

	fp := pdfFontOrSkip(t)
	e := New()
	e.LoadLaTeX()
	e.Run(`\font\rm={` + fp + `} at 12pt \rm \hsize=300pt \baselineskip=15pt `)
	// No \hyperlink: the name can then only reach the file from the destination.
	if _, err := e.Run("PARA\\par\n\\hypertarget{sec}{}\nHEAD\\par"); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := e.RenderPDF(&buf, 24); err != nil {
		t.Fatalf("RenderPDF: %v", err)
	}
	for _, want := range []string{"/Dests", "(sec)"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("PDF lacks %q", want)
		}
	}
}
