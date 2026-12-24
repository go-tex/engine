package engine

import (
	"strings"
	"testing"
)

// multicol.sty:149-156: more than 20 columns is an error, after which 20 are
// used. The column count sizes allocations, so it is bounded.
func TestMulticolsColumnCountIsLimited(t *testing.T) {
	const src = `\documentclass{article}\usepackage{multicol}
\newcommand\PR[1]{\typeout{PROBE #1 hs=\the\hsize;}}
\begin{document}
\begin{multicols}{1000000}\PR{mc}\end{multicols}
\end{document}`
	for _, lenient := range []bool{false, true} {
		e := New()
		if err := e.LoadLaTeX(); err != nil {
			t.Fatal(err)
		}
		e.lenient = lenient
		out, err := e.Run(src)
		if !lenient {
			if err == nil || !strings.Contains(err.Error(), "Too many columns") {
				t.Errorf("strict: err = %v, want Too many columns", err)
			}
			continue
		}
		// (345pt - 19*10pt) / 20
		if err != nil || !strings.Contains(out, "PROBE mc hs=7.75pt;") {
			t.Errorf("lenient: err = %v, out = %q, want 20 columns", err, out)
		}
	}
}
