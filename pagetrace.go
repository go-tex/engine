package engine

import (
	"fmt"
	"strconv"
	"strings"
)

// \tracingpages, in tex.web's own format so that a trace of this engine can be
// diffed line by line against pdflatex's log. Two kinds of line are printed:
//
//	%% goal height=<page_goal>, max depth=<page_max_depth>     (§987, at the first box)
//	% t=<total> plus <stretch> minus <shrink> g=<goal> b=<b> p=<pi> c=<c>[#]   (§1005-1006)
//
// The lines go to the \message stream (-messages on cmd/gotex), one per line.

// printScaled is tex.web §103 print_scaled: a dimension in pt, shortest decimal
// that reads back to the same sp.
func printScaled(s int) string {
	var b strings.Builder
	if s < 0 {
		b.WriteByte('-')
		s = -s
	}
	b.WriteString(strconv.Itoa(s / 65536))
	b.WriteByte('.')
	s = 10*(s%65536) + 5
	delta := 10
	for {
		if delta > 65536 {
			s = s + 32768 - 50000
		}
		b.WriteByte(byte('0' + s/65536))
		s = 10 * (s % 65536)
		delta *= 10
		if s <= delta {
			break
		}
	}
	return b.String()
}

// pageTotals is §985 print_totals.
func (p *pageSoFar) pageTotals() string {
	var b strings.Builder
	b.WriteString(printScaled(p.total))
	for i, unit := range [4]string{"", "fil", "fill", "filll"} {
		if p.stretch[i] != 0 {
			b.WriteString(" plus ")
			b.WriteString(printScaled(p.stretch[i]))
			b.WriteString(unit)
		}
	}
	if p.shrink != 0 {
		b.WriteString(" minus ")
		b.WriteString(printScaled(p.shrink))
	}
	return b.String()
}

func (e *Engine) tracePageLine(s string) {
	if e.out.Len() > 0 {
		e.out.WriteByte('\n')
	}
	e.out.WriteString(s)
}

func (e *Engine) tracePageGoal(goal, maxDepth int) {
	e.tracePageLine(fmt.Sprintf("%%%% goal height=%s, max depth=%s", printScaled(goal), printScaled(maxDepth)))
}

func (e *Engine) tracePageBreak(p *pageSoFar, goal int, b float64, pen int, c float64, champion bool) {
	bs, cs := strconv.Itoa(int(b)), strconv.Itoa(int(c))
	if b >= awfulBad {
		bs = "*"
	}
	if c >= awfulBad {
		cs = "*"
	}
	mark := ""
	if champion {
		mark = "#"
	}
	e.tracePageLine(fmt.Sprintf("%% t=%s g=%s b=%s p=%d c=%s%s", p.pageTotals(), printScaled(goal), bs, pen, cs, mark))
}
