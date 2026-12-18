// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"fmt"
	"math"
	"reflect"
	"testing"

	"github.com/go-tex/engine/cmd/internal/pdfruns"
)

// subDoc builds a 100-word body of unique words, ten per line, set in one font,
// with a heading at index 20. It is the neutral reference every test perturbs.
func subDoc() []normWord {
	ws := make([]normWord, 100)
	for i := range ws {
		ws[i] = normWord{
			text:      fmt.Sprintf("w%d", i),
			hpos:      0.1 + 0.07*float64(i%10),
			vpos:      0.01 * float64(i/10) * 2, // 0 .. 0.18, all on page 1
			lineStart: i%10 == 0,
			font:      "CMR10",
			size:      10,
		}
	}
	ws[20].text = "Intro"
	ws[20].heading = true
	ws[20].size = 14
	return ws
}

func cloneDoc(ws []normWord) []normWord { return append([]normWord(nil), ws...) }

// subsOf scores got against subDoc and returns the subscores.
func subsOf(got []normWord, refG, gotG []graphic) subScores {
	ref := subDoc()
	return scoreLayoutFull(ref, got, 1, 1, refG, gotG).sub
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestSubscoresIdentical(t *testing.T) {
	s := subsOf(subDoc(), nil, nil)
	// subDoc has no caption, no float and no graphic: placement and graphics have
	// nothing to measure and are n/a, not a perfect 1.
	for _, c := range []string{"content", "geometry", "style"} {
		if !near(s.value(c), 1) {
			t.Errorf("%s = %v, want 1 for identical documents", c, s.value(c))
		}
	}
	for _, c := range []string{"placement", "graphics"} {
		if s.measured(c) {
			t.Errorf("%s = %v, want n/a (no evidence)", c, s.value(c))
		}
	}
	if len(s.first) != 0 {
		t.Errorf("first = %v, want no divergence", s.first)
	}
}

// onlyMoved asserts that exactly the named category dropped below 1 (a category
// that was not measured did not move either).
func onlyMoved(t *testing.T, s subScores, cat string) {
	t.Helper()
	if !s.measured(cat) {
		t.Errorf("%s was not measured, want a value below 1", cat)
	}
	for _, c := range categories {
		if !s.measured(c) {
			continue
		}
		v := s.value(c)
		if c == cat && v >= 1-1e-9 {
			t.Errorf("%s = %v, want < 1", c, v)
		}
		if c != cat && !near(v, 1) {
			t.Errorf("%s = %v, want 1 (only %s should move)", c, v, cat)
		}
	}
	if s.dominant() != cat {
		t.Errorf("dominant = %s, want %s", s.dominant(), cat)
	}
}

func TestSubscoreContentOnly(t *testing.T) {
	got := subDoc()
	got = append(got[:35], got[36:]...) // gotex lacks one mid-line word
	s := subsOf(got, nil, nil)
	onlyMoved(t, s, "content")
	if s.first["content"] != `"Intro" p1` {
		t.Errorf("first content = %q", s.first["content"])
	}
}

func TestSubscoreGeometryOnly(t *testing.T) {
	got := cloneDoc(subDoc())
	for i := 60; i < 100; i++ {
		got[i].vpos += 0.06 // lower half set lower, lines unchanged
	}
	s := subsOf(got, nil, nil)
	onlyMoved(t, s, "geometry")
	// A line break moved is geometry too.
	got = cloneDoc(subDoc())
	got[45].lineStart = true
	onlyMoved(t, subsOf(got, nil, nil), "geometry")
}

func TestSubscorePlacementOnly(t *testing.T) {
	mk := func(vpos float64) []normWord {
		ws := subDoc()
		for i, w := range []string{"Figure", "1:", "a", "caption"} {
			ws = append(ws, normWord{text: w, hpos: 0.2 + 0.1*float64(i), vpos: vpos,
				lineStart: i == 0, font: "CMR10", size: 10, float: true, capStart: i == 0})
		}
		return ws
	}
	ref := mk(0.5)
	got := mk(0.8) // the float lands elsewhere; the body is untouched
	s := scoreLayoutFull(ref, got, 1, 1, nil, nil).sub
	onlyMoved(t, s, "placement")

	// A caption present on one side only is a placement loss as well.
	s = scoreLayoutFull(ref, subDoc(), 1, 1, nil, nil).sub
	if s.placement >= 1 || s.first["placement"] != "caption count" {
		t.Errorf("missing caption: placement=%v first=%q", s.placement, s.first["placement"])
	}
}

func TestSubscoreGraphicsOnly(t *testing.T) {
	a := graphic{page: 0, x0: 100, y0: 100, x1: 300, y1: 250}
	small := graphic{page: 0, x0: 100, y0: 100, x1: 200, y1: 180}
	// Same count, wrong size.
	s := subsOf(subDoc(), []graphic{a}, []graphic{small})
	onlyMoved(t, s, "graphics")
	if s.first["graphics"] != "page 1" {
		t.Errorf("first graphics = %q", s.first["graphics"])
	}
	// A graphic missing on one side: Dice 2*1/(1+2).
	s = subsOf(subDoc(), []graphic{a, a}, []graphic{a})
	if !near(s.graphics, 2.0/3) {
		t.Errorf("graphics = %v, want 2/3", s.graphics)
	}
	// The same graphic moved but not resized is placement, not graphics.
	moved := graphic{page: 0, x0: 120, y0: 400, x1: 320, y1: 550}
	if s := subsOf(subDoc(), []graphic{a}, []graphic{moved}); !near(s.graphics, 1) {
		t.Errorf("a moved graphic scored %v, want 1", s.graphics)
	}
}

func TestSubscoreStyleOnly(t *testing.T) {
	got := cloneDoc(subDoc())
	for i := 30; i < 40; i++ {
		got[i].font = "LMMono10-Regular" // a different family, not just another name
	}
	s := subsOf(got, nil, nil)
	onlyMoved(t, s, "style")
	if !near(s.style, 0.9) {
		t.Errorf("style = %v, want 0.9", s.style)
	}
	got = cloneDoc(subDoc())
	for i := 50; i < 55; i++ {
		got[i].size = 11 // 10% off, beyond the 2% tolerance
	}
	got[60].size = 10.1 // 1% off, within it
	if s := subsOf(got, nil, nil); !near(s.style, 0.95) {
		t.Errorf("style = %v, want 0.95", s.style)
	}
}

// TestSubscoreReanchoring: a drift that starts just before a heading is charged
// only until that heading, not on every later word; a drift that starts after the
// heading is reported against it.
func TestSubscoreReanchoring(t *testing.T) {
	shifted := func(from int) []normWord {
		got := cloneDoc(subDoc())
		for i := from; i < 100; i++ {
			got[i].vpos += 0.05
		}
		return got
	}
	anchored := subsOf(shifted(18), nil, nil)

	// Same drift, no anchor in the document: every shifted word is charged.
	noAnchor := func() subScores {
		ref, got := subDoc(), shifted(18)
		ref[20].heading = false
		return scoreLayoutFull(ref, got, 1, 1, nil, nil).sub
	}()
	if !(anchored.geometry > noAnchor.geometry) {
		t.Errorf("anchored geometry %v should beat unanchored %v", anchored.geometry, noAnchor.geometry)
	}
	if anchored.first["geometry"] != "start" {
		t.Errorf("first geometry = %q, want start", anchored.first["geometry"])
	}
	late := subsOf(shifted(25), nil, nil)
	if late.first["geometry"] != `"Intro" p1` {
		t.Errorf("first geometry = %q, want the Intro heading", late.first["geometry"])
	}
}

// TestScoreLayoutFullKeepsCombined: the subscores are additive; the combined
// fields must be exactly what scoreLayout reports.
func TestScoreLayoutFullKeepsCombined(t *testing.T) {
	ref, got := subDoc(), cloneDoc(subDoc())
	for i := 40; i < 70; i++ {
		got[i].vpos += 0.03
		got[i].hpos += 0.02
	}
	got = append(got[:10], got[12:]...)
	a := scoreLayout(ref, got, 1, 1)
	b := scoreLayoutFull(ref, got, 1, 1, nil, nil)
	b.sub = subScores{}
	a.sub = subScores{}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("combined score changed:\n scoreLayout     %+v\n scoreLayoutFull %+v", a, b)
	}
}

