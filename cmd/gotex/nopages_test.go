package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A document that typesets nothing is not a failed one: pdfTeX says "No pages
// of output", exits 0 and writes no PDF. A file already at the destination is
// left as it is.
func TestADocumentWithoutPagesIsNoFailure(t *testing.T) {
	for _, flags := range [][]string{nil, {"-lenient"}} {
		dir := t.TempDir()
		src := filepath.Join(dir, "e.tex")
		out := filepath.Join(dir, "e.pdf")
		if err := os.WriteFile(src, []byte("\\documentclass{article}\n\\begin{document}\n\\end{document}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(out, []byte("kept"), 0o644); err != nil {
			t.Fatal(err)
		}
		var so, se bytes.Buffer
		if code := run(append(flags, "-o", out, src), &so, &se); code != 0 {
			t.Fatalf("%v: exit %d: %s", flags, code, se.String())
		}
		if want := "gotex: no pages of output; " + out + " not written\n"; !strings.Contains(se.String(), want) || so.Len() != 0 {
			t.Errorf("%v: stdout %q, stderr %q", flags, so.String(), se.String())
		}
		if got, _ := os.ReadFile(out); string(got) != "kept" {
			t.Errorf("%v: destination now %d bytes", flags, len(got))
		}
		if left, _ := filepath.Glob(filepath.Join(dir, ".gotex-*")); len(left) != 0 {
			t.Errorf("%v: temporary files left: %v", flags, left)
		}
	}
}

// Only the absence of pages is no failure: a strict run that stops on an error
// before it has set anything still fails.
func TestAnErrorBeforeTheFirstPageStillFails(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "e.tex")
	out := filepath.Join(dir, "e.pdf")
	if err := os.WriteFile(src, []byte("\\documentclass{article}\n\\begin{document}\n\\nosuchcommand\n\\end{document}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var so, se bytes.Buffer
	if code := run([]string{"-o", out, src}, &so, &se); code != 1 {
		t.Fatalf("exit %d, stderr %q", code, se.String())
	}
	if !strings.Contains(se.String(), "nosuchcommand") || strings.Contains(se.String(), "no pages of output") {
		t.Errorf("stderr %q", se.String())
	}
	if _, err := os.Stat(out); err == nil {
		t.Errorf("a PDF was written")
	}
}
