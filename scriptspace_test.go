package engine

import (
	"regexp"
	"strconv"
	"testing"
)

// \scriptspace is a dimen parameter (tex.web §247) and go-tex/math adds it after
// every script box (§756-§759). The engine used to leave the renderer at its 0.5pt
// default whatever the document set.
func TestScriptspaceReachesMath(t *testing.T) {
	out := runMsg(t, `\message{S\the\scriptspace}\setbox0\hbox{$y_k$}\message{A\the\wd0}`+
		`\scriptspace=0pt \setbox0\hbox{$y_k$}\message{B\the\wd0}`+
		`\scriptspace=2pt \setbox0\hbox{$y_k$}\message{C\the\wd0}`+
		`{\scriptspace=0pt \setbox0\hbox{$y_k$}\message{D\the\wd0}}\setbox0\hbox{$y_k$}\message{E\the\wd0}`)
	m := regexp.MustCompile(`S(-?[0-9.]+)pt ?A(-?[0-9.]+)pt ?B(-?[0-9.]+)pt ?C(-?[0-9.]+)pt ?D(-?[0-9.]+)pt ?E(-?[0-9.]+)pt`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no widths in %q", out)
	}
	v := make([]float64, 6)
	for i := range v {
		v[i], _ = strconv.ParseFloat(m[1+i], 64)
	}
	near := func(a, b float64) bool { return a-b < 0.01 && b-a < 0.01 }
	if !near(v[0], 0.5) {
		t.Errorf("default \\scriptspace reads %.3fpt, want 0.5pt", v[0])
	}
	if !near(v[1]-v[2], 0.5) {
		t.Errorf("\\scriptspace=0pt is %.3fpt narrower than the default, want 0.5pt", v[1]-v[2])
	}
	if !near(v[3]-v[1], 1.5) {
		t.Errorf("\\scriptspace=2pt is %.3fpt wider than the default, want 1.5pt", v[3]-v[1])
	}
	if !near(v[4], v[2]) || !near(v[5], v[3]) {
		t.Errorf("grouping not honoured: D=%.3f (want %.3f) E=%.3f (want %.3f)", v[4], v[2], v[5], v[3])
	}
}
