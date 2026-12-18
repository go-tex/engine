package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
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
	err := runPdflatex(os.Args[0], time.Minute, tex, filepath.Join(t.TempDir(), "x.pdf"))
	if err == nil || !strings.Contains(err.Error(), "produced no PDF") {
		t.Fatalf("no PDF produced must be reported as such, got %v", err)
	}

	// The job directory is made beside the output: none there, no job.
	err = runPdflatex(os.Args[0], time.Minute, tex, filepath.Join(t.TempDir(), "absent", "z.pdf"))
	if !errors.Is(err, fs.ErrNotExist) || strings.Contains(err.Error(), "produced no PDF") {
		t.Fatalf("an output directory that cannot hold a job dir must fail before pdflatex runs, got %v", err)
	}

	t.Setenv("REFDIFF_FAKE_PDFLATEX", "sleep")
	err = runPdflatex(os.Args[0], 200*time.Millisecond, tex, filepath.Join(t.TempDir(), "y.pdf"))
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
	// The store directory cannot be made (its parent is a file).
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	var pe *fs.PathError
	err := saveRef(inner, filepath.Join(blocker, "refs"), "p3")("t.tex", out)
	if !errors.As(err, &pe) || pe.Op != "mkdir" {
		t.Fatalf("an unmakeable store directory must fail at mkdir, got %v", err)
	}
	// The compile claims success but left no file to keep.
	absent := filepath.Join(t.TempDir(), "never.pdf")
	noop := func(_, _ string) error { return nil }
	err = saveRef(noop, dir, "p4")("t.tex", absent)
	if !errors.As(err, &pe) || pe.Op != "open" {
		t.Fatalf("a missing reference must fail at open, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "p4.pdf")); err == nil {
		t.Fatal("a missing reference must not leave an empty stored file")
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
