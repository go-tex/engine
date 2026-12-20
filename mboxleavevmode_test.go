// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// skipX marks an x offset a case does not assert.
const skipX = -999.0

// svgWord is one <tspan> of an SVG page: a word, with its origin.
type svgWord struct {
	text string
	x, y float64
}

// svgWords reads the words of an SVG page in document order.
func svgWords(t *testing.T, svg string) []svgWord {
	t.Helper()
	re := regexp.MustCompile(`<tspan([^>]*)>([^<]*)</tspan>`)
	num := func(attrs, name string) float64 {
		m := regexp.MustCompile(`\s` + name + `="([-0-9.]+)"`).FindStringSubmatch(attrs)
		if m == nil {
			t.Fatalf("tspan %q has no %s", attrs, name)
		}
		v, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	var out []svgWord
	for _, m := range re.FindAllStringSubmatch(svg, -1) {
		out = append(out, svgWord{text: m[2], x: num(m[1], "x"), y: num(m[1], "y")})
	}
	return out
}

// \mbox, \makebox, \fbox and \framebox open with \leavevmode (latex.ltx:14457,
// 14453, 14558 and, through \fbox or \@iframebox, 14572), so one met in vertical
// mode starts an INDENTED paragraph (tex.web:21104-21109) and the text after it
// stays on its line. Without it the box was contributed to the vertical list on
// its own line, in the margin, and "text" started the next line.
//
// pdflatex (TeX Live, article, 10pt), "<box> text after" opening the document;
// the margin is 133.77pt and \parindent 14.94pt, so x=148.712 is the indent:
//
//	\mbox{AA}           AA 148.712  text 166.973  one line
//	\makebox[20pt]{BB}  BB 151.618  text 171.958
//	\fbox{CC}           CC 152.100  text 173.198
//	\framebox[20pt]{DD} DD 151.065  text 171.958
//	\framebox(20,10){EE}  EE 151.895 text 171.958 (one line, text 1.58pt lower)
//	\makebox(20,10){FF}   FF 152.172 text 171.958 (one line, text 1.58pt lower)
//
// Asserted as the offset of the first glyph from the plain paragraph's first
// glyph (the indent), and of "text" from it, so the test does not depend on the
// page's absolute origin.
func TestBoxCommandsOpeningAParagraphStayOnItsLine(t *testing.T) {
	page := func(body string) []svgWord {
		t.Helper()
		src := `\documentclass{article}\pagestyle{empty}\begin{document}` + body + `\end{document}`
		pages, err := CompileToSVGPages([]byte(src), Options{})
		if err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		if len(pages) != 1 {
			t.Fatalf("%s: %d pages, want 1", body, len(pages))
		}
		return svgWords(t, pages[0])
	}
	plain := page(`Word text after`)
	if len(plain) == 0 {
		t.Fatal("plain paragraph: no words")
	}
	indentX := plain[0].x // margin + \parindent: where pdflatex puts AA
	for _, c := range []struct {
		body       string
		first      string
		dFirst     float64 // first word's x from the indent, pdflatex
		dText      float64 // "text"'s x from the indent, pdflatex
		sameBaseln bool
	}{
		{`\mbox{AA} text after`, "AA", 0, 18.261, true},
		{`\makebox[20pt]{BB} text after`, "BB", 2.906, 23.246, true},
		{`\fbox{CC} text after`, "CC", 3.388, 24.486, true},
		// \framebox[20pt] is 6.9pt too wide in the engine (it adds \fboxsep outside
		// the 20pt, latex.ltx:14575 puts it inside): a width defect that predates
		// this change and is not asserted here, only the line.
		{`\framebox[20pt]{DD} text after`, "DD", skipX, skipX, true},
		// The picture frame's text is 0.9pt right of pdflatex's: also pre-existing.
		{`\framebox(20,10){EE} text after`, "EE", 3.183, skipX, false},
		{`\makebox(20,10){FF} text after`, "FF", 3.460, 23.246, false},
	} {
		got := page(c.body)
		if len(got) != 3 || got[0].text != c.first || got[1].text != "text" {
			t.Errorf("%s: words %v, want %s text after", c.body, got, c.first)
			continue
		}
		// 0.6pt: the engine's glyph origin is not pdftotext's xMin (side bearings).
		if d := got[0].x - indentX; c.dFirst != skipX && math.Abs(d-c.dFirst) > 0.6 {
			t.Errorf("%s: %s at %+.3f from the indent, pdflatex %+.3f", c.body, c.first, d, c.dFirst)
		}
		if d := got[1].x - indentX; c.dText != skipX && math.Abs(d-c.dText) > 0.6 {
			t.Errorf("%s: text at %+.3f from the indent, pdflatex %+.3f (a line of its own is at -14.94)", c.body, d, c.dText)
		}
		if c.sameBaseln && got[0].y != got[1].y {
			t.Errorf("%s: %s on y=%v and text on y=%v, pdflatex sets one line", c.body, c.first, got[0].y, got[1].y)
		}
		if got[1].y != got[2].y {
			t.Errorf("%s: text on y=%v and after on y=%v", c.body, got[1].y, got[2].y)
		}
	}
}

// The same after a blank line, a heading and a display, where the previous
// paragraph or the heading is above: pdflatex puts the box on the first line of a
// new paragraph each time, and a box with \noindent stays flush.
func TestMboxOpeningAParagraphAfterOtherMaterial(t *testing.T) {
	for _, c := range []struct{ name, body string }{
		{"after a blank line", "Before.\n\n\\mbox{AA} text"},
		{"after a heading", "\\section{Head}\n\\mbox{AA} text"},
		{"after a display", "Before $$x$$\n\\mbox{AA} text"},
		{"with \\parskip", "\\setlength{\\parskip}{3pt}Before.\n\n\\mbox{AA} text"},
	} {
		src := `\documentclass{article}\pagestyle{empty}\begin{document}` + c.body + `\end{document}`
		pages, err := CompileToSVGPages([]byte(src), Options{})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		var aa, text *svgWord
		ws := svgWords(t, pages[0])
		for i := range ws {
			switch ws[i].text {
			case "AA":
				aa = &ws[i]
			case "text":
				text = &ws[i]
			}
		}
		if aa == nil || text == nil {
			t.Errorf("%s: words %v", c.name, ws)
			continue
		}
		if aa.y != text.y {
			t.Errorf("%s: AA on y=%v, text on y=%v: the box has a line of its own", c.name, aa.y, text.y)
		}
		if text.x < aa.x {
			t.Errorf("%s: text at x=%v is left of AA at x=%v", c.name, text.x, aa.x)
		}
	}
}

// A macro that wraps \mbox in a formula flattens to \leavevmode\hbox{…} now that
// \mbox opens with \leavevmode; pdflatex draws "ab" and no command name (maths mode
// ignores \leavevmode, tex.web §1090 acts in vertical mode only). Paper 2512.20396
// printed "\leavevmode" as text.
func TestLeavevmodeFromMboxIsNotPrintedInMaths(t *testing.T) {
	for _, body := range []string{
		`\newcommand{\foo}[1]{\mbox{#1}}$x\foo{ab}$`,
		`\newcommand{\foo}[1]{\mbox{#1}}\[\foo{ab}\]`,
	} {
		src := `\documentclass{article}\pagestyle{empty}\begin{document}` + body + `\end{document}`
		pages, err := CompileToSVGPages([]byte(src), Options{})
		if err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		for _, w := range svgWords(t, pages[0]) {
			if strings.Contains(w.text, "leavevmode") {
				t.Errorf("%s: page text %q names \\leavevmode", body, w.text)
			}
		}
	}
}

// \noindent before the box keeps it flush: \leavevmode is a no-op once the
// paragraph has begun.
func TestMboxAfterNoindentIsFlush(t *testing.T) {
	src := `\documentclass{article}\pagestyle{empty}\begin{document}\noindent\mbox{AA} text\end{document}`
	pages, err := CompileToSVGPages([]byte(src), Options{})
	if err != nil {
		t.Fatal(err)
	}
	ws := svgWords(t, pages[0])
	if len(ws) != 2 || ws[0].y != ws[1].y || math.Abs(ws[0].x-133.77) > 0.6 {
		t.Errorf("words %v, want AA flush at 133.77 and text on its line", ws)
	}
}

// \mbox{a\par b} is \mbox{ab} in pdflatex: the \par does nothing in restricted
// horizontal mode. pdflatex (article, 10pt) gives \wd = 10.55559pt (a 5.00002 +
// b 5.55557). The engine's glyph widths are rounded to 0.01pt (it measures
// 10.56pt, 0.0044pt more), so the bound is 0.01pt: a \par that added anything
// (a space is 3.33pt) fails. TestParInRestrictedHorizontalMode compares the engine with itself
// under a mock font, so this is the absolute check, under the real fonts.
func TestMboxWithParHasPdflatexWidth(t *testing.T) {
	src := `\documentclass{article}\pagestyle{empty}\begin{document}` +
		`\setbox0\hbox{\mbox{a\par b}}\noindent[\ifdim\dimexpr\wd0-10.55559pt\relax<0.01pt\ifdim\dimexpr10.55559pt-\wd0\relax<0.01pt OK\else BAD\fi\else BAD\fi]\end{document}`
	pages, err := CompileToSVGPages([]byte(src), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 {
		t.Fatalf("%d pages, want 1", len(pages))
	}
	var got []string
	for _, w := range svgWords(t, pages[0]) {
		got = append(got, w.text)
	}
	if joined := strings.Join(got, ""); joined != "[OK]" {
		t.Errorf("\\wd of \\mbox{a\\par b} is not 10.55559pt (pdflatex) to within 0.01pt: %q", joined)
	}
}
