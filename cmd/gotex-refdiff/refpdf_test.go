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

// TestPrecomputedGuards asserts each answer of precomputed, and that an unset
// lookup is answered without being called.
func TestPrecomputedGuards(t *testing.T) {
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("a nil lookup must answer \"\", it panicked: %v", r)
			}
		}()
		if got := (layoutPipeline{}).precomputed("p"); got != "" {
			t.Fatalf("nil lookup = %q, want \"\"", got)
		}
	}()
	dir := t.TempDir()
	file := filepath.Join(dir, "a.pdf")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct{ ret, want string }{
		"empty name":  {"", ""},
		"missing":     {filepath.Join(dir, "none.pdf"), ""},
		"directory":   {dir, ""},
		"regular pdf": {file, file},
	} {
		p := layoutPipeline{refFor: func(string) string { return tc.ret }}
		if got := p.precomputed("p"); got != tc.want {
			t.Errorf("%s: precomputed = %q, want %q", name, got, tc.want)
		}
	}
}

// TestAnnotateUnreadablePDF: a PDF that cannot be opened leaves the layout as it
// was, and must not crash.
func TestAnnotateUnreadablePDF(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("an unreadable PDF must be skipped, annotatePDF panicked: %v", r)
		}
	}()
	var pl pdfLayout
	annotatePDF(&pl, filepath.Join(t.TempDir(), "absent.pdf"))
	if len(pl.pages) != 0 || len(pl.words) != 0 || len(pl.graphics) != 0 {
		t.Fatalf("an unreadable PDF must leave the layout un-annotated, got %+v", pl)
	}
	// ...but the failure is recorded, not swallowed: graphics and fonts are unread.
	if len(pl.readErrs) != 1 || !pl.gfxUnread || !pl.fontsUnread {
		t.Fatalf("the open error must be surfaced and mark fonts and graphics unread, got %+v", pl)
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
