// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/go-pdfkit/pdfkit"
)

// writePDF makes a document of n pages, either in the classic cross-reference
// form or packed into object streams, and returns its bytes.
func writePDF(t *testing.T, n int, packed bool) []byte {
	t.Helper()
	// Packed = PDF 1.5 object streams, FLATE-COMPRESSED as a whole, which is the
	// form a real LaTeX engine writes and the form the byte-grep cannot see.
	doc := pdfkit.New(pdfkit.Options{ObjectStreams: packed, Compress: packed})
	for i := 0; i < n; i++ {
		doc.AddPage(pdfkit.A4)
	}
	var buf bytes.Buffer
	if err := doc.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// ⛔ THE REASON measure PARSES. The measurements this tool replaces counted
// "/Type /Page" with a regular expression over the raw bytes. This test puts the
// two forms side by side: the regex reads the classic file and is BLIND to the
// object-stream file, which is the form the reference engine writes — so a
// perfectly good document came back as zero pages, indistinguishable from a
// compile that produced nothing.
func TestPageCountReadsBothPDFForms(t *testing.T) {
	grep := regexp.MustCompile(`/Type\s*/Page[^s]`)
	dir := t.TempDir()
	for _, c := range []struct {
		name          string
		objectStreams bool
		wantGrep      int // what the OLD instrument would have said
	}{
		{"classic cross-reference table", false, 3},
		{"packed into COMPRESSED object streams", true, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := writePDF(t, 3, c.objectStreams)
			p := filepath.Join(dir, strings.ReplaceAll(c.name, " ", "_")+".pdf")
			if err := os.WriteFile(p, b, 0o644); err != nil {
				t.Fatal(err)
			}
			got, err := measure(p)
			if err != nil {
				t.Fatalf("measure: %v", err)
			}
			if got.Pages != 3 {
				t.Errorf("measure = %d pages, want 3", got.Pages)
			}
			// ⛔ THE CONTROL THAT KEEPS INK FROM BEING PAGES. These pages are
			// blank, so the glyph total must be ZERO — a glyph count that came
			// back 3 here would be the page count under another name, and it
			// would answer every "did the ink move" question with "exactly as
			// much as the pagination".
			if got.Glyphs != 0 {
				t.Errorf("three BLANK pages reported %d glyphs: the ink count is reading pages, "+
					"not ink", got.Glyphs)
			}
			// ⛔⛔ AND THE ZERO ABOVE MUST BE A MEASURED ZERO. Without this line
			// the control passes just as well when NO page decoded at all — the
			// blind-scan-reports-zero shape this fleet has paid for before. A
			// blank page is readable and holds no glyphs; an unreadable page is a
			// different fact and is counted in its own field.
			if got.BadPages != 0 {
				t.Errorf("%d of 3 pages did not decode, so the 0 glyphs above is an ABSENCE OF "+
					"MEASUREMENT and not an absence of ink", got.BadPages)
			}
			if n := len(grep.FindAll(b, -1)); n != c.wantGrep {
				t.Errorf("the byte-grep found %d, and this test exists to pin that it finds %d here", n, c.wantGrep)
			}
		})
	}
}

