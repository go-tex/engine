// Copyright (c) 2026, the go-tex authors
//
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"math"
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
