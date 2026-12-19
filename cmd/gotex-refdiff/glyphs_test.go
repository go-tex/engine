package main

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/go-deltasync/seqdiff"
	"github.com/go-pdfkit/extract"
	"github.com/go-pdfkit/reader"
)

func toks(s string) []token {
	var out []token
	for i, line := range strings.Split(s, "/") {
		for _, w := range strings.Fields(line) {
			out = append(out, token{w, i})
		}
	}
	return out
}

func testCfg(maxD int) glyphConfig {
	return glyphConfig{unit: unitWord, maxD: maxD, align: myersAligner}
}

func TestIdenticalPagesNoHunks(t *testing.T) {
	p := toks("the quick brown/fox jumps")
	rep := diffPages([][]token{p}, [][]token{p}, testCfg(100))
	if len(rep.hunks) != 0 || rep.pages != 1 || rep.degraded != 0 || rep.unaligned != 0 {
		t.Fatalf("identical page: %+v", rep)
	}
}

func TestLostLineIsOneMissingHunk(t *testing.T) {
	ref := toks("the quick brown/fox jumps over/the lazy dog")
	got := toks("the quick brown/the lazy dog")
	rep := diffPages([][]token{ref}, [][]token{got}, testCfg(100))
	if len(rep.hunks) != 1 || rep.counts[kindMissing] != 1 {
		t.Fatalf("hunks = %+v counts %v", rep.hunks, rep.counts)
	}
	h := rep.hunks[0]
	if strings.Join(h.del, " ") != "fox jumps over" || len(h.ins) != 0 || h.page != 1 || h.refPos != 3 || h.refLine != 1 {
		t.Fatalf("hunk = %+v", h)
	}
}

func TestAddedWord(t *testing.T) {
	rep := diffPages([][]token{toks("a b c")}, [][]token{toks("a b x c")}, testCfg(100))
	if rep.counts[kindAdded] != 1 || len(rep.hunks) != 1 || rep.hunks[0].gotPos != 2 {
		t.Fatalf("%+v", rep)
	}
}

func TestHyphenationDiffers(t *testing.T) {
	ref := toks("an algo-/rithm for sorting")
	got := toks("an algorithm for/sorting")
	rep := diffPages([][]token{ref}, [][]token{got}, testCfg(100))
	if rep.counts[kindHyphen] != 1 || len(rep.hunks) != 1 {
		t.Fatalf("%+v", rep.hunks)
	}
}

func TestLigatureSubstitution(t *testing.T) {
	ref := toks("the \ufb01rst of \ufb02ows")
	got := toks("the first of flows")
	rep := diffPages([][]token{ref}, [][]token{got}, testCfg(100))
	if rep.counts[kindLigature] != 2 || len(rep.hunks) != 2 {
		t.Fatalf("%+v", rep.hunks)
	}
}

func TestOtherAndSameLettersSplit(t *testing.T) {
	if k := classify([]string{"cat"}, []string{"dog"}); k != kindOther {
		t.Fatal(k)
	}
	if k := classify([]string{"ab", "c"}, []string{"a", "bc"}); k != kindOther {
		t.Fatalf("same letters split differently: %s", k)
	}
}

func TestUnpairedPagesAreHunks(t *testing.T) {
	rep := diffPages([][]token{toks("a b"), toks("c d")}, [][]token{toks("a b")}, testCfg(100))
	if rep.unpaired != 1 || rep.counts[kindMissing] != 1 {
		t.Fatalf("%+v", rep)
	}
	rep = diffPages([][]token{toks("a b")}, [][]token{toks("a b"), toks("e")}, testCfg(100))
	if rep.unpaired != 1 || rep.counts[kindAdded] != 1 {
		t.Fatalf("%+v", rep)
	}
	// An empty unpaired page says nothing.
	rep = diffPages([][]token{nil}, nil, testCfg(100))
	if len(rep.hunks) != 0 || rep.unpaired != 1 {
		t.Fatalf("%+v", rep)
	}
}

// Past MaxD the page is DEGRADED, not clean: its hunks are kept and flagged.
func TestPastMaxDDegradesNeverClean(t *testing.T) {
	ref := toks("a b c d e f g h")
	got := toks("p q r s t u v w")
	rep := diffPages([][]token{ref}, [][]token{got}, testCfg(4))
	if rep.degraded != 1 {
		t.Fatalf("degraded = %d, want 1 (%+v)", rep.degraded, rep)
	}
	if len(rep.hunks) == 0 {
		t.Fatal("a degraded page must still report hunks")
	}
	for _, h := range rep.hunks {
		if !h.degraded {
			t.Fatalf("hunk not marked degraded: %+v", h)
		}
	}
	// Within the bound the same call is exact.
	rep = diffPages([][]token{ref}, [][]token{got}, testCfg(100))
	if rep.degraded != 0 {
		t.Fatalf("exact run degraded: %+v", rep)
	}
}

