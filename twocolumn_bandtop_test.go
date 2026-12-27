// Copyright (c) 2026, the go-tex authors
//
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// A \twocolumn[...] band takes no \topskip above it: \@combinedblfloats unvboxes it
// straight into the output box (latex.ltx:19126-19133), outside the page builder. So
// the band's first baseline does not depend on what follows it inside the band, and
// every point of \vspace at its end moves the columns by that point.
//
// \@topnewpage ends the band with \vskip-\dbltextfloatsep, which leaves a short band
// less than \topskip high. The page used to make that up to \topskip.
func TestShortFullWidthBandTakesNoTopskip(t *testing.T) {
	at := func(tail string) (band, body float64) {
		t.Helper()
		src := "\\documentclass[twocolumn]{article}\\begin{document}\n" +
			"\\twocolumn[\\noindent BAND\\par" + tail + "]\n\\noindent BODY\n\\end{document}\n"
		pages, err := CompileToSVGPages([]byte(src), Options{})
		if err != nil {
			t.Fatal(err)
		}
		band, okBand := wordY(string(pages[0]), "BAND")
		body, okBody := wordY(string(pages[0]), "BODY")
		if !okBand || !okBody {
			t.Fatalf("%q: BAND found %v, BODY found %v", tail, okBand, okBody)
		}
		return band, body
	}
	band0, body0 := at("")
	band10, body10 := at(`\vspace{10pt}`)
	band60, body60 := at(`\vspace{60pt}`)
	if math.Abs(band0-band60) > 0.02 || math.Abs(band10-band60) > 0.02 {
		t.Errorf("BAND baseline moves with the band's height: %.2f, %.2f, %.2f", band0, band10, band60)
	}
	tenPt := (body60 - body10) / 5
	if tenPt <= 0 {
		t.Fatalf("BODY did not move down with a taller band: %.2f, %.2f", body10, body60)
	}
	if math.Abs((body10-body0)-tenPt) > 0.05 {
		t.Errorf("\\vspace{10pt} at the band's end moved BODY by %.2f, want %.2f", body10-body0, tenPt)
	}
}

// figure* and table* go through \@combinedblfloats too, so a float band lower
// than \topskip takes none either: every point of height in the float moves the
// columns by one point.
func TestShortFloatBandTakesNoTopskip(t *testing.T) {
	t.Setenv("GOTEX_TWOCOLUMN", "1") // a figure* is a full-width band behind this
	body := func(height string) float64 {
		t.Helper()
		src := "\\documentclass[twocolumn]{article}\\begin{document}\n" +
			"\\begin{figure*}[t]\\hrule height " + height + "\\end{figure*}\n\\noindent BODY\n\\end{document}\n"
		pages, err := CompileToSVGPages([]byte(src), Options{})
		if err != nil {
			t.Fatal(err)
		}
		y, ok := wordY(string(pages[0]), "BODY")
		if !ok {
			t.Fatalf("%s: no BODY", height)
		}
		return y
	}
	h1, h3 := body("1pt"), body("3pt")
	h20, h60 := body("20pt"), body("60pt")
	pt := (h60 - h20) / 40
	if pt <= 0 {
		t.Fatalf("BODY did not move down with a taller float: %.2f, %.2f", h20, h60)
	}
	if math.Abs((h3-h1)-2*pt) > 0.05 {
		t.Errorf("2pt more of float moved BODY by %.2f, want %.2f", h3-h1, 2*pt)
	}
}

// The room a band takes from the columns never counted a \topskip above it, so
// putting one there pushed a full page past the text height.
func TestFullPageUnderAShortBandStaysInTheTextHeight(t *testing.T) {
	src := "\\documentclass[twocolumn]{article}\\begin{document}\n" +
		"\\twocolumn[\\noindent BAND]\n" + strings.Repeat("\\noindent L\\par\n", 200) + "\\end{document}\n"
	pages, err := CompileToSVGPages([]byte(src), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) < 2 {
		t.Fatalf("%d pages, want at least 2", len(pages))
	}
	re := regexp.MustCompile(`<tspan[^>]*\sy="([0-9.]+)"[^>]*>L\s*</tspan>`)
	lowest := func(page string) (y float64) {
		for _, m := range re.FindAllStringSubmatch(page, -1) {
			v, _ := strconv.ParseFloat(m[1], 64)
			y = math.Max(y, v)
		}
		return y
	}
	banded, plain := lowest(pages[0]), lowest(pages[1])
	if banded == 0 || plain == 0 {
		t.Fatalf("no line found: %.2f, %.2f", banded, plain)
	}
	if banded > plain+0.02 {
		t.Errorf("the last line under the band is at y %.2f, below a plain page's %.2f", banded, plain)
	}
}
