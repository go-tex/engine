// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"bytes"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-deltasync/seqdiff"
)

// noFonts returns a copy of ws with no font on any word: what a PDF whose content
// streams could not be read leaves behind.
func noFonts(ws []normWord) []normWord {
	out := cloneDoc(ws)
	for i := range out {
		out[i].font, out[i].size = "", 0
	}
	return out
}

// TestStyleNotMeasuredWithoutFonts: with no pair carrying a font on both sides,
// style is n/a. It used to be 0.0, the lowest value, so it became "dominant" on
// papers whose fonts were never read.
func TestStyleNotMeasuredWithoutFonts(t *testing.T) {
	s := scoreLayoutFull(noFonts(subDoc()), noFonts(subDoc()), 1, 1, nil, nil).sub
	if s.measured("style") || s.stylePairs != 0 {
		t.Fatalf("style = %v over %d pairs, want n/a over 0", s.style, s.stylePairs)
	}
	// One side only: still no pair to compare.
	s = scoreLayoutFull(subDoc(), noFonts(subDoc()), 1, 1, nil, nil).sub
	if s.measured("style") {
		t.Fatalf("style = %v with fonts on one side only, want n/a", s.style)
	}
	// A pair on both sides IS measured.
	if s := subsOf(subDoc(), nil, nil); !s.measured("style") || s.stylePairs != 100 {
		t.Fatalf("style = %v over %d pairs, want measured over 100", s.style, s.stylePairs)
	}
}

// TestNotMeasuredNeverDominant: the lowest MEASURED category wins, whatever the
// not-measured ones would have read.
func TestNotMeasuredNeverDominant(t *testing.T) {
	s := subScores{content: 0.9, geometry: math.NaN(), placement: 0.8, graphics: math.NaN(), style: math.NaN()}
	if d := s.dominant(); d != "placement" {
		t.Errorf("dominant = %s, want placement (the lowest measured)", d)
	}
	none := subScores{content: math.NaN(), geometry: math.NaN(), placement: math.NaN(), graphics: math.NaN(), style: math.NaN()}
	if d := none.dominant(); d != "n/a" {
		t.Errorf("dominant with nothing measured = %s, want n/a", d)
	}
}

// TestGeometryNotMeasuredWithoutBodyPairs: a document whose every matched word is
// float material has no body pair; geometry is n/a, not 0.
func TestGeometryNotMeasuredWithoutBodyPairs(t *testing.T) {
	mk := func() []normWord {
		ws := subDoc()
		for i := range ws {
			ws[i].float = true
		}
		return ws
	}
	s := scoreLayoutFull(mk(), mk(), 1, 1, nil, nil).sub
	if s.measured("geometry") || s.bodyPairs != 0 {
		t.Fatalf("geometry = %v over %d body pairs, want n/a over 0", s.geometry, s.bodyPairs)
	}
	if d := s.dominant(); d == "geometry" {
		t.Fatalf("an unmeasured geometry must not be dominant")
	}
}

// TestGraphicsNotMeasuredWhenUnread: a side whose graphics could not be read says
// nothing about graphics, whatever the other side holds; and two sides with no
// graphic at all have nothing to compare either (it used to read as a perfect 1,
// which included "both PDFs failed to open").
func TestGraphicsNotMeasuredWhenUnread(t *testing.T) {
	a := graphic{page: 0, x0: 100, y0: 100, x1: 300, y1: 250}
	s := scoreLayoutRead(subDoc(), subDoc(), 1, 1, []graphic{a}, nil, unread{gfx: true}).sub
	if s.measured("graphics") {
		t.Fatalf("graphics = %v with an unread side, want n/a", s.graphics)
	}
	if s.refGfx != 1 || s.gotGfx != 0 {
		t.Errorf("graphic counts = %d/%d, want 1/0 reported even when unread", s.refGfx, s.gotGfx)
	}
	s = scoreLayoutRead(subDoc(), subDoc(), 1, 1, nil, nil, unread{}).sub
	if s.measured("graphics") {
		t.Fatalf("graphics = %v with no graphic on either side, want n/a", s.graphics)
	}
	// Read, with graphics on both sides: measured.
	if s := scoreLayoutRead(subDoc(), subDoc(), 1, 1, []graphic{a}, []graphic{a}, unread{}).sub; !near(s.graphics, 1) {
		t.Fatalf("graphics = %v, want 1", s.graphics)
	}
}