// A degraded page's hunk COUNT is not an upper bound (100 real substitutions read
// as a handful of merged hunks), so it is left out of the totals and kinds; only
// the edited-token count is an upper bound and it never undercounts.
func TestDegradedHunkCountIsNotCounted(t *testing.T) {
	var ref, got []string
	for i := 0; i < 300; i++ {
		ref = append(ref, fmt.Sprintf("w%d", i))
		if i%3 == 1 {
			got = append(got, fmt.Sprintf("x%d", i))
		} else {
			got = append(got, fmt.Sprintf("w%d", i))
		}
	}
	rt, gt := toks(strings.Join(ref, " ")), toks(strings.Join(got, " "))
	exact := diffPages([][]token{rt}, [][]token{gt}, testCfg(1000))
	if exact.degraded != 0 || exact.exactHunks != 100 || exact.counts[kindOther] != 100 {
		t.Fatalf("exact page: %+v", exact)
	}
	deg := diffPages([][]token{rt}, [][]token{gt}, testCfg(150))
	if deg.degraded != 1 {
		t.Fatalf("degraded = %d, want 1", deg.degraded)
	}
	if deg.exactHunks != 0 || len(deg.counts) != 0 {
		t.Errorf("a degraded page counted %d hunks, kinds %v; want none", deg.exactHunks, deg.counts)
	}
	if len(deg.hunks) >= 100 {
		t.Fatalf("test premise: degrading must merge hunks, got %d", len(deg.hunks))
	}
	if deg.degradedEdited < 200 {
		t.Errorf("degraded edited tokens = %d, must not undercount the true 200", deg.degradedEdited)
	}
	for _, h := range deg.hunks {
		if h.kind != kindDegraded {
			t.Errorf("degraded hunk classified %q", h.kind)
		}
	}
	var buf bytes.Buffer
	reportGlyphs([]layoutResult{{id: "d", glyph: &deg}}, &buf, 1)
	out := buf.String()
	for _, want := range []string{"d: pages=1 hunks=0", "exact pages only", "edited tokens there, an upper bound:"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "(upper bound)") {
		t.Errorf("hunks still labelled an upper bound:\n%s", out)
	}
}

// The ligature kind fires when the two PDFs disagree on the form (a reference
// whose fonts have no Unicode map for fi/fl extracts U+FB01/U+FB02), and does not
// when both decode to plain letters. The extractor does not fold them.
func TestLigatureKindNeedsDisagreeingForms(t *testing.T) {
	page := func(text string) [][]token {
		return [][]token{tokenize([]extract.Run{run1(text, 700)}, unitWord)}
	}
	plain := page("The first flow of efficient staff")
	lig := page("The \ufb01rst \ufb02ow of e\ufb03cient staff")
	rep := diffPages(lig, plain, testCfg(100))
	// "first flow" are adjacent, so they form one hunk; "efficient" is the second.
	if rep.counts[kindLigature] != 2 || rep.exactHunks != 2 {
		t.Fatalf("ligature reference vs plain: %+v", rep)
	}
	if rep := diffPages(plain, plain, testCfg(100)); len(rep.hunks) != 0 {
		t.Fatalf("both plain: %+v", rep.hunks)
	}
	if rep := diffPages(lig, lig, testCfg(100)); len(rep.hunks) != 0 {
		t.Fatalf("both ligature: %+v", rep.hunks)
	}
	// A ligature word next to another change is `other`, not `ligature`.
	if k := classify([]string{"\ufb01rst", "cat"}, []string{"first", "dog"}); k != kindOther {
		t.Fatalf("ligature beside another change = %s, want other", k)
	}
}

func TestAlignerErrorIsUnaligned(t *testing.T) {
	cfg := testCfg(100)
	cfg.align = func(a, b []string, o *seqdiff.Options) (seqdiff.Script, error) {
		// A plausible script alongside the error: it must not be trusted.
		return seqdiff.Script{Exact: true, Ops: []seqdiff.Op{{Kind: seqdiff.Equal, A: 0, B: 0}}}, errors.New("boom")
	}
	rep := diffPages([][]token{toks("a")}, [][]token{toks("a")}, cfg)
	if rep.unaligned != 1 || len(rep.hunks) != 0 {
		t.Fatalf("%+v", rep)
	}
}

// A script that does not turn a into b must not be trusted.
func TestBadScriptFailsVerify(t *testing.T) {
	cfg := testCfg(100)
	cfg.align = func(a, b []string, o *seqdiff.Options) (seqdiff.Script, error) {
		return seqdiff.Script{Exact: true, Ops: []seqdiff.Op{{Kind: seqdiff.Equal, A: 0, B: 0}}}, nil
	}
	rep := diffPages([][]token{toks("a b")}, [][]token{toks("a c")}, cfg)
	if rep.unaligned != 1 {
		t.Fatalf("%+v", rep)
	}
}

