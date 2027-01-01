package engine

import (
	"regexp"
	"strconv"
	"testing"
)

// The space TeX puts between two atoms depends on their classes (TeXbook,
// chapter 18, p. 170). Each formula is measured against the same one with a part
// braced, which makes that part an ordinary atom, so the difference is the space
// its class adds. In mu, 18 to the 10pt quad:
//
//   - a binary operator with nothing to apply to on its right is ordinary
//     (Appendix G, rules 5 and 6), so $a+)$ has no more space than $a{+})$;
//   - \cdots is an inner atom: a thin space, 3mu, on each side of it;
//   - amsmath's \overset keeps the class of a relation: a thick space, 5mu, on
//     each side.
//
// pdfTeX with amsmath finds the same four differences: 0, 0, 3.333 and 5.555pt.
func TestMathSpacingFollowsTheClassOfTheAtom(t *testing.T) {
	const mu = 10.0 / 18
	for _, c := range []struct {
		formula, braced string
		mu              float64
	}{
		{`a+)`, `a{+})`, 0},
		{`b=a+`, `b=a{+}`, 0},
		{`a\cdots b`, `a{\cdots}b`, 6},
		{`a\overset{x}{=}b`, `a{\overset{x}{=}}b`, 10},
	} {
		out := runMsg(t, `\setbox0\hbox{$`+c.formula+`$}\message{A\the\wd0}`+
			`\setbox0\hbox{$`+c.braced+`$}\message{B\the\wd0}`)
		m := regexp.MustCompile(`A([0-9.]+)pt ?B([0-9.]+)pt`).FindStringSubmatch(out)
		if m == nil {
			t.Fatalf("%s: no widths in %q", c.formula, out)
		}
		full, _ := strconv.ParseFloat(m[1], 64)
		ord, _ := strconv.ParseFloat(m[2], 64)
		if d := full - ord - c.mu*mu; d > 0.01 || d < -0.01 {
			t.Errorf("%s is %.3fpt wider than %s, want %g mu (%.3fpt)", c.formula, full-ord, c.braced, c.mu, c.mu*mu)
		}
	}
}