// TestStyleNotMeasuredWhenFontsUnread: fonts that could not be read on a page of
// either side make style n/a even though other pages' pairs carry fonts; graphics
// stays measured, the two flags being independent.
func TestStyleNotMeasuredWhenFontsUnread(t *testing.T) {
	a := graphic{page: 0, x0: 100, y0: 100, x1: 300, y1: 250}
	s := scoreLayoutRead(subDoc(), subDoc(), 1, 1, []graphic{a}, []graphic{a}, unread{fonts: true}).sub
	if s.measured("style") {
		t.Fatalf("style = %v with unread fonts, want n/a", s.style)
	}
	if s.stylePairs != 100 {
		t.Errorf("style pairs = %d, want the 100 readable ones still reported", s.stylePairs)
	}
	if !s.measured("graphics") {
		t.Errorf("graphics n/a because fonts were unread")
	}
	if s := scoreLayoutRead(subDoc(), subDoc(), 1, 1, nil, nil, unread{}).sub; !s.measured("style") {
		t.Errorf("style n/a with every font read")
	}
}

// TestGraphicsContentIdentity: two graphics of the same size are the same figure
// only when their content ids do not contradict each other. With one of two
// same-size figures missing in gotex, the surviving one must pair with its own
// twin, and the other reference figure is a loss; an unknown id stays compatible.
func TestGraphicsContentIdentity(t *testing.T) {
	mk := func(page int, id string) graphic {
		return graphic{page: page, x0: 100, y0: 100, x1: 300, y1: 250, id: id}
	}
	ref := []graphic{mk(0, "image:10x10"), mk(1, "image:20x20")}
	// gotex lost the first figure and kept the second, one page earlier.
	got := []graphic{mk(0, "image:20x20")}
	s := subsOf(subDoc(), ref, got)
	if s.gfxMoved != 1 {
		t.Errorf("moved = %d, want 1 (the surviving figure pairs with its own twin)", s.gfxMoved)
	}
	if want := 2.0 * 1 / 3; !near(s.graphics, want) {
		t.Errorf("graphics = %v, want %v (one of two figures lost)", s.graphics, want)
	}
	// Different content at the same size on the same page is not a match.
	if s := subsOf(subDoc(), []graphic{mk(0, "image:10x10")}, []graphic{mk(0, "image:20x20")}); s.graphics != 0 {
		t.Errorf("graphics = %v for two different images of one size, want 0", s.graphics)
	}
	// An id unknown on one side is compatible.
	if s := subsOf(subDoc(), []graphic{mk(0, "form:ab")}, []graphic{mk(0, "")}); !near(s.graphics, 1) {
		t.Errorf("graphics = %v with an unknown id, want 1", s.graphics)
	}
}

// TestGraphicsOnePageShift: every figure one page later in gotex is the same set
// of figures. Matched page by page this scored 0; it must score 1, and the shift
// is reported as moved.
func TestGraphicsOnePageShift(t *testing.T) {
	mk := func(page int, w, h float64) graphic {
		return graphic{page: page, x0: 100, y0: 100, x1: 100 + w, y1: 100 + h}
	}
	ref := []graphic{mk(0, 100, 50), mk(1, 200, 80), mk(2, 120, 160)}
	got := []graphic{mk(1, 100, 50), mk(2, 200, 80), mk(3, 120, 160)}
	s := subsOf(subDoc(), ref, got)
	if !near(s.graphics, 1) {
		t.Fatalf("graphics = %v after a uniform one-page shift, want 1", s.graphics)
	}
	if s.gfxMoved != 3 {
		t.Errorf("moved = %d, want 3", s.gfxMoved)
	}
	if !strings.Contains(s.first["graphics"], "moved to page 2") {
		t.Errorf("first graphics = %q, want the shift named", s.first["graphics"])
	}
	// A graphic that exists on one side only is still a loss.
	s = subsOf(subDoc(), ref, got[:2])
	if !(s.graphics < 1) || s.gfxMoved != 2 {
		t.Errorf("graphics = %v moved %d with a missing figure, want < 1 and 2 moved", s.graphics, s.gfxMoved)
	}
	// Same-page matches come first: no shift is reported when pages agree.
	if s := subsOf(subDoc(), ref, ref); s.gfxMoved != 0 || !near(s.graphics, 1) {
		t.Errorf("identical graphics: graphics = %v moved %d", s.graphics, s.gfxMoved)
	}
}