func TestAnnotate(t *testing.T) {
	// A page 800 pt high; pdftotext y runs down, PDF user space y runs up.
	mk := func(text string, x, yTop float64, ls bool) wordBox {
		return wordBox{text: text, page: 0, xMin: x, xMax: x + 30, yMin: yTop, yMax: yTop + 10, lineStart: ls}
	}
	pl := pdfLayout{pages: []pageDim{{w: 600, h: 800}}}
	pl.words = []wordBox{
		mk("Intro", 72, 100, true),   // heading, set large
		mk("Body", 72, 130, true),    // body
		mk("text", 110, 130, false),  // body
		mk("Figure", 72, 300, true),  // caption start
		mk("1:", 110, 300, false),    // caption
		mk("a", 140, 300, false),     // caption
		mk("cont", 72, 312, true),    // caption, second line
		mk("After", 72, 400, true),   // body: gap too large
		mk("pic", 300, 500, false),   // inside the graphic box
		mk("Table", 72, 600, true),   // not a caption: no number
		mk("shows", 110, 600, false), // body
	}
	runs := []pdfruns.Run{
		{X: 72, Y: 800 - 108, W: 30, Font: "CMBX12", Size: 14},
		{X: 72, Y: 800 - 138, W: 30, Font: "CMR10", Size: 10},
		{X: 110, Y: 800 - 138, W: 30, Font: "CMR10", Size: 10},
		{X: 72, Y: 800 - 308, W: 30, Font: "CMR10", Size: 10},
		{X: 110, Y: 800 - 308, W: 30, Font: "CMR10", Size: 10},
		{X: 140, Y: 800 - 308, W: 30, Font: "CMR10", Size: 10},
		{X: 72, Y: 800 - 320, W: 30, Font: "CMR10", Size: 10},
		{X: 72, Y: 800 - 408, W: 30, Font: "CMR10", Size: 10},
		{X: 300, Y: 800 - 508, W: 30, Font: "CMR10", Size: 10},
		{X: 72, Y: 800 - 608, W: 30, Font: "CMR10", Size: 10},
		{X: 110, Y: 800 - 608, W: 30, Font: "CMR10", Size: 10},
	}
	gfx := []pdfruns.Graphic{{X0: 250, Y0: 800 - 520, X1: 400, Y1: 800 - 480, Kind: "Image"}}
	annotate(&pl, [][]pdfruns.Run{runs}, [][]pdfruns.Graphic{gfx})

	want := []struct {
		float, cap, head bool
	}{
		{false, false, true},
		{false, false, false},
		{false, false, false},
		{true, true, false},
		{true, false, false},
		{true, false, false},
		{true, false, false},
		{false, false, false},
		{true, false, false},
		{false, false, false},
		{false, false, false},
	}
	for i, w := range pl.words {
		g := want[i]
		if w.float != g.float || w.capStart != g.cap || w.heading != g.head {
			t.Errorf("word %d %q: float=%v cap=%v heading=%v, want %+v", i, w.text, w.float, w.capStart, w.heading, g)
		}
	}
	if pl.words[0].font != "CMBX12" || pl.words[0].size != 14 {
		t.Errorf("font of Intro = %q %v", pl.words[0].font, pl.words[0].size)
	}
	if len(pl.graphics) != 1 || pl.graphics[0].y0 != 480 || pl.graphics[0].y1 != 520 {
		t.Errorf("graphics = %+v, want y flipped to 480..520", pl.graphics)
	}
}
