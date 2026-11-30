package engine

import (
	"bytes"
	"strings"
	"testing"
)

// headDoc puts body into fancyhdr's left head. The body itself is clean, so
// whatever goes wrong goes wrong after Run, while Pages() typesets the head.
func headDoc(body string) string {
	return `\documentclass{article}\usepackage{fancyhdr}\pagestyle{fancy}` +
		`\fancyhead[L]{` + body + `}` +
		`\begin{document}Text.\end{document}`
}

// An undefined command in a running head fails a strict compile, through every
// entry point, as the same command in the body does (go-tex/engine#974). It used
// to land in e.err after Run and be read by nobody: the PDF was written, the
// status was success and the head was blank.
func TestHeadErrorFailsStrictCompile(t *testing.T) {
	src := []byte(headDoc(`\nosuchheadcmd`))
	check := func(name string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s: strict compile with an undefined command in the head returned no error", name)
		}
		if !strings.Contains(err.Error(), `nosuchheadcmd`) {
			t.Errorf("%s: error %q does not name the undefined command", name, err)
		}
		if !strings.Contains(err.Error(), "assembled") {
			t.Errorf("%s: error %q does not say it was raised while the pages were assembled", name, err)
		}
	}
	var buf bytes.Buffer
	_, err := CompileToPDF(src, Options{}, &buf)
	check("CompileToPDF", err)
	_, _, err = CompileToPDFDiag(src, Options{}, &bytes.Buffer{})
	check("CompileToPDFDiag", err)
	_, _, err = CompileToPDFReport(src, Options{}, &bytes.Buffer{})
	check("CompileToPDFReport", err)
	_, err = CompileToSVGPages(src, Options{})
	check("CompileToSVGPages", err)
	_, _, err = CompileToSVGPagesDiag(src, Options{})
	check("CompileToSVGPagesDiag", err)
	_, _, err = CompileToSVGPagesReport(src, Options{})
	check("CompileToSVGPagesReport", err)
}

// Lenient mode skips the command and keeps the rest of the head, as it does in
// the body, and tallies it.
func TestHeadErrorLenientKeepsHead(t *testing.T) {
	src := []byte(headDoc(`\nosuchheadcmd HeadWord`))
	pages, diag, err := CompileToSVGPagesDiag(src, Options{Lenient: true})
	if err != nil {
		t.Fatalf("lenient compile: %v", err)
	}
	if len(pages) != 1 {
		t.Fatalf("got %d pages, want 1", len(pages))
	}
	if diag.Skipped["nosuchheadcmd"] == 0 {
		t.Errorf("lenient compile did not tally the head's undefined command: %v", diag.Skipped)
	}
}

// A head that raises nothing leaves the strict compile successful: the check
// reads an error, it does not invent one.
func TestHeadWithoutErrorStrictSucceeds(t *testing.T) {
	src := []byte(headDoc(`HeadWord`))
	n, _, err := CompileToPDFDiag(src, Options{}, &bytes.Buffer{})
	if err != nil {
		t.Fatalf("strict compile of a clean head: %v", err)
	}
	if n != 1 {
		t.Errorf("got %d pages, want 1", n)
	}
	if _, err := CompileToSVGPages(src, Options{}); err != nil {
		t.Fatalf("strict SVG compile of a clean head: %v", err)
	}
}