// TestGraphicsSwapKeepsDocumentOrder: TeX keeps floats of one class in order, so
// two figures that swap pages are not both the same figure moved. Pairing across
// pages is order-preserving: only one of the two may earn "moved" credit.
func TestGraphicsSwapKeepsDocumentOrder(t *testing.T) {
	mk := func(page int, w, h float64) graphic {
		return graphic{page: page, x0: 100, y0: 100, x1: 100 + w, y1: 100 + h}
	}
	ref := []graphic{mk(0, 100, 50), mk(1, 200, 80)}
	got := []graphic{mk(0, 200, 80), mk(1, 100, 50)}
	s := subsOf(subDoc(), ref, got)
	if s.gfxMoved != 1 {
		t.Errorf("moved = %d for a swap, want 1 (order-preserving)", s.gfxMoved)
	}
	if want := 2.0 * 1 / 4; !near(s.graphics, want) {
		t.Errorf("graphics = %v, want %v", s.graphics, want)
	}
	// The same order shifted is still fully credited (see TestGraphicsOnePageShift).
	got = []graphic{mk(1, 100, 50), mk(2, 200, 80)}
	if s := subsOf(subDoc(), ref, got); s.gfxMoved != 2 || !near(s.graphics, 1) {
		t.Errorf("shift: moved %d graphics %v, want 2 and 1", s.gfxMoved, s.graphics)
	}
}

// TestGraphicsEqualSizeFormsSwapUndetected pins the limit of the graphics score:
// two figures of equal size are indistinguishable unless their ids differ. Forms
// (included PDF figures) carry no id, so their swap scores 1.0 with nothing moved;
// images with different pixel grids are told apart and the swap costs credit.
func TestGraphicsEqualSizeFormsSwapUndetected(t *testing.T) {
	mk := func(page int, id string) graphic {
		return graphic{page: page, x0: 100, y0: 100, x1: 400, y1: 300, id: id}
	}
	// No ids (forms): swapped across pages, undetected.
	s := subsOf(subDoc(), []graphic{mk(0, ""), mk(1, "")}, []graphic{mk(0, ""), mk(1, "")})
	if s.gfxMoved != 0 || !near(s.graphics, 1) {
		t.Errorf("equal-size forms: moved %d graphics %v, want 0 and 1 (indistinguishable)", s.gfxMoved, s.graphics)
	}
	// Different image ids: the swap is seen, only one figure keeps its order.
	ref := []graphic{mk(0, "image:10x10"), mk(1, "image:20x20")}
	got := []graphic{mk(0, "image:20x20"), mk(1, "image:10x10")}
	s = subsOf(subDoc(), ref, got)
	if s.gfxMoved != 1 || !near(s.graphics, 0.5) {
		t.Errorf("equal-size images with different ids: moved %d graphics %v, want 1 and 0.5", s.gfxMoved, s.graphics)
	}
}