// ⛔ An unreadable file must be an ERROR, never a count. "No output", "an empty
// document" and "I cannot parse this" all arrived as 0 from the old instrument,
// and a zero mixes into a sum without a trace. That is now true of TWO sums — the
// pages and the ink — so the refusal matters twice.
func TestPageCountRefusesRatherThanReturningZero(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "empty.pdf")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	junk := filepath.Join(dir, "junk.pdf")
	if err := os.WriteFile(junk, []byte("this is not a PDF at all"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{empty, junk, filepath.Join(dir, "absent.pdf")} {
		if m, err := measure(p); err == nil {
			t.Errorf("%s: measure returned %d pages / %d glyphs and no error",
				filepath.Base(p), m.Pages, m.Glyphs)
		}
	}
	// The control: a good file still reads, so the three above fail for their own
	// reason and not because measure refuses everything.
	good := filepath.Join(dir, "good.pdf")
	if err := os.WriteFile(good, writePDF(t, 2, true), 0o644); err != nil {
		t.Fatal(err)
	}
	if m, err := measure(good); err != nil || m.Pages != 2 {
		t.Fatalf("control: measure = %d pages, %v; want 2, nil", m.Pages, err)
	}
}

// ⛔ THE INK VERDICT IS A THREE-WAY CLASSIFICATION, and it is the only part of
// this report that says what a number MEANS rather than what it is. "Pages moved
// and ink did not" is a breaking change; "ink moved and pages did not" is a
// content change; they are opposite findings and the two inputs that distinguish
// them differ by nothing but which is zero. A branch chosen backwards would label
// every finding as its opposite, in a sentence a reader has no reason to doubt.
//
// So each branch gets a row, and the row names the word the reader will act on.
func TestTheInkVerdictNamesTheRightKindOfChange(t *testing.T) {
	for _, c := range []struct {
		name                            string
		base, head, inkMoved, pageMoved int
		want, mustNotSay                string
	}{
		{
			name: "pagination moved, ink held still",
			base: 50_000, head: 50_000, inkMoved: 0, pageMoved: 7,
			want: "BREAKING", mustNotSay: "CONTENT",
		},
		{
			name: "ink moved, pagination held still",
			base: 50_000, head: 51_200, inkMoved: 3, pageMoved: 0,
			want: "CONTENT", mustNotSay: "BREAKING",
		},
		{
			name: "neither moved",
			base: 50_000, head: 50_000, inkMoved: 0, pageMoved: 0,
			want: "does not reach this corpus", mustNotSay: "BREAKING",
		},
		{
			name: "both moved",
			base: 50_000, head: 51_200, inkMoved: 3, pageMoved: 7,
			want: "both a content and a breaking change", mustNotSay: "does not reach",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			var buf bytes.Buffer
			reportInk(&buf, c.base, c.head, 0, 0, c.inkMoved, c.pageMoved)
			out := buf.String()
			if !strings.Contains(out, c.want) {
				t.Errorf("the verdict does not say %q:\n%s", c.want, out)
			}
			if strings.Contains(out, c.mustNotSay) {
				t.Errorf("the verdict says %q, which is the OPPOSITE finding:\n%s", c.mustNotSay, out)
			}
			// ⛔ And in every case the caveat travels with the number. A Σ with a
			// signed delta beside two columns that ARE scored against a reference
			// will be read as a third score unless the line says it is not one.
			if !strings.Contains(out, "NOT A SCORE") {
				t.Errorf("Σ glyphs was printed without saying there is no reference ink:\n%s", out)
			}
		})
	}
}

// ⛔ A page that parsed but whose text did not decode makes BOTH Σ glyphs short,
// by different amounts, and their delta a difference between two incomplete sums.
// It must be said out loud, because the delta itself looks exactly like ink that
// moved.
func TestUndecodablePagesDisownTheirOwnDelta(t *testing.T) {
	var buf bytes.Buffer
	reportInk(&buf, 50_000, 51_200, 0, 2, 3, 0)
	out := buf.String()
	if !strings.Contains(out, "incomplete sums") {
		t.Errorf("2 undecodable pages on the head did not disown the glyph delta:\n%s", out)
	}
	// The control: with nothing undecodable the warning must NOT appear, or it
	// would be furniture a reader learns to skip — including on the run where it
	// is true.
	buf.Reset()
	reportInk(&buf, 50_000, 51_200, 0, 0, 3, 0)
	if strings.Contains(buf.String(), "incomplete sums") {
		t.Errorf("the warning appeared with no undecodable page:\n%s", buf.String())
	}
}