func run1(text string, y float64) extract.Run {
	return extract.Run{Text: text, X: 10, Y: y, Width: 50, Size: 10, Space: 3}
}

func TestTokenizeUnits(t *testing.T) {
	runs := []extract.Run{run1("hello world", 700), run1("again", 680), {Text: "ghost", X: 10, Y: 660, Width: 20, Size: 10, Invisible: true}}
	w := tokenTexts(tokenize(runs, unitWord))
	if strings.Join(w, "|") != "hello|world|again" {
		t.Fatalf("words %v", w)
	}
	l := tokenTexts(tokenize(runs, unitLine))
	if len(l) != 2 {
		t.Fatalf("lines %v", l)
	}
	g := tokenTexts(tokenize(runs, unitGlyph))
	if len(g) != len("helloworldagain") {
		t.Fatalf("glyphs %v", g)
	}
}

func TestNewGlyphConfigRefuses(t *testing.T) {
	if _, err := newGlyphConfig("sentence", 10); err == nil {
		t.Fatal("bad unit accepted")
	}
	if _, err := newGlyphConfig(unitWord, 0); err == nil {
		t.Fatal("unbounded MaxD accepted")
	}
	if c, err := newGlyphConfig(unitGlyph, 7); err != nil || c.maxD != 7 || c.align == nil {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestReadPagesMissingFile(t *testing.T) {
	if _, err := readPages("/nonexistent.pdf", unitWord); err == nil {
		t.Fatal("missing file read")
	}
	rep := analyzeGlyphs("/nonexistent.pdf", "/nonexistent2.pdf", testCfg(10))
	if !strings.HasPrefix(rep.err, "reference:") {
		t.Fatalf("err = %q", rep.err)
	}
}

// An unreadable page, or an unreadable gotex PDF, is an error and never an empty page.
func TestUnreadablePageAndGotSideErrors(t *testing.T) {
	const pdf = "../../testdata/pdffig/fig.pdf"
	saved := pageRuns
	defer func() { pageRuns = saved }()
	pageRuns = func(d *reader.Document, p int) ([]extract.Run, error) {
		return nil, errors.New("bad page")
	}
	if _, err := readPages(pdf, unitWord); err == nil || !strings.Contains(err.Error(), "page 1") {
		t.Fatalf("readPages err = %v", err)
	}
	pageRuns = saved
	rep := analyzeGlyphs(pdf, "/nonexistent.pdf", testCfg(10))
	if !strings.HasPrefix(rep.err, "gotex:") {
		t.Fatalf("err = %q", rep.err)
	}
}

func TestReportGlyphs(t *testing.T) {
	rep := diffPages([][]token{toks("a b c d")}, [][]token{toks("a x c")}, testCfg(100))
	res := []layoutResult{
		{id: "p1", glyph: &rep},
		{id: "p2", glyph: &glyphReport{err: "gotex: bad"}},
		{id: "p3"},
	}
	var buf bytes.Buffer
	reportGlyphs(res, &buf, 1)
	out := buf.String()
	for _, want := range []string{"p1: pages=1 hunks=", "other=1", "word-missing=1", "unpaired-pages=0", "p2: UNREAD (gotex: bad)"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "p3") {
		t.Errorf("paper without glyph data printed:\n%s", out)
	}
	buf.Reset()
	rep2 := glyphReport{counts: map[string]int{}}
	rep2.add([]glyphHunk{{page: 2, kind: kindOther, degraded: true}, {page: 1, kind: kindOther}})
	reportGlyphs([]layoutResult{{id: "q", glyph: &rep2}}, &buf, 1)
	if !strings.Contains(buf.String(), "… 1 more") || !strings.Contains(buf.String(), "p1 ") {
		t.Errorf("truncation / page order:\n%s", buf.String())
	}
	if degradedMark(true) == "" || degradedMark(false) != "" {
		t.Fatal("degradedMark")
	}
}

func TestGlyphsFlagRefusals(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"-glyphs", "-glyph-unit", "bogus", "-list", "x"}, &out, &errb); code != 2 || !strings.Contains(errb.String(), "-glyph-unit") {
		t.Fatalf("code %d: %s", code, errb.String())
	}
	errb.Reset()
	if code := run([]string{"-glyphs", "-glyph-maxd", "0", "-list", "x"}, &out, &errb); code != 2 || !strings.Contains(errb.String(), "-glyph-maxd") {
		t.Fatalf("code %d: %s", code, errb.String())
	}
}

// An unopenable PDF is an error, never a document with no pages: a missing
// file must not read as a PDF that merely has nothing to compare.
func TestReadPagesRefusesAnUnopenablePDF(t *testing.T) {
	pages, err := readPages(t.TempDir()+"/absent.pdf", "word")
	if err == nil || pages != nil {
		t.Fatalf("want an error and no pages, got %v, %v", pages, err)
	}
}
