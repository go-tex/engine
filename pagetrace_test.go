// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"bytes"
	"strings"
	"testing"
)

// traceOf compiles src through the public path (Run, Pages, Diagnostics) and returns
// the \tracingpages lines, which is what a caller of gotex -messages reads.
func traceOf(t *testing.T, src string) string {
	t.Helper()
	var pdf bytes.Buffer
	_, diag, err := CompileToPDFDiag([]byte(src), Options{}, &pdf)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return diag.Messages
}

// The expected lines below are copied from the log of pdflatex (TeX Live, article,
// \tracingpages=1 in the preamble) on the same source; none is worked by hand.
func TestTracingPagesMatchesPdflatexThreeParagraphs(t *testing.T) {
	got := traceOf(t, "\\documentclass{article}\n\\tracingpages=1\n\\begin{document}\n"+
		"First paragraph of the probe.\n\nSecond paragraph of the probe.\n\nThird paragraph of the probe.\n"+
		"\\end{document}\n")
	for _, want := range []string{
		"%% goal height=550.0, max depth=5.0\n" +
			"% t=10.0 g=550.0 b=10000 p=0 c=100000#\n" +
			"% t=22.0 plus 1.0 g=550.0 b=10000 p=0 c=100000#\n" +
			"% t=34.0 plus 2.0 g=550.0 b=10000 p=0 c=100000#\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("trace lacks\n%s\nin\n%s", want, got)
		}
	}
	if n := strings.Count(got, "%% goal height="); n != 1 {
		t.Errorf("%d goal lines in\n%s", n, got)
	}
}

// With \tracingpages=0 nothing is printed, which is the control of the test above.
func TestTracingPagesOffPrintsNothing(t *testing.T) {
	got := traceOf(t, "\\documentclass{article}\n\\begin{document}\nOne.\n\nTwo.\n\\end{document}\n")
	if strings.Contains(got, "goal height") || strings.Contains(got, "% t=") {
		t.Errorf("printed a trace with \\tracingpages=0:\n%s", got)
	}
}

// The value is read when TeX builds the page, not when the document is paginated:
// set in the body it traces from there, and reset before the end it stops.
func TestTracingPagesFollowsTheValueSetInTheBody(t *testing.T) {
	got := traceOf(t, "\\documentclass{article}\n\\begin{document}\nOne.\n\n"+
		"\\tracingpages=1\nTwo.\n\nThree.\n\n\\tracingpages=0\nFour.\n\\end{document}\n")
	if !strings.Contains(got, "% t=") {
		t.Fatalf("no line although the value was 1 in the middle:\n%s", got)
	}
	if strings.Contains(got, "t=46.0") {
		t.Errorf("a line was printed after the value went back to 0:\n%s", got)
	}
}

// A page is traced once however many times the trace is requested.
func TestTracingPagesPrintsOnce(t *testing.T) {
	src := "\\documentclass{article}\n\\tracingpages=1\n\\begin{document}\nOne.\n\\end{document}\n"
	e, err := buildEngine(Options{}, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Run(src); err != nil {
		t.Fatal(err)
	}
	e.Pages()
	first := e.messagesWithPageTrace()
	e.Pages()
	if second := e.messagesWithPageTrace(); second != first {
		t.Errorf("second pagination changed the trace:\n%s\n--\n%s", first, second)
	}
}

// Tracing must not change a layout: the PDF is the same with the trace on or off.
func TestTracingPagesDoesNotChangeThePDF(t *testing.T) {
	body := "\\begin{document}\nOne.\n\n\\vspace{3pt}\nTwo.\n\n\\tracingpages=1\n\\vspace{3pt}\nThree.\n\n\\tracingpages=0\nFour.\n\\end{document}\n"
	var on, off bytes.Buffer
	if _, _, err := CompileToPDFDiag([]byte("\\documentclass{article}\n"+body), Options{}, &off); err != nil {
		t.Fatal(err)
	}
	if _, _, err := CompileToPDFDiag([]byte("\\documentclass{article}\n\\tracingpages=1\n"+body), Options{}, &on); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(on.Bytes(), off.Bytes()) {
		t.Errorf("the PDF differs with \\tracingpages on (%d bytes) and off (%d bytes)", on.Len(), off.Len())
	}
}

// The trace is capped, so an input whose log would be quadratic cannot exhaust memory.
func TestTracingPagesIsBounded(t *testing.T) {
	e, err := buildEngine(Options{}, true)
	if err != nil {
		t.Fatal(err)
	}
	line := strings.Repeat("x", 1<<20)
	for i := 0; i < 100; i++ {
		e.tracePageLine(line)
	}
	if len(e.pageTrace) > maxPageTrace+64 {
		t.Errorf("trace grew to %d bytes, cap %d", len(e.pageTrace), maxPageTrace)
	}
	if !e.pageTraceCut {
		t.Error("the truncation was not recorded")
	}
}

// Once the cap is hit the marker is written once and every later line is dropped.
func TestTracingPagesTruncationMarkerIsWrittenOnce(t *testing.T) {
	old := maxPageTrace
	maxPageTrace = 12
	defer func() { maxPageTrace = old }()
	e := &Engine{}
	for _, l := range []string{"aaaa", "bbbb", "cccc", "dddd", "e"} {
		e.tracePageLine(l)
	}
	if got, want := string(e.pageTrace), "aaaa\nbbbb\n% [page trace truncated]"; got != want {
		t.Errorf("trace %q, want %q", got, want)
	}
}

// A page-counter write that is not a trace marker says nothing about \tracingpages.
func TestTraceStateAtSkipsOtherCounterWrites(t *testing.T) {
	list := []node{pageCounterSetNode{value: 2, trace: true}, pageCounterSetNode{value: 0}, textNodeForTraceTest()}
	if got := traceStateAt(list, 2, 7); got != 2 {
		t.Errorf("traceStateAt = %d, want 2", got)
	}
	if got := traceStateAt(list, 0, 7); got != 7 {
		t.Errorf("traceStateAt before any marker = %d, want the base 7", got)
	}
}

func textNodeForTraceTest() node { return glueNode{} }

// The \message text and the trace are joined by one newline, and by none when
// either is empty.
func TestMessagesWithPageTrace(t *testing.T) {
	e := &Engine{}
	if got := e.messagesWithPageTrace(); got != "" {
		t.Errorf("empty: %q", got)
	}
	e.out.WriteString("msg")
	if got := e.messagesWithPageTrace(); got != "msg" {
		t.Errorf("message only: %q", got)
	}
	e.pageTrace = []byte("% t=1.0")
	if got := e.messagesWithPageTrace(); got != "msg\n% t=1.0" {
		t.Errorf("both: %q", got)
	}
	e.out.Reset()
	if got := e.messagesWithPageTrace(); got != "% t=1.0" {
		t.Errorf("trace only: %q", got)
	}
}

// print_scaled (§103) is the shortest decimal that reads back to the same sp.
func TestPrintScaled(t *testing.T) {
	for _, c := range []struct {
		sp   int
		want string
	}{{0, "0.0"}, {65536, "1.0"}, {-32768, "-0.5"}, {1, "0.00002"}, {ptToSP(547) + 7209, "547.11"}} {
		if got := printScaled(c.sp); got != c.want {
			t.Errorf("printScaled(%d)=%q want %q", c.sp, got, c.want)
		}
	}
}
