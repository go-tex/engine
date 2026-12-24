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

// maxPageTrace bounds the trace. TeX's own log is quadratic in a pathological case
// (every item of a long unbreakable list prints a line, 23 MB for one thousand
// items), so a cap is the only protection a caller has against a hostile input.
//
// It is a variable only so a test can lower it.
var maxPageTrace = 64 << 20

// tracePageLine appends one line to the trace of the shipping pagination, which
// Diagnostics hands to the caller after the \message text. It is never written to
// e.out: Run returns that before any page is built, and a pagination that ran twice
// would have written everything twice.
func (e *Engine) tracePageLine(s string) {
	if e.pageTraceCut {
		return
	}
	if len(e.pageTrace)+len(s)+1 > maxPageTrace {
		e.pageTraceCut = true
		e.pageTrace = append(e.pageTrace, "\n% [page trace truncated]"...)
		return
	}
	if len(e.pageTrace) > 0 {
		e.pageTrace = append(e.pageTrace, '\n')
	}
	e.pageTrace = append(e.pageTrace, s...)
}

// sampleTracingPages is where the value of \tracingpages is read: TeX reads it each
// time build_page runs, and the page builder here runs after the whole document, so
// the main loop records every CHANGE of the value as a marker on the main list and
// findPageBreak replays them. Reading it at pagination, as this did, made a value
// set in the body count for the whole document and one reset before \end count for
// none.
func (e *Engine) sampleTracingPages() {
	v := e.namedInt("tracingpages")
	if v == e.traceSeen {
		return
	}
	e.traceSeen = v
	e.traceMarks++
	e.contributePageCounterSet(pageCounterSetNode{value: v, trace: true})
}

// getXTokenTraced is the main loop's token read: the value of \tracingpages is
// sampled before the token, and once more at end of input, where the trailing
// paragraph is flushed after any last change.
func (e *Engine) getXTokenTraced() (tok, bool) {
	e.sampleTracingPages()
	t, ok := e.getXToken()
	if !ok {
		e.sampleTracingPages()
	}
	return t, ok
}

// traceStateAt is the value of \tracingpages in force where list[start] sits: the
// nearest marker before it, or base (the value in force where list itself begins,
// for a region cut out of the main list).
func traceStateAt(list []node, start, base int) int {
	for i := start - 1; i >= 0; i-- {
		if s, ok := list[i].(pageCounterSetNode); ok && s.trace {
			return s.value
		}
	}
	return base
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

// messagesWithPageTrace is the \message text followed, one line each, by the
// \tracingpages lines of the last pagination.
func (e *Engine) messagesWithPageTrace() string {
	if len(e.pageTrace) == 0 {
		return e.out.String()
	}
	if e.out.Len() == 0 {
		return string(e.pageTrace)
	}
	return e.out.String() + "\n" + string(e.pageTrace)
}