// TestGraphicsDigestConfirmsAndNeverForbids: a digest that agrees takes its pair
// first (the swap of two equal-size forms across pages is then seen, as moved),
// and a digest that disagrees forbids nothing here (the pair is still made by
// size; the general guarantee is TestGraphicsDigestNeverLowersTheScore).
func TestGraphicsDigestConfirmsAndNeverForbids(t *testing.T) {
	mk := func(page int, digest string) graphic {
		return graphic{page: page, x0: 100, y0: 100, x1: 400, y1: 300, digest: digest}
	}
	// Swapped across pages with digests: both figures are credited, both moved.
	s := subsOf(subDoc(), []graphic{mk(0, "a"), mk(1, "b")}, []graphic{mk(0, "b"), mk(1, "a")})
	if s.gfxMoved != 2 || !near(s.graphics, 1) {
		t.Errorf("swap with digests: moved %d graphics %v, want 2 and 1", s.gfxMoved, s.graphics)
	}
	// Different digests, same size, same page: still one figure each, nothing moved.
	s = subsOf(subDoc(), []graphic{mk(0, "a")}, []graphic{mk(0, "z")})
	if s.gfxMoved != 0 || !near(s.graphics, 1) {
		t.Errorf("disagreeing digests: moved %d graphics %v, want 0 and 1 (a digest never forbids)", s.gfxMoved, s.graphics)
	}
	// A missing digest on one side confirms nothing and forbids nothing.
	s = subsOf(subDoc(), []graphic{mk(0, "a")}, []graphic{mk(0, "")})
	if s.gfxMoved != 0 || !near(s.graphics, 1) {
		t.Errorf("one side without digest: moved %d graphics %v, want 0 and 1", s.gfxMoved, s.graphics)
	}
}

// TestGraphicsDigestNeverLowersTheScore: the 10 % size rule is not transitive, so
// a pair taken because its digests agree can take the partner another figure
// needed. One page, equal heights: reference widths 100 (a) and 117 (b), ours 92
// (z) and 109 (a). By size alone 100~92 and 117~109 pair (1.0); by digest first,
// 100~109 pairs and 117~92 cannot (0.5). The digest result must not be used.
func TestGraphicsDigestNeverLowersTheScore(t *testing.T) {
	mk := func(w float64, digest string) graphic {
		return graphic{page: 0, x0: 100, y0: 100, x1: 100 + w, y1: 150, digest: digest}
	}
	ref := []graphic{mk(100, "a"), mk(117, "b")}
	got := []graphic{mk(92, "z"), mk(109, "a")}
	plain := []graphic{mk(100, ""), mk(117, "")}
	gotPlain := []graphic{mk(92, ""), mk(109, "")}
	without := subsOf(subDoc(), plain, gotPlain).graphics
	if !near(without, 1) {
		t.Fatalf("probe without digests = %v, want 1", without)
	}
	if with := subsOf(subDoc(), ref, got).graphics; with < without {
		t.Errorf("with digests %v < without %v: a digest forbade a pair that matched", with, without)
	}
}

// TestGraphicsFirstDivergenceIsInDocumentOrder: the moved figures are named in
// document order whichever pass paired them. The figure on page 6, paired first
// by its digest, must not hide the earlier one on page 1.
func TestGraphicsFirstDivergenceIsInDocumentOrder(t *testing.T) {
	mk := func(page int, w float64, digest string) graphic {
		return graphic{page: page, x0: 100, y0: 100, x1: 100 + w, y1: 150, digest: digest}
	}
	ref := []graphic{mk(0, 100, ""), mk(5, 300, "d")}
	got := []graphic{mk(1, 100, ""), mk(6, 300, "d")}
	s := subsOf(subDoc(), ref, got)
	if s.gfxMoved != 2 || !near(s.graphics, 1) {
		t.Fatalf("moved %d graphics %v, want 2 and 1", s.gfxMoved, s.graphics)
	}
	if want := "page 1 (moved to page 2)"; !strings.Contains(s.first["graphics"], want) {
		t.Errorf("first graphics = %q, want %q", s.first["graphics"], want)
	}
}

