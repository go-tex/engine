package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestRefLookup covers -ref-pdf (one file for every paper), -ref-dir
// (<dir>/<id>.pdf) and neither.
func TestRefLookup(t *testing.T) {
	if refLookup("", "") != nil {
		t.Fatal("no flags must give no lookup")
	}
	if got := refLookup("/x/a.pdf", "/d")("p"); got != "/x/a.pdf" {
		t.Fatalf("-ref-pdf must win over -ref-dir, got %q", got)
	}
	if got := refLookup("", "/d")("p"); got != filepath.Join("/d", "p.pdf") {
		t.Fatalf("-ref-dir lookup = %q", got)
	}
}

// TestPrecomputedReference drives analyzeLayout both ways: a precomputed
// reference replaces the tectonic compile (which must NOT run), and a paper
// without one falls back to it.
func TestPrecomputedReference(t *testing.T) {
	body := twoWordPage
	paper := layoutPaper(t, "article", "x")
	refs := t.TempDir()
	if err := os.WriteFile(filepath.Join(refs, "p.pdf"), bboxDoc(body), 0o644); err != nil {
		t.Fatal(err)
	}

	tectonicRan := false
	pipe := layoutFakePipe(nil, &body)
	pipe.compileRef = func(_, _ string) error { tectonicRan = true; return nil }
	pipe.refFor = refLookup("", refs)

	res := analyzeLayout(paper, "p", t.TempDir(), pipe)
	if tectonicRan {
		t.Fatal("tectonic ran although a precomputed reference exists")
	}
	if res.status != statusOK {
		t.Fatalf("status = %q, want ok (diag %q)", res.status, res.diag)
	}

	tectonicRan = false
	res = analyzeLayout(paper, "other", t.TempDir(), pipe)
	if !tectonicRan {
		t.Fatal("a paper without a precomputed reference must fall back to the compile")
	}
	if res.status == statusOK {
		t.Fatal("fallback compile wrote nothing, so the paper cannot score")
	}
}
