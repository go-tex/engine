package engine

import (
	"strings"
	"testing"

	texmath "github.com/go-tex/math"
)

// makeMath must hand e.mathSizes() to the renderer (math.go:283-290). At a 10.95pt
// body the declared triple is 10.95/8/6, which sets a nested superscript differently
// from other sizes, so dropping the argument (a zero Sizes, or the plain Render call)
// changes the drawing. Reverting the call to pass texmath.Sizes{} fails this test.
func TestMakeMathPassesMathSizes(t *testing.T) {
	e := engineAtPt(t, 10.95)
	const src = `x^{y^z}+\frac{a}{b}`
	got := e.makeMath(src, false)
	if got.svg == "" {
		t.Fatal("makeMath rendered nothing")
	}
	r := e.mathRenderer()
	render := func(s texmath.Sizes) (string, texmath.Metrics) {
		svg, m, err := r.RenderSVGMetricsSizes(src, s)
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(svg, "currentColor", "black"), m
	}
	wantSVG, wantM := render(e.mathSizes())
	if got.svg != wantSVG || got.width != ptToSP(wantM.Width) {
		t.Errorf("makeMath did not render at e.mathSizes() (%+v)", e.mathSizes())
	}
	// Control: other sizes must draw differently, or the test cannot see a drop.
	otherSVG, _ := render(texmath.Sizes{Text: 10.95, Script: 7.665, ScriptScript: 5.475})
	if otherSVG == wantSVG {
		t.Error("control: sizes 10.95/8/6 and 10.95/7.665/5.475 draw alike; the test cannot see dropped sizes")
	}
}