// ⛔ The reference page counts carry no identifier: line n belongs to line n of
// the corpus list. Read as a map keyed by paper id they match nothing, and the
// measurement reports "0 exact, Σ 0" — which reads like a perfect score.
func TestLoadCorpusPairsByPositionAndRefusesAMismatch(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for _, id := range []string{"1234.5678", "2345.6789", "3456.7890"} {
		d := filepath.Join(dir, id)
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, d+"//main.tex")
	}
	list := filepath.Join(dir, "list.txt")
	if err := os.WriteFile(list, []byte(strings.Join(paths, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	refs := filepath.Join(dir, "refs.txt")
	if err := os.WriteFile(refs, []byte("11\n22\n33\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := loadCorpus(list, refs)
	if err != nil {
		t.Fatal(err)
	}
	want := []int{11, 22, 33}
	wantID := []string{"1234.5678", "2345.6789", "3456.7890"}
	for i, p := range got {
		if p.RefPage != want[i] || p.ID != wantID[i] {
			t.Errorf("entry %d is %s/%d, want %s/%d", i, p.ID, p.RefPage, wantID[i], want[i])
		}
	}
	// Short reference file: the pairing is positional, so this MUST refuse rather
	// than silently measure the first two papers.
	short := filepath.Join(dir, "short.txt")
	if err := os.WriteFile(short, []byte("11\n22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadCorpus(list, short); err == nil {
		t.Error("a reference file with 2 entries against a list of 3 was accepted")
	}
	// A path that no longer exists must refuse too: a stale list shrinks the
	// population, and a smaller population flatters every total.
	gone := filepath.Join(dir, "gone.txt")
	if err := os.WriteFile(gone, []byte(strings.Join(append(paths[:2:2], filepath.Join(dir, "nope")+"//main.tex"), "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadCorpus(gone, refs); err == nil {
		t.Error("a list naming a directory that does not exist was accepted")
	}
}

func TestRemapPrefix(t *testing.T) {
	for _, c := range []struct{ spec, in, want string }{
		{"", "/a/b", "/a/b"},
		{"/a/b=/x", "/a/b", "/x"},
		{"/a/b=/x", "/a/b/c", "/x/c"},
		{"/a/b/=/x/", "/a/b/c", "/x/c"},
	} {
		got, err := remapPrefix(c.spec, c.in)
		want := c.want
		if c.spec != "" { // a remapped result uses the platform's separators
			want = filepath.FromSlash(want)
		}
		if err != nil || got != want {
			t.Errorf("remapPrefix(%q, %q) = %q, %v; want %q", c.spec, c.in, got, err, want)
		}
	}
	if _, err := remapPrefix("/a/b=/x", "/a/bc/d"); err == nil {
		t.Error("/a/bc is not under /a/b")
	}
	// ".." is resolved BEFORE matching: this path leaves /a/b and must be refused,
	// not mapped to /x/../../etc.
	for _, in := range []string{"/a/b/../../etc", "/a/b/../c", "/a/b/c/../../../d"} {
		if got, err := remapPrefix("/a/b=/x", in); err == nil {
			t.Errorf("remapPrefix(%q) = %q, want a refusal", in, got)
		}
	}
	// a ".." that stays inside OLD is fine and is resolved
	if got, err := remapPrefix("/a/b=/x", "/a/b/c/../d"); err != nil || got != filepath.FromSlash("/x/d") {
		t.Errorf("inner .. = %q, %v; want /x/d", got, err)
	}
	// ".." in OLD or NEW is resolved too
	if got, err := remapPrefix("/a/z/../b=/x/y/..", "/a/b/c"); err != nil || got != filepath.FromSlash("/x/c") {
		t.Errorf("spec with .. = %q, %v; want /x/c", got, err)
	}
	// OLD = "/" would match every path: refused with its own message
	for _, spec := range []string{"/=/x", "//=/x", "/a/..=/x"} {
		if _, err := remapPrefix(spec, "/a/b"); err == nil || !strings.Contains(err.Error(), "root") {
			t.Errorf("remapPrefix(%q): %v, want a refusal naming the root", spec, err)
		}
	}
}

// Backslash spellings are matched with the platform's separator rules.
func TestRemapPrefixSeparators(t *testing.T) {
	if filepath.Separator != '\\' {
		t.Skip("backslash is a separator on Windows only")
	}
	got, err := remapPrefix(`C:\old\=D:\new\`, `C:\old\p\main.tex`)
	if err != nil || got != `D:\new\p\main.tex` {
		t.Errorf("got %q, %v", got, err)
	}
}

// A drive root as OLD would match every path on the drive, like "/"; UNC paths
// are refused outright because cleaning would drop their leading "//".
func TestRemapPrefixRootsAndUNC(t *testing.T) {
	specs := []string{"C:/=/x", "C:=/x", "c:/=/x", "C:/.=/x", "//srv/share=/x", "/a=//srv/share"}
	if filepath.Separator == '\\' {
		specs = append(specs, `C:\=D:\new`, `\\srv\share=D:\new`, `C:\old=\\srv\share`)
	}
	for _, spec := range specs {
		if got, err := remapPrefix(spec, "C:/old/p"); err == nil {
			t.Errorf("remapPrefix(%q) = %q, want a refusal", spec, got)
		}
	}
	// Each UNC refusal is asserted by its own message: without it the cleaned
	// path would be drive-rooted and could otherwise match (OLD /srv/share) or
	// be refused for the unrelated reason "not under OLD".
	for _, c := range []struct{ spec, path string }{
		{"//srv/share=/x", "/srv/share/p"}, // UNC OLD would clean to a matching /srv/share
		{"/srv/share=//srv/x", "/srv/share/p"},
		{"/a=/x", "//srv/share/p"}, // UNC list path
		{"/srv/share=/x", "//srv/share/p"},
	} {
		got, err := remapPrefix(c.spec, c.path)
		if err == nil || !strings.Contains(err.Error(), "UNC") {
			t.Errorf("remapPrefix(%q, %q) = %q, %v; want a UNC refusal", c.spec, c.path, got, err)
		}
	}
	if _, err := remapPrefix("C:/old=D:/new", "C:/old/p"); err != nil {
		t.Errorf("a drive directory is a valid OLD: %v", err)
	}
	if !isDriveRoot("C:") || !isDriveRoot("z:") || isDriveRoot("C:/a") || isDriveRoot("1:") || isDriveRoot("/") {
		t.Error("isDriveRoot misjudges")
	}
	if !isUNC("//a/b") || isUNC("/a/b") || isUNC("a//b") {
		t.Error("isUNC misjudges")
	}
}

// run drives both sides with the seams: a copy that fails (the compile stub
// writes no PDF) must make run fail, not exit 0 with a half-kept folder.
func TestRunReportsCopyErrors(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "p1"), 0o755); err != nil {
		t.Fatal(err)
	}
	lp, rp := filepath.Join(root, "list.txt"), filepath.Join(root, "refs.txt")
	if err := os.WriteFile(lp, []byte(filepath.Join(root, "p1")+"/main.tex\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rp, []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldB, oldC := buildSideFn, compileFn
	defer func() { buildSideFn, compileFn = oldB, oldC }()
	buildSideFn = func(repo, rev, out string) (string, error) { return "c0ffee", nil }
	compileFn = func(bin, dir, texmf, out string, to time.Duration) (measurement, error) {
		return measurement{Pages: 1}, nil // reports success but writes no PDF
	}
	err := run(lp, rp, root, "base", "head", "", time.Second, 3, false, filepath.Join(root, "out"), auditConfig{})
	if err == nil {
		t.Fatal("run exited clean although every PDF copy failed")
	}
	if err := run(lp, rp, root, "base", "head", "", time.Second, 3, false, "", auditConfig{}); err != nil {
		t.Errorf("without -keep-pdfs the same run is clean: %v", err)
	}
}

// -keep-pdfs with no -base is an error, never silently dropped.
func TestCheckKeepMode(t *testing.T) {
	if err := checkKeepMode("", "out"); err == nil {
		t.Error("rank mode with -keep-pdfs was accepted")
	}
	for _, c := range [][2]string{{"", ""}, {"main", ""}, {"main", "out"}} {
		if err := checkKeepMode(c[0], c[1]); err != nil {
			t.Errorf("checkKeepMode(%q, %q) = %v", c[0], c[1], err)
		}
	}
}

// rank refuses -keep-pdfs before it reads or builds anything.
func TestRankRefusesKeepPDFs(t *testing.T) {
	err := rank("no-such-list", "no-such-refs", ".", "HEAD", "", time.Second, 3, "out", auditConfig{})
	if err == nil || !strings.Contains(err.Error(), "-keep-pdfs") {
		t.Errorf("rank with -keep-pdfs: %v", err)
	}
}

// run refuses a corpus with a duplicate id under -keep-pdfs before building
// either side.
func TestRunRefusesDuplicateIDs(t *testing.T) {
	root := t.TempDir()
	var list strings.Builder
	for _, d := range []string{"x/p1", "y/p1"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
		list.WriteString(filepath.Join(root, d) + "/main.tex\n")
	}
	lp, rp := filepath.Join(root, "list.txt"), filepath.Join(root, "refs.txt")
	if err := os.WriteFile(lp, []byte(list.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rp, []byte("1\n1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := run(lp, rp, root, "base", "head", "", time.Second, 3, false, filepath.Join(root, "out"), auditConfig{})
	if err == nil || !strings.Contains(err.Error(), "share the id") {
		t.Errorf("run with duplicate ids: %v", err)
	}
}

func TestCheckUniqueIDs(t *testing.T) {
	ps := []Paper{{ID: "a", Dir: "/x/a"}, {ID: "b", Dir: "/x/b"}, {ID: "a", Dir: "/y/a"}}
	err := checkUniqueIDs(ps, "out")
	if err == nil || !strings.Contains(err.Error(), "/x/a") || !strings.Contains(err.Error(), "/y/a") {
		t.Errorf("duplicate id: %v", err)
	}
	if err := checkUniqueIDs([]Paper{{ID: "P1", Dir: "/x/P1"}, {ID: "p1", Dir: "/y/p1"}}, "out"); err == nil {
		t.Error("ids differing only in case share a file on APFS and NTFS")
	}
	if err := checkUniqueIDs(ps, ""); err != nil {
		t.Errorf("without -keep-pdfs ids may repeat: %v", err)
	}
	if err := checkUniqueIDs(ps[:2], "out"); err != nil {
		t.Errorf("distinct ids refused: %v", err)
	}
}

// A copy error is part of run's result, next to the report's own.
func TestVerdictKeepsCopyErrors(t *testing.T) {
	boom := errors.New("copy failed")
	var out bytes.Buffer
	err := verdict(&out, []result{{paper: Paper{ID: "p", RefPage: 3}, base: measurement{Pages: 3}, head: measurement{Pages: 3}}}, 5, false, boom)
	if !errors.Is(err, boom) {
		t.Errorf("verdict dropped the copy error: %v", err)
	}
	if out.Len() == 0 {
		t.Error("the report was not written")
	}
	if err := verdict(&out, []result{{paper: Paper{ID: "p", RefPage: 3}, base: measurement{Pages: 3}, head: measurement{Pages: 3}}}, 5, false, nil); err != nil {
		t.Errorf("clean run: %v", err)
	}
}

// A list written on another host drives a run here once -remap moves its root;
// a path outside the old root, or a malformed spec, refuses instead of leaving a
// path that points at the other machine.
func TestLoadCorpusRemap(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "1234.5678"), 0o755); err != nil {
		t.Fatal(err)
	}
	list := filepath.Join(dir, "list.txt")
	if err := os.WriteFile(list, []byte("/Users/Shared/axc/work/1234.5678//main.tex\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	refs := filepath.Join(dir, "refs.txt")
	if err := os.WriteFile(refs, []byte("7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := loadCorpusRemap(list, refs, "/Users/Shared/axc/work/="+dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "1234.5678" || filepath.ToSlash(got[0].Dir) != filepath.ToSlash(filepath.Join(dir, "1234.5678")) || got[0].RefPage != 7 {
		t.Errorf("remapped corpus = %+v", got)
	}
	for bad, want := range map[string]string{
		"/elsewhere=" + dir:              "list.txt line 1: -remap",
		"noequals":                       "want OLD=NEW",
		"=" + dir:                        "want OLD=NEW",
		"/Users/Shared/axc/work=":        "want OLD=NEW",
		"/Users/Shared/axc/work/1234=/x": "not under",
	} {
		_, err := loadCorpusRemap(list, refs, bad)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("-remap %q: error %v, want one containing %q", bad, err, want)
		}
	}
	if _, err := loadCorpus(list, refs); err == nil {
		t.Error("without -remap the foreign path must not resolve")
	}
}

// -keep-pdfs: the bytes of the compiled PDF land under <dir>/<side>/<id>.pdf.
func TestKeepPDF(t *testing.T) {
	src := filepath.Join(t.TempDir(), "b.pdf")
	if err := os.WriteFile(src, []byte("%PDF-x"), 0o644); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "keep", "base")
	if err := keepPDF(src, dst, "1234.5678"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dst, "1234.5678.pdf"))
	if err != nil || string(got) != "%PDF-x" {
		t.Errorf("kept pdf = %q, %v", got, err)
	}
	if err := keepPDF(filepath.Join(dst, "missing.pdf"), dst, "x"); err == nil {
		t.Error("a missing source must be an error")
	}
	// a directory that cannot be created (a file stands where it should be) refuses
	if err := keepPDF(src, filepath.Join(src, "sub"), "x"); err == nil {
		t.Error("an uncreatable destination directory must be an error")
	}
}

// keepSides keeps each side that compiled and only that side, and nothing when
// no directory is asked for; a copy that fails comes back as an error.
func TestKeepSides(t *testing.T) {
	work, keep := t.TempDir(), filepath.Join(t.TempDir(), "k")
	for _, f := range []string{"b.pdf", "h.pdf"} {
		if err := os.WriteFile(filepath.Join(work, f), []byte(f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r := result{paper: Paper{ID: "p1"}}
	cwd := t.TempDir()
	t.Chdir(cwd)
	if err := keepSides(work, "", r); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(cwd, "base")); err == nil {
		t.Fatal("empty keepDir must keep nothing, not write under the working directory")
	}
	r.headErr = errors.New("compile failed")
	if err := keepSides(work, keep, r); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(keep, "base", "p1.pdf")); err != nil || string(b) != "b.pdf" {
		t.Errorf("base kept = %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(keep, "head", "p1.pdf")); err == nil {
		t.Error("a head that failed to compile must not be kept")
	}
	r.headErr, r.baseErr = nil, errors.New("compile failed")
	// a stale base PDF from an earlier run must go when this run's base failed
	if err := keepSides(work, keep, r); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(keep, "head", "p1.pdf")); err != nil || string(b) != "h.pdf" {
		t.Errorf("head kept = %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(keep, "base", "p1.pdf")); err == nil {
		t.Error("a base that failed to compile must not be kept, and its stale file must be removed")
	}
	// the stale head file goes too when head fails
	r.headErr = errors.New("compile failed")
	if err := keepSides(work, keep, r); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(keep, "head", "p1.pdf")); err == nil {
		t.Error("stale head file survived a failed head")
	}
	r.headErr = nil
	// a stale file that cannot be removed is an error, not a silent leftover
	stale := filepath.Join(keep, "base", "p1.pdf")
	if err := os.MkdirAll(filepath.Join(stale, "d"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.baseErr = errors.New("compile failed")
	if err := keepSides(work, keep, r); err == nil {
		t.Error("an unremovable stale PDF was ignored")
	}
	if err := os.RemoveAll(stale); err != nil {
		t.Fatal(err)
	}
	r.baseErr = nil
	if err := keepSides(filepath.Join(work, "nowhere"), keep, r); err == nil {
		t.Error("unreadable PDFs must come back as an error")
	}
}

// ⛔ A paper that failed on one side must stop the verdict, not quietly leave the
// population. Scoring the rest is available, but only on purpose.
func TestReportRefusesToScoreALostPaper(t *testing.T) {
	rs := []result{
		{paper: Paper{ID: "ok", RefPage: 10}, base: measurement{Pages: 10}, head: measurement{Pages: 10}},
		{paper: Paper{ID: "broken", RefPage: 10}, baseErr: os.ErrNotExist},
	}
	if err := report(io.Discard, rs, 5, false); err == nil {
		t.Error("report scored a population that lost a paper")
	}
	if err := report(io.Discard, rs, 5, true); err != nil {
		t.Errorf("report(-keep-going) refused anyway: %v", err)
	}
}

// ⛔⛔ THE SEAM THE VERDICT TEST CANNOT REACH. TestTheInkVerdictNamesTheRightKind
// OfChange hands reportInk an inkMoved of 3 and checks that it says "CONTENT".
// Only report knows whether 3 is the right number, and it works it out from
//
//	r.base.Glyphs != r.head.Glyphs
//
// one word away from the r.base.Pages != r.head.Pages on the line above it.
// Written against Pages by mistake, the ink column would report "ink held still"
// on every content change there is — and the other test would still pass, because
// it supplies the number it is checking.
//
// So this one goes in through report, with papers whose PAGES are identical and
// whose INK is not, and reads the verdict out of the report's own text.
func TestReportDerivesTheInkVerdictFromTheGlyphsAndNotThePages(t *testing.T) {
	// Pages identical on both sides, ink different on two of the three papers.
	rs := []result{
		{paper: Paper{ID: "moved-a", RefPage: 10},
			base: measurement{Pages: 10, Glyphs: 40_000},
			head: measurement{Pages: 10, Glyphs: 40_900}},
		{paper: Paper{ID: "still", RefPage: 10},
			base: measurement{Pages: 10, Glyphs: 12_000},
			head: measurement{Pages: 10, Glyphs: 12_000}},
		{paper: Paper{ID: "moved-b", RefPage: 10},
			base: measurement{Pages: 10, Glyphs: 8_000},
			head: measurement{Pages: 10, Glyphs: 8_010}},
	}
	var buf bytes.Buffer
	if err := report(&buf, rs, 5, false); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "papers moved      0") {
		t.Errorf("pagination was reported as moving although every page count is identical:\n%s", out)
	}
	if !strings.Contains(out, "CONTENT") {
		t.Errorf("ink moved on 2 of 3 papers with no page moving, and the verdict does not say "+
			"CONTENT — the comparison is almost certainly reading Pages:\n%s", out)
	}
	if !strings.Contains(out, "ink moved on 2 paper(s)") {
		t.Errorf("the ink count is not 2:\n%s", out)
	}
	// The two that moved are listed, worst first, and the one that did not is not.
	if i, j := strings.Index(out, "moved-a"), strings.Index(out, "moved-b"); i < 0 || j < 0 || i > j {
		t.Errorf("the ink movers are missing or not worst-first (+900 before +10):\n%s", out)
	}
	if strings.Contains(out, "still ") {
		t.Errorf("a paper whose ink did not move was listed as a mover:\n%s", out)
	}
	// ⛔ THE CONTROL, and it is the one that matters: the SAME papers with the ink
	// equalised must flip the verdict. Without it this test would pass against a
	// report that says "CONTENT" unconditionally.
	for i := range rs {
		rs[i].head.Glyphs = rs[i].base.Glyphs
	}
	buf.Reset()
	if err := report(&buf, rs, 5, false); err != nil {
		t.Fatal(err)
	}
	if out := buf.String(); strings.Contains(out, "CONTENT") {
		t.Errorf("with the ink equalised the verdict still says CONTENT, so it is not reading "+
			"the glyphs at all:\n%s", out)
	}
}
