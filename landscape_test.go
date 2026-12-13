// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// lsChars collects the characters of a page. With inside false it stops at a
// rotation, so what it returns is what the quarter turn left alone; with inside true it
// reads through it.
func lsChars(nodes []node, b *strings.Builder, inside bool) {
	for _, n := range nodes {
		switch v := n.(type) {
		case charNode:
			b.WriteRune(rune(v.ch))
		case *boxNode:
			lsChars(v.list, b, inside)
		case transformNode:
			if inside {
				lsChars(v.inner.list, b, inside)
			}
		}
	}
}

func lsText(p *boxNode, inside bool) string {
	var b strings.Builder
	lsChars([]node{p}, &b, inside)
	return b.String()
}

func lsHasTransform(nodes []node) bool {
	for _, n := range nodes {
		switch v := n.(type) {
		case transformNode:
			return true
		case *boxNode:
			if lsHasTransform(v.list) {
				return true
			}
		}
	}
	return false
}

func lsPages(t *testing.T, pkg, body string) []*boxNode {
	t.Helper()
	e := New()
	e.LoadLaTeX()
	e.SetFont(spMock{})
	src := `\documentclass{article}
` + pkg + `
\begin{document}
` + body + `
\end{document}`
	if _, err := e.Run(src); err != nil {
		t.Fatal(err)
	}
	return e.Pages()
}

const lsDoc = `PORTRAITONE
\begin{landscape}
SIDEWAYS
\end{landscape}
PORTRAITTWO`

// The environment exists under both packages, and under both it makes a page of its
// own: three pages, each holding only its own text.
func TestLandscapeDefinedByBothPackages(t *testing.T) {
	for _, pkg := range []string{`\usepackage{lscape}`, `\usepackage{pdflscape}`} {
		pages := lsPages(t, pkg, lsDoc)
		if len(pages) != 3 {
			t.Fatalf("%s: %d pages, want 3", pkg, len(pages))
		}
		for i, want := range []string{"PORTRAITONE", "SIDEWAYS", "PORTRAITTWO"} {
			if got := lsText(pages[i], true); !strings.Contains(got, want) {
				t.Errorf("%s: page %d holds %q, want %q", pkg, i+1, got, want)
			}
		}
	}
}

// \landscape and \endlandscape both \clearpage, so the text before and after never
// shares a page with the sideways one, however short it is.
func TestLandscapeForcesPageBreaksAround(t *testing.T) {
	pages := lsPages(t, `\usepackage{lscape}`, lsDoc)
	if len(pages) != 3 {
		t.Fatalf("%d pages, want 3", len(pages))
	}
	if got := lsText(pages[1], true); strings.Contains(got, "PORTRAIT") {
		t.Errorf("landscape page holds portrait text: %q", got)
	}
}

// Inside the environment \hsize is the portrait text height and \vsize the portrait
// text width; outside they are as before.
func TestLandscapeSwapsTheDimensions(t *testing.T) {
	body := `\ifdim\hsize>\vsize OUTSWAP\else OUTPLAIN\fi
\begin{landscape}
\ifdim\hsize>\vsize INSWAP\else INPLAIN\fi
\end{landscape}
\ifdim\hsize>\vsize BACKSWAP\else BACKPLAIN\fi`
	pages := lsPages(t, `\usepackage{lscape}`, body)
	if len(pages) != 3 {
		t.Fatalf("%d pages, want 3", len(pages))
	}
	for i, want := range []string{"OUTPLAIN", "INSWAP", "BACKPLAIN"} {
		if got := lsText(pages[i], true); !strings.Contains(got, want) {
			t.Errorf("page %d holds %q, want %q", i+1, got, want)
		}
	}
}

// \LS@rot turns the text block and nothing else: the foot (the folio of a plain page)
// stays upright where the portrait page keeps it.
func TestLandscapeRotatesTheBodyNotTheFoot(t *testing.T) {
	pages := lsPages(t, `\usepackage{lscape}`, lsDoc)
	land := pages[1]
	if !lsHasTransform(land.list) {
		t.Fatal("the landscape page carries no rotation")
	}
	if lsHasTransform(pages[0].list) || lsHasTransform(pages[2].list) {
		t.Error("a portrait page carries a rotation")
	}
	if got := lsText(land, false); strings.Contains(got, "SIDEWAYS") {
		t.Errorf("the body is outside the rotation: %q", got)
	}
	if got := lsText(land, false); !strings.Contains(got, "2") {
		t.Errorf("the folio is not left upright: %q", got)
	}
}

// pdflscape sets /Rotate 90 on the pages shipped inside the environment, and so does
// lscape under its pdftex option; plain lscape does not.
func TestLandscapePageRotateAttribute(t *testing.T) {
	cases := []struct {
		pkg  string
		want int
	}{
		{`\usepackage{pdflscape}`, 90},
		{`\usepackage[pdftex]{lscape}`, 90},
		{`\usepackage{lscape}`, 0},
	}
	for _, c := range cases {
		pages := lsPages(t, c.pkg, lsDoc)
		if len(pages) != 3 {
			t.Fatalf("%s: %d pages, want 3", c.pkg, len(pages))
		}
		for i, p := range pages {
			want := 0
			if i == 1 {
				want = c.want
			}
			if p.pageRotate != want {
				t.Errorf("%s: page %d /Rotate = %d, want %d", c.pkg, i+1, p.pageRotate, want)
			}
		}
	}
}

