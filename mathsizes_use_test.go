package engine

import (
	"math"
	"testing"

	texmath "github.com/go-tex/math"
)

func engineAtPt(t *testing.T, pt float64) *Engine {
	t.Helper()
	f, err := NewOpenTypeFont(texmath.DefaultFont(), pt)
	if err != nil {
		t.Fatal(err)
	}
	e := &Engine{}
	e.SetFont(f)
	return e
}

// makeMath hands e.mathSizes() to the renderer, and \quad-shifted alignments read
// e.mathQuadSP(): at an 11pt class (10.95pt body) they must see the unrounded text
// size and the declared 8pt/6pt script sizes, not 11 and .7/.5 of it (7.665/5.475).
// Reverting mathTextPt to rounding or the script sizes to the ratios fails this.
func TestMathSizesAtElevenPointBody(t *testing.T) {
	e := engineAtPt(t, 10.95)
	got := e.mathSizes()
	if math.Abs(got.Text-10.95) > 1e-9 || math.Abs(got.Script-8) > 1e-9 || math.Abs(got.ScriptScript-6) > 1e-9 {
		t.Errorf("mathSizes at 10.95pt = %g/%g/%g, want 10.95/8/6", got.Text, got.Script, got.ScriptScript)
	}
	// 10.95pt = 717619.2 sp; an 11pt (rounded) size would give 720896.
	if want := 717619; e.mathQuadSP() != want {
		t.Errorf("mathQuadSP at 10.95pt = %d sp, want %d", e.mathQuadSP(), want)
	}
}

// tex.web §1259: an `at' size of 2048pt or more is replaced by 10pt, so the sp
// conversion in mathQuadSP stays inside int32 whatever size a document asks for.
func TestFontSizeIsBounded(t *testing.T) {
	for _, pt := range []float64{2048, 32768, 1e9, math.Inf(1), math.NaN()} {
		e := engineAtPt(t, pt)
		if got := e.mathTextPt(); got != 10 {
			t.Errorf("a %gpt font: mathTextPt = %g, want 10 (tex.web §1259)", pt, got)
		}
		af := e.curFont.(scalableFont).atSize(pt)
		if got := af.sizePt(); got != 10 {
			t.Errorf("atSize(%g).sizePt = %g, want 10", pt, got)
		}
		if q := e.mathQuadSP(); q <= 0 || q > math.MaxInt32 {
			t.Errorf("a %gpt font: mathQuadSP = %d overflows int32", pt, q)
		}
	}
	e := engineAtPt(t, 2047)
	if got := e.mathQuadSP(); got != 2047*unity || got > math.MaxInt32 {
		t.Errorf("2047pt: mathQuadSP = %d, want %d", got, 2047*unity)
	}
	e.setClassBasePt(1e7)
	if e.baseFontPt != 10 {
		t.Errorf("setClassBasePt(1e7): baseFontPt = %g, want 10", e.baseFontPt)
	}
}