// TestGraphicsSamePageReorderIsNotMoved: two figures painted in the opposite
// order on one page are paired across, but neither changed page.
func TestGraphicsSamePageReorderIsNotMoved(t *testing.T) {
	mk := func(digest string) graphic {
		return graphic{page: 0, x0: 100, y0: 100, x1: 400, y1: 300, digest: digest}
	}
	s := subsOf(subDoc(), []graphic{mk("a"), mk("b")}, []graphic{mk("b"), mk("a")})
	if s.gfxMoved != 0 || !near(s.graphics, 1) {
		t.Errorf("same-page reorder: moved %d graphics %v, want 0 and 1", s.gfxMoved, s.graphics)
	}
	if f := s.first["graphics"]; f != "" {
		t.Errorf("first graphics = %q, want none", f)
	}
}

// TestOrderedPairsEmptyAndError: an empty side yields no pairs, and an alignment
// that errors pairs nothing (no credit without a script).
func TestOrderedPairsEmptyAndError(t *testing.T) {
	if p := orderedPairs(nil, []int{0}, func(i, j int) bool { return true }); len(p) != 0 {
		t.Errorf("empty side paired %v", p)
	}
	if p := orderedPairs([]int{0, 1}, []int{0, 1}, func(i, j int) bool { return i == j }); len(p) != 2 {
		t.Errorf("identical sequences paired %v, want 2", p)
	}
	saved := gfxAlign
	defer func() { gfxAlign = saved }()
	gfxAlign = func(a, b []int, eq func(x, y int) bool, o *seqdiff.Options) (seqdiff.Script, error) {
		// A script alongside the error: it must still earn no credit.
		return seqdiff.Script{Ops: []seqdiff.Op{{Kind: seqdiff.Equal, A: 0, B: 0}}}, errors.New("boom")
	}
	if p := orderedPairs([]int{0}, []int{0}, func(i, j int) bool { return true }); len(p) != 0 {
		t.Errorf("failed alignment paired %v", p)
	}
}

// TestPlacementNotMeasuredWithoutFloats: nothing placed, nothing measured.
func TestPlacementNotMeasuredWithoutFloats(t *testing.T) {
	if s := subsOf(subDoc(), nil, nil); s.measured("placement") {
		t.Fatalf("placement = %v with no caption and no float word, want n/a", s.placement)
	}
}

// TestStyleComputerModernEqualsLatinModern: pdflatex sets a default paper in
// CMR10/CMBX12/CMTI10, gotex in the Latin Modern faces of the same design. Raw
// name equality scored 0 on every such paper; the same face under another name is
// agreement, and a different shape is not.
func TestStyleComputerModernEqualsLatinModern(t *testing.T) {
	pairs := []struct{ cm, lm string }{
		{"CMR10", "LMRoman10-Regular"},
		{"CMR12", "LMRoman12-Regular"},
		{"ABCDEF+CMBX12", "LMRoman12-Bold"},
		{"CMTI10", "LMRoman10-Italic"},
		{"CMSL10", "LMRomanSlant10-Regular"},
		{"CMCSC10", "LMRomanCaps10-Regular"},
		{"CMTT10", "LMMono10-Regular"},
		{"CMSS10", "LMSans10-Regular"},
		{"CMSSBX10", "LMSans10-Bold"},
		{"CMMI10", "LMMathItalic10-Regular"},
		{"CMSY10", "LMMathSymbols10-Regular"},
		{"CMEX10", "LMMathExtension10-Regular"},
		{"CMR10", "LMRoman10"},
	}
	for _, p := range pairs {
		if fontKey(p.cm) != fontKey(p.lm) {
			t.Errorf("fontKey(%s) = %q, fontKey(%s) = %q, want equal", p.cm, fontKey(p.cm), p.lm, fontKey(p.lm))
		}
	}
	for _, p := range [][2]string{
		{"CMR10", "LMRoman10-Italic"},
		{"CMR10", "LMRoman10-Bold"},
		{"CMBX12", "LMRoman12-Regular"},
		{"CMR10", "LMMono10-Regular"},
		{"CMR10", "Times-Roman"},
		{"Times-Roman", "Times-Bold"},
	} {
		if fontKey(p[0]) == fontKey(p[1]) {
			t.Errorf("fontKey(%s) == fontKey(%s) = %q, want different", p[0], p[1], fontKey(p[0]))
		}
	}
	// Bold applies to a shape-carrying family (slant, caps) but a math face
	// keeps its key: cmmib is math:italic.
	if fontKey("CMBXSL10") != fontKey("LMRomanSlant10-Bold") {
		t.Errorf("slanted bold: %q vs %q", fontKey("CMBXSL10"), fontKey("LMRomanSlant10-Bold"))
	}
	if fontKey("LMRomanSlant10-Bold") == fontKey("LMRomanSlant10-Regular") {
		t.Errorf("a bold slanted face must differ from the regular one")
	}
	if fontKey("CMMIB10") != fontKey("LMMathItalic10-Bold") {
		t.Errorf("bold math italic: %q vs %q", fontKey("CMMIB10"), fontKey("LMMathItalic10-Bold"))
	}
	if fontKey("ABCDEF+Times-Roman") != fontKey("Times-Roman") {
		t.Errorf("a subset tag must not make a different face")
	}

	// End to end: the whole body in CMR10 against LMRoman10-Regular agrees.
	got := cloneDoc(subDoc())
	for i := range got {
		got[i].font = "LMRoman10-Regular"
	}
	if s := subsOf(got, nil, nil); !near(s.style, 1) {
		t.Errorf("style = %v for CMR10 vs LMRoman10-Regular, want 1", s.style)
	}
	// The design size in the face name is not a size difference: LMRoman12 at 10pt
	// is the same run as CMR10 at 10pt.
	for i := range got {
		got[i].font = "LMRoman12-Regular"
	}
	if s := subsOf(got, nil, nil); !near(s.style, 1) {
		t.Errorf("style = %v for CMR10 vs LMRoman12-Regular at the same size, want 1", s.style)
	}
}

