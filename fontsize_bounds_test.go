package engine

import (
	"math"
	"testing"
)

// tex.web §1259: s<=0 or s>=2048pt is "Improper `at' size", replaced by 10pt. NaN
// and -Inf are not sizes either. Reverting boundFontPt to the upper bound alone
// leaves 0 and the negatives as faces.
func TestBoundFontPtLowerHalf(t *testing.T) {
	for _, pt := range []float64{0, math.Copysign(0, -1), -1, -0.5, -2048, math.Inf(-1), math.NaN(), 2048, math.Inf(1)} {
		if got := boundFontPt(pt); got != 10 {
			t.Errorf("boundFontPt(%g) = %g, want 10", pt, got)
		}
	}
	for _, pt := range []float64{0.001, 1, 10.95, 2047.99} {
		if got := boundFontPt(pt); got != pt {
			t.Errorf("boundFontPt(%g) = %g, want it kept", pt, got)
		}
	}
	for _, pt := range []float64{0, -3, math.Inf(-1)} {
		e := engineAtPt(t, pt)
		if got := e.curFont.sizePt(); got != 10 {
			t.Errorf("a %gpt font: sizePt = %g, want 10", pt, got)
		}
	}
}

// tex.web §1258: `scaled n' needs 1<=n<=32768; otherwise "Illegal magnification
// has been changed to 1000", so the font is at its design size (10pt here).
// Reverting to the bare 10*n/1000 gives 400pt for 40000.
func TestScaledFontRange(t *testing.T) {
	cases := []struct {
		n    int
		want float64
	}{
		{1, 0.01}, {500, 5}, {1000, 10}, {1200, 12}, {32768, 327.68},
		{32769, 10}, {40000, 10}, {0, 10}, {-1, 10}, {-1000, 10},
	}
	for _, c := range cases {
		if got := scaledFontPt(c.n); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("scaled %d = %gpt, want %g", c.n, got, c.want)
		}
	}
}
