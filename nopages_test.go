package engine

import (
	"bytes"
	"errors"
	"testing"
)

const emptyDocument = "\\documentclass{article}\n\\begin{document}\n\\end{document}\n"

// Every PDF entry point says the same thing about a document with no page.
func TestCompileToPDFReportsADocumentWithoutPages(t *testing.T) {
	src := []byte(emptyDocument)
	_, err := CompileToPDF(src, Options{}, &bytes.Buffer{})
	_, _, derr := CompileToPDFDiag(src, Options{}, &bytes.Buffer{})
	_, _, rerr := CompileToPDFReport(src, Options{}, &bytes.Buffer{})
	for i, got := range []error{err, derr, rerr} {
		if !errors.Is(got, ErrNoPages) {
			t.Errorf("entry point %d: %v", i, got)
		}
	}
}

// An error left by the search for pages is why there are none, and it is what
// the caller is told.
func TestAnAssemblyErrorIsNotHiddenByTheLackOfPages(t *testing.T) {
	e, err := compile([]byte(emptyDocument), Options{})
	if err != nil {
		t.Fatal(err)
	}
	cause := errors.New("raised by an output routine")
	e.err = cause
	got := e.RenderPDF(&bytes.Buffer{}, 0)
	if !errors.Is(got, cause) || errors.Is(got, ErrNoPages) {
		t.Errorf("got %v", got)
	}
}
