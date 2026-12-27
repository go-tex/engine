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
		if !strings.Contains(so.String(), "no pages of output") {
			t.Errorf("%v: stdout %q", flags, so.String())
		}
		if got, _ := os.ReadFile(out); string(got) != "kept" {
			t.Errorf("%v: destination now %d bytes", flags, len(got))
		}
		if left, _ := filepath.Glob(filepath.Join(dir, ".gotex-*")); len(left) != 0 {
			t.Errorf("%v: temporary files left: %v", flags, left)
		}
	}
}