// Loading lscape or pdflscape must not print anything: the format body that defines
// \landscape runs in the middle of \usepackage and leaked the word "document".
func TestLandscapeLoadPrintsNothing(t *testing.T) {
	for _, pkg := range []string{`\usepackage{lscape}`, `\usepackage{pdflscape}`} {
		pages := lsPages(t, pkg, `Let $x \in \mathbb{R}$ hold.`)
		if len(pages) == 0 {
			t.Fatalf("%s: no page", pkg)
		}
		if got := lsText(pages[0], true); strings.Contains(got, "document") {
			t.Errorf("%s: stray text on the page: %q", pkg, got)
		}
	}
}

// A preamble file that loads lscape must keep reading to its own end afterwards. The
// format body's main loop used to run past the format, pop the \input level, and
// execute the rest of that file — and the document — as package code.
func TestLandscapeLoadedFromAnInputFileLeavesTheRestAlone(t *testing.T) {
	dir := t.TempDir()
	pre := "\\usepackage{lscape}\n\\newtheorem{lem}{Lemma}\n"
	if err := os.WriteFile(filepath.Join(dir, "zzpre.tex"), []byte(pre), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEXINPUTS", dir)
	e := New()
	e.LoadLaTeX()
	e.SetFont(spMock{})
	src := "\\documentclass{article}\n\\input{zzpre}\n\\begin{document}\n" +
		"\\begin{lem}Ceiling.\\end{lem}\n\\end{document}"
	if _, err := e.Run(src); err != nil {
		t.Fatal(err)
	}
	pages := e.Pages()
	if len(pages) == 0 {
		t.Fatal("no page")
	}
	got := lsText(pages[0], true)
	if !strings.Contains(got, "Lemma1") || !strings.Contains(got, "Ceiling") || strings.Contains(got, "document") {
		t.Errorf("preamble or lemma damaged: %q", got)
	}
}

// A landscape inside a landscape is one run of sideways text: the inner \end must
// not close the outer span, and the inner text is laid out once. This is a
// deliberate divergence, not TeX's behaviour: in real LaTeX the inner
// \let\LS@makecol=\@makecol (lscape.dtx v3.02:103) meets \@makecol already being
// \LS@makecol\LS@rot (:117), so \LS@makecol is recursive and LaTeX stops with
// "TeX capacity exceeded" at the next \@makecol.
func TestNestedLandscapeIsOneSidewaysRun(t *testing.T) {
	body := `PONE
\begin{landscape}
OUTERA
\begin{landscape}
INNERB
\end{landscape}
OUTERC
\end{landscape}
PTWO`
	pages := lsPages(t, `\usepackage{lscape}`, body)
	// each \landscape and \endlandscape is a \clearpage: five pages (our choice;
	// LaTeX has no answer here, it overflows)
	if len(pages) != 5 {
		t.Fatalf("%d pages, want 5", len(pages))
	}
	var all strings.Builder
	for _, p := range pages {
		all.WriteString(lsText(p, true))
	}
	for _, w := range []string{"PONE", "OUTERA", "INNERB", "OUTERC", "PTWO"} {
		if n := strings.Count(all.String(), w); n != 1 {
			t.Errorf("%s appears %d times, want 1", w, n)
		}
	}
	if lsHasTransform(pages[0].list) || lsHasTransform(pages[4].list) {
		t.Error("a portrait page carries a rotation (PTWO must be upright)")
	}
	for i := 1; i <= 3; i++ {
		if !lsHasTransform(pages[i].list) {
			t.Errorf("sideways page %d carries no rotation", i+1)
		}
	}
	for i, want := range []string{"PONE", "OUTERA", "INNERB", "OUTERC", "PTWO"} {
		if !strings.Contains(lsText(pages[i], true), want) {
			t.Errorf("page %d lacks %s", i+1, want)
		}
	}
}

// \textwidth keeps its portrait value inside the environment while \hsize and
// \linewidth swap (lscape.dtx:107-113 never assigns \textwidth).
func TestLandscapeKeepsTheTextWidth(t *testing.T) {
	body := `\newdimen\pw \pw=\textwidth
\begin{landscape}
\ifdim\textwidth=\pw TWKEPT\else TWMOVED\fi
\ifdim\hsize=\pw HSIZEKEPT\else HSIZESWAPPED\fi
\ifdim\linewidth=\pw LWKEPT\else LWSWAPPED\fi
\end{landscape}
\ifdim\textwidth=\pw TWAFTER\else TWBROKEN\fi`
	pages := lsPages(t, `\usepackage{lscape}`, body)
	var all strings.Builder
	for _, p := range pages {
		all.WriteString(lsText(p, true))
	}
	got := all.String()
	for _, w := range []string{"TWKEPT", "HSIZESWAPPED", "LWSWAPPED", "TWAFTER"} {
		if !strings.Contains(got, w) {
			t.Errorf("missing %s in %q", w, got)
		}
	}
}
