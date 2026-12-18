package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// runPdflatex compiles texPath with the given pdflatex binary, in the paper's
// own directory (so relative \input and \includegraphics resolve), twice (so
// cross-references settle), and moves the result to outPDF. Our reference is
// pdfTeX from TeX Live, not tectonic.
//
// pdflatex exits non-zero on the recoverable errors real papers contain, so the
// exit status is NOT the verdict: a produced PDF is. A run that ran out of its
// budget is reported as [errTimedOut], as for the other engines.
func runPdflatex(bin string, timeout time.Duration, texPath, outPDF string) error {
	dir := filepath.Dir(texPath)
	jobDir, err := os.MkdirTemp(filepath.Dir(outPDF), "pdflatex-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(jobDir)

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	for pass := 0; pass < 2; pass++ {
		cmd := exec.CommandContext(ctx, bin, "-interaction=nonstopmode",
			"-output-directory", jobDir, filepath.Base(texPath))
		cmd.Dir = dir
		// The .aux of pass one is read back from -output-directory. Bibliography
		// (bibtex/biber) is not run: citations stay as the .bbl in the paper.
		_ = cmd.Run()
		if ctx.Err() == context.DeadlineExceeded {
			return fmt.Errorf("%s: %w after %s", bin, errTimedOut, timeout)
		}
	}
	produced := filepath.Join(jobDir, replaceExt(filepath.Base(texPath), ".pdf"))
	if _, err := os.Stat(produced); err != nil {
		return fmt.Errorf("%s produced no PDF: %w", bin, err)
	}
	return os.Rename(produced, outPDF)
}

// keepRef is the compileRef for a paper of a run that keeps its references in
// dir: pdflatex's output is saved there, but any other engine's (the tectonic
// fallback) is not, so the directory never holds a PDF that a later run would
// read back as a pdflatex reference.
func keepRef(pipe layoutPipeline, dir, id string) func(texPath, outPDF string) error {
	if pipe.refName != "pdflatex" {
		return pipe.compileRef
	}
	return saveRef(pipe.compileRef, dir, id)
}

// saveRef returns a compileRef that runs inner and then stores the produced
// reference as <dir>/<id>.pdf, so the next run (and every later A/B pair) reads
// the same pdflatex reference instead of recompiling it.
func saveRef(inner func(texPath, outPDF string) error, dir, id string) func(texPath, outPDF string) error {
	return func(texPath, outPDF string) error {
		if err := inner(texPath, outPDF); err != nil {
			return err
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		b, err := os.ReadFile(outPDF)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, id+".pdf"), b, 0o644)
	}
}