// TestReportNotMeasured: n/a is printed, with the evidence counts; the means
// leave it out and say over how many papers they were taken; read errors and the
// reference engine are named.
func TestReportNotMeasured(t *testing.T) {
	nan := math.NaN()
	rowA := layoutResult{id: "2601.00001", status: statusOK, refEngine: "pdflatex",
		readErrs: []string{"gotex: page 2: its content stream did not decode"},
		score: layoutScore{sub: subScores{content: 0.9, geometry: 0.8, placement: 0.7, graphics: nan, style: nan,
			bodyPairs: 40, floatPairs: 3, stylePairs: 0, refGfx: 2, gotGfx: 0, refCaps: 1, gotCaps: 1}}}
	rowB := layoutResult{id: "2601.00002", status: statusOK, refEngine: "pdflatex",
		score: layoutScore{sub: subScores{content: 0.7, geometry: 0.6, placement: 0.5, graphics: 0.5, style: 0.25,
			bodyPairs: 30, stylePairs: 30, refGfx: 2, gotGfx: 2}}}
	var sb bytes.Buffer
	reportSubscores([]layoutResult{rowA, rowB}, &sb)
	out := sb.String()
	for _, want := range []string{
		"reference: pdflatex",
		"n/a",
		"body 40 float 3 style 0 gfx 2/0 caps 1/1",
		"read error 2601.00001: gotex: page 2",
		"measured",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
	// style: only rowB is measured, so the mean is 0.250, not (0+0.25)/2 or
	// (1+0.25)/2; graphics likewise 0.500.
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "mean ") {
			if !strings.Contains(line, "0.250") || !strings.Contains(line, "0.500") {
				t.Errorf("mean line %q must average only the measured papers", line)
			}
			if !strings.Contains(line, "0.800") { // content (0.9+0.7)/2
				t.Errorf("mean line %q lacks the content mean 0.800", line)
			}
		}
	}
	// rowA's dominant must not be one of its n/a categories.
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "2601.00001") && !strings.Contains(line, "placement") {
			t.Errorf("row %q: dominant should be placement (the lowest measured)", line)
		}
	}
}

