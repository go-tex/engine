package engine

import (
	"math"
	"testing"
)

// \DeclareMathSizes triples as LaTeX applies them, read from tectonic 0.17.0
// (\f@size/\sf@size/\ssf@size probe): the math script sizes are those of the text size,
// not 70% and 50% of it, and the 11pt text size is 10.95.
func TestMathScriptSizesOfFollowTheDeclaredTriples(t *testing.T) {
	for _, tc := range []struct{ text, script, scriptscript float64 }{
		{10, 7, 5},
		{10.95, 8, 6},
		{12, 8, 6},
		{14.4, 10, 7},
		{13, 9.1, 6.5}, // undeclared: .7 and .5 (latex.ltx:7782-7790)
	} {
		s, ss := mathScriptSizesOf(tc.text)
		if math.Abs(s-tc.script) > 1e-9 || math.Abs(ss-tc.scriptscript) > 1e-9 {
			t.Errorf("%gpt: got %g/%g, want %g/%g", tc.text, s, ss, tc.script, tc.scriptscript)
		}
	}
}
