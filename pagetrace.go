// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// GOTEX_TRACEPAGES=1 makes the page builder print what \tracingpages=1 makes TeX
// print (tex.web §986 and §1005), in TeX's own format, on stderr:
//
//	%% goal height=643.20255, max depth=4.0
//	% t=10.0 g=643.20255 b=10000 p=0 c=100000#
//
// so `gotex-tracediff` can compare it with a pdflatex log line by line. The numbers
// are printed by printScaled below, which is tex.web §103, not by %g: a trace that
// cannot be compared character for character cannot point at a divergence.
func pageTracing() bool { return os.Getenv("GOTEX_TRACEPAGES") == "1" }

// printScaled is tex.web §103: the shortest decimal that rounds back to the same
// scaled value, so 10pt is "10.0" and 1sp is "0.00002".
func printScaled(s int) string {
	var b strings.Builder
	if s < 0 {
		b.WriteByte('-')
		s = -s
	}
	fmt.Fprintf(&b, "%d.", s/unity)
	s = 10*(s%unity) + 5
	delta := 10
	for {
		if delta > unity {
			s = s + 0x8000 - 50000 // round the last digit
		}
		b.WriteByte(byte('0' + s/unity))
		s = 10 * (s % unity)
		delta *= 10
		if s <= delta {
			break
		}
	}
	return b.String()
}

// printTotals is tex.web §985: page_total followed by the stretch and shrink of
// the page so far, each only when nonzero.
func (p *pageSoFar) printTotals() string {
	s := printScaled(p.total)
	plus := func(v int, unit string) string {
		if v == 0 {
			return ""
		}
		return " plus " + printScaled(v) + unit
	}
	s += plus(p.stretch[0], "")
	s += plus(p.stretch[1], "fil")
	s += plus(p.stretch[2], "fill")
	s += plus(p.stretch[3], "filll")
	if p.shrink != 0 {
		s += " minus " + printScaled(p.shrink)
	}
	return s
}

// flushPageTrace writes the engine's buffered trace to stderr, once.
func flushPageTrace(e *Engine) {
	if e == nil || e.pageTraceBuf == nil {
		return
	}
	fmt.Fprint(os.Stderr, e.pageTraceBuf.String())
	e.pageTraceBuf = nil
}

func tracePageGoal(w io.Writer, goal, maxDepth int) {
	fmt.Fprintf(w, "%%%% goal height=%s, max depth=%s\n", printScaled(goal), printScaled(maxDepth))
}

// tracePageBreak prints tex.web §1005's line. cost is c; best says c<=least_page_cost.
func tracePageBreak(w io.Writer, p pageSoFar, goal int, b float64, pen int, c float64, best bool) {
	bs, cs := "*", "*"
	if b < awfulBad {
		bs = fmt.Sprintf("%d", int(b))
	}
	if c < awfulBad {
		cs = fmt.Sprintf("%d", int(c))
	}
	mark := ""
	if best {
		mark = "#"
	}
	fmt.Fprintf(w, "%% t=%s g=%s b=%s p=%d c=%s%s\n", p.printTotals(), printScaled(goal), bs, pen, cs, mark)
}
