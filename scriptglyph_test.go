package engine

import (
	"regexp"
	"strconv"
	"testing"
)

// A subscript letter is Latin Modern Math's 'ssty' alternate (go-tex/math v0.57.0),
// not the text glyph scaled to 70%. The scaled glyphs were 8.55pt (y_k) and 3.65pt
// (\scriptstyle k); the alternate gives 9.65pt (4.9 + 607 units at 7pt + the 0.5pt
// \scriptspace go-tex/math v0.61.0 adds, tex.web §756-§759) and 4.25pt (no script
// box, so no \scriptspace). tectonic sets 9.82pt and 4.42pt. The remaining 0.17pt is
// not this test's subject: it is Latin Modern Math's k (607 units) against cmmi7's
// (631). So the pin is the library's own measured value, tight enough (0.05pt) that
// the scaled text glyph fails it.
// The width is the one the drawn run has: the math library builds the box and the
// SVG path from the same glyph id.
func TestScriptLettersAreSetInTheirScriptAlternate(t *testing.T) {
	out := runMsg(t, `\setbox0\hbox{$y_k$}\message{A\the\wd0}\setbox0\hbox{$\scriptstyle k$}\message{B\the\wd0}`)
	m := regexp.MustCompile(`A(-?[0-9.]+)pt ?B(-?[0-9.]+)pt`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no widths in %q", out)
	}
	for i, want := range [2]float64{9.649, 4.249} {
		got, _ := strconv.ParseFloat(m[1+i], 64)
		if d := got - want; d > 0.05 || d < -0.05 {
			t.Errorf("width %d is %.3fpt, the ssty alternate's %.3fpt", i, got, want)
		}
	}
}
