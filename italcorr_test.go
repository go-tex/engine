// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// \/ is the glyph's italic correction (XeTeX: max(0, bbox.xMax − advance)) and
// \textit/\emph/\textbf/… end with one unless "," or "." follows (the kernel's
// \check@icr, \nocorrlist). \/ was \def\/{} and the text commands were {#2#1}, so
// every row below except the four plain ones was short. Each want is the width
// tectonic prints for the same line of testdata/parity/italcorr.tex.
//
// \textsl{f} needs the CONTROL box (GlyphControlBox): read from the flattened
// outline it was 4.64pt. Not here: \textsf{f} is set in the roman, which is the
// missing sans family, not the correction.
//
// ⭐ THE ITALIC CORRECTION IS NOW THE TFM'S, as pdflatex reads it, and no longer
// the OpenType glyph's max(0, xMax − advance). Every row that ends with a
// correction moved by exactly TFM − OTF: roman f 0.7922pt against 0.50998pt (+0.2822,
// the "f-ic" row), italic f 1.7278 against 1.44998, italic o 0.26222 against 0.
// The TFM figures are asserted against pdflatex itself in
// tfm_fontdimen_test.go (ic(f), ic(A), ic(T), ic(1), ic(W) of 42 faces and sizes);
// the rows without a correction are unchanged tectonic widths, and the advances
// are the OpenType ones until the widths come from the TFM (stage 4).
// gotex:reference tectonic -- the rows without an italic correction of testdata/parity/italcorr.tex (go-tex/engine#677)
func TestParityItalicCorrection(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("testdata", "parity", "italcorr.tex"))
	if err != nil {
		t.Fatal(err)
	}
	e, err := compile(src, Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, f := range strings.Fields(e.out.String()) {
		name, val, ok := strings.Cut(f, "=")
		if !ok || !strings.HasSuffix(val, "pt") {
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimSuffix(val, "pt"), 64)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		got[name] = v
	}
	want := []struct {
		name string
		pt   float64
	}{
		{"f", 3.06},
		{"f-ic", 3.8522},
		{"itshape-f", 3.07},
		{"itshape-f-ic", 4.7978},
		{"itshape-d", 5.11},
		{"itshape-d-ic", 5.8766},
		{"fontcharic-f", 0.7922},
		{"fontcharic-itshape-f", 1.7278},
		{"fontcharic-itshape-o", 0.26222},
		{"textit-f", 4.7978},
		{"textit-d", 5.8766},
		{"textit-f-dot", 5.85},
		{"textit-f-comma", 5.85},
		{"textit-f-paren", 8.6878},
		{"textit-f-nocorr", 4.7978},
		{"textit-nocorr-f", 4.7978},
		{"textit-f-nocorrin", 3.07},
		{"textit-f-space-x", 13.408},
		{"textit-f-skip-x", 13.078},
		{"textit-f-skip-in-x", 12.078},
		{"textit-f-penalty-x", 10.078},
		{"textit-empty", 0},
		{"textit-ff", 9.5955},
		// These three follow pdflatex, not the XeTeX reference: \fontdimen1
		// of Latin Modern italic is its TFM slant, so \check@icl/\check@icr
		// skip the correction where pdflatex does (italcorr_pdflatex_test.go
		// asserts the rule against pdflatex itself). itshape-emph-f also
		// differs from pdflatex: \em here does not turn a nested \emph upright.
		{"x-textit-f", 10.078},
		{"emph-f", 4.7978},
		{"itshape-emph-f", 3.07},
		{"textup-itshape-f", 4.7978},
		{"itshape-f-textup-x", 10.078},
		{"textbf-f", 4.6439},
		{"bfseries-f", 3.51},
		{"textrm-f", 3.8522},
		{"textsc-f", 5.36},
		{"texttt-f", 5.25},
		{"textsl-f", 4.9196},
	}
	for _, w := range want {
		v, ok := got[w.name]
		if !ok {
			t.Errorf("%s: no width printed", w.name)
			continue
		}
		if d := v - w.pt; d > 0.005 || d < -0.005 {
			t.Errorf("%s is %.5gpt, tectonic %.5gpt", w.name, v, w.pt)
		}
	}
}

// A text command in a running head survives the mark's \edef. sn-jnl.cls:486
// writes \markboth{\textit{\s@title}}{\textit{\s@title}}; \textit is robust in
// LaTeX, and \protected here. Defined with a plain \def, it expanded inside that
// \edef into \text@command's own \edef and \futurelet, and the head of every page
// of 2209.13768 was lost with its page number.
func TestATextCommandInARunningHeadReachesTheHead(t *testing.T) {
	e := New()
	if err := e.LoadLaTeX(); err != nil {
		t.Fatal(err)
	}
	e.SetFont(spMock{})
	if _, err := e.Run(`\documentclass{article}\pagestyle{headings}\begin{document}` +
		`\markboth{\textit{Tete}}{\textit{Tete}}Premiere page.` +
		`\newpage Deuxieme page.\end{document}`); err != nil {
		t.Fatal(err)
	}
	if page := pageText(e); !strings.Contains(page, "Tete") {
		t.Errorf("the \\textit head did not reach the page: %q", page)
	}
}