// TestCellNotMeasured: a NaN is never printed as a number.
func TestCellNotMeasured(t *testing.T) {
	s := subScores{content: 0.5, geometry: math.NaN()}
	if got := cell(s, "geometry"); got != "n/a" {
		t.Errorf("cell(geometry) = %q, want n/a", got)
	}
	if got := cell(s, "content"); got != "0.500" {
		t.Errorf("cell(content) = %q, want 0.500", got)
	}
}

// TestReportMeanNA: a category measured on no paper prints n/a as its mean.
func TestReportMeanNA(t *testing.T) {
	nan := math.NaN()
	row := layoutResult{id: "p", status: statusOK,
		score: layoutScore{sub: subScores{content: 1, geometry: 1, placement: nan, graphics: nan, style: nan}}}
	var sb bytes.Buffer
	reportSubscores([]layoutResult{row}, &sb)
	for _, line := range strings.Split(sb.String(), "\n") {
		if strings.HasPrefix(line, "mean ") && strings.Count(line, "n/a") != 3 {
			t.Errorf("mean line %q, want three n/a", line)
		}
	}
}

// TestRefPDFNeedsOnePaper: one PDF cannot be the reference of several papers.
func TestRefPDFNeedsOnePaper(t *testing.T) {
	root := t.TempDir()
	var list strings.Builder
	for _, d := range []string{"a", "b"} {
		dir := filepath.Join(root, d)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		list.WriteString(filepath.Join(dir, "main.tex") + "\n")
	}
	lf := filepath.Join(root, "list.txt")
	if err := os.WriteFile(lf, []byte(list.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(root, "nope")
	var out, errb bytes.Buffer
	code := run([]string{"-layout", "-list", lf, "-n", "2", "-ref-pdf", "r.pdf", "-gotex", missing}, &out, &errb)
	if code != 2 || !strings.Contains(errb.String(), "-ref-pdf needs exactly one paper") {
		t.Fatalf("code %d, stderr %q: want 2 and the refusal", code, errb.String())
	}
	// One paper sampled: the flag is accepted (the run then stops on the missing
	// -gotex binary, which is a different error).
	out.Reset()
	errb.Reset()
	code = run([]string{"-layout", "-list", lf, "-n", "1", "-ref-pdf", "r.pdf", "-gotex", missing}, &out, &errb)
	if code != 1 || strings.Contains(errb.String(), "-ref-pdf needs") {
		t.Fatalf("code %d, stderr %q: want 1 and no -ref-pdf refusal for -n 1", code, errb.String())
	}
}

// TestKeepRefOnlyPdflatex: a tectonic fallback must never be stored in -ref-dir,
// where a later run would read it back as a pdflatex reference.
func TestKeepRefOnlyPdflatex(t *testing.T) {
	made := func(string, string) error { return nil }
	dir := t.TempDir()
	out := filepath.Join(t.TempDir(), "ref.pdf")
	inner := func(_, o string) error { return os.WriteFile(o, []byte("%PDF"), 0o644) }

	tect := layoutPipeline{refName: "tectonic", compileRef: inner}
	if err := keepRef(tect, dir, "p1")("t.tex", out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "p1.pdf")); err == nil {
		t.Errorf("a tectonic reference was stored as a pdflatex one")
	}
	pdfl := layoutPipeline{refName: "pdflatex", compileRef: inner}
	if err := keepRef(pdfl, dir, "p2")("t.tex", out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "p2.pdf")); err != nil {
		t.Errorf("a pdflatex reference must be stored: %v", err)
	}
	_ = made
}

// TestRefEngineFor: the report names what the numbers are against.
func TestRefEngineFor(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "p.pdf"), []byte("%PDF"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := layoutPipeline{refName: "tectonic", refFor: refLookup("", dir)}
	if got := p.refEngineFor("p"); got != "precomputed PDF" {
		t.Errorf("with a precomputed PDF: %q", got)
	}
	if got := p.refEngineFor("absent"); got != "tectonic" {
		t.Errorf("without one: %q, want tectonic", got)
	}
	if got := (layoutPipeline{}).refEngineFor("x"); got != "unspecified" {
		t.Errorf("no name: %q", got)
	}
}
