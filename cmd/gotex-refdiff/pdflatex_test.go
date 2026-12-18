package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestMain lets the test binary stand in for pdflatex: with the variable set it
// writes <output-directory>/<job>.pdf (or sleeps, for the timeout case) and
// exits, as the real engine would.
func TestMain(m *testing.M) {
	switch os.Getenv("REFDIFF_FAKE_PDFLATEX") {
	case "ok", "fail":
		out, job := "", ""
		for i, a := range os.Args {
			if a == "-output-directory" {
				out = os.Args[i+1]
			}
			job = a
		}
		if os.Getenv("REFDIFF_FAKE_PDFLATEX") == "ok" {
			_ = os.WriteFile(filepath.Join(out, replaceExt(job, ".pdf")), []byte("%PDF fake"), 0o644)
		}
		os.Exit(1) // real pdflatex exits non-zero on recoverable errors
	case "sleep":
		time.Sleep(5 * time.Second)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestRunPdflatex(t *testing.T) {
	dir := t.TempDir()
	tex := filepath.Join(dir, "main.tex")
	if err := os.WriteFile(tex, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "ref.pdf")

	t.Setenv("REFDIFF_FAKE_PDFLATEX", "ok")
	// A non-zero exit with a produced PDF is a success: the PDF is the verdict.
	if err := runPdflatex(os.Args[0], time.Minute, tex, out); err != nil {
		t.Fatalf("produced PDF must win over the exit status: %v", err)
	}
	if b, err := os.ReadFile(out); err != nil || string(b) != "%PDF fake" {
		t.Fatalf("reference not moved into place: %q, %v", b, err)
	}

	t.Setenv("REFDIFF_FAKE_PDFLATEX", "fail")
	if err := runPdflatex(os.Args[0], time.Minute, tex, filepath.Join(t.TempDir(), "x.pdf")); err == nil {
		t.Fatal("no PDF produced must be an error")
	}

	t.Setenv("REFDIFF_FAKE_PDFLATEX", "sleep")
	err := runPdflatex(os.Args[0], 200*time.Millisecond, tex, filepath.Join(t.TempDir(), "y.pdf"))
	if !errors.Is(err, errTimedOut) {
		t.Fatalf("a run past its budget must be errTimedOut, got %v", err)
	}
}

func TestSaveRef(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "refs")
	out := filepath.Join(t.TempDir(), "ref.pdf")
	inner := func(_, outPDF string) error { return os.WriteFile(outPDF, []byte("PDF"), 0o644) }
	if err := saveRef(inner, dir, "p1")("t.tex", out); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "p1.pdf")); err != nil || string(b) != "PDF" {
		t.Fatalf("reference not kept: %q, %v", b, err)
	}
	boom := errors.New("boom")
	failing := func(_, _ string) error { return boom }
	if err := saveRef(failing, dir, "p2")("t.tex", out); !errors.Is(err, boom) {
		t.Fatalf("compile error must pass through, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "p2.pdf")); err == nil {
		t.Fatal("a failed compile must not leave a reference")
	}
}
