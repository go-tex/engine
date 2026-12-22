// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/go-tex/tfm"
)

func (e nfssEncoding) key(fam, ser, shp string) string {
	return string(e) + "/" + fam + "/" + ser + "/" + shp
}

// TestNFSSTablesParse parses every transcribed shape body and checks that every
// file name they can produce exists in the embedded TFM tree.
func TestNFSSTablesParse(t *testing.T) {
	for _, enc := range []nfssEncoding{nfssOT1, nfssT1} {
		for _, tbl := range []map[string]string{nfssLMShapes, nfssCMShapes} {
			for fss := range tbl {
				if _, _, ok := nfssLookup(enc, fss); !ok {
					continue // CM has no T1 declaration
				}
				for _, pt := range []float64{5, 6, 7, 8, 9, 10, 10.95, 11, 12, 14.4, 17.28, 20.74, 24.88} {
					p := strings.Split(fss, "/")
					f, ok := nfssSelect(enc, p[0], p[1], p[2], pt)
					if !ok {
						t.Errorf("%s %s at %gpt: no selection", enc, fss, pt)
						continue
					}
					if _, err := loadTFM(f.File); err != nil {
						t.Errorf("%s %s at %gpt: %v", enc, fss, pt, err)
					}
				}
			}
		}
	}
}

func TestNFSSSelectKnown(t *testing.T) {
	cases := []struct {
		enc           nfssEncoding
		fam, ser, shp string
		pt            float64
		file          string
		at            float64
		substituted   bool
	}{
		{nfssT1, "lmr", "m", "n", 10, "ec-lmr10", 10, false},
		{nfssT1, "lmr", "m", "n", 11, "ec-lmr12", 11, false}, // <9.5-11> is half-open
		{nfssT1, "lmr", "m", "n", 10.95, "ec-lmr10", 10.95, false},
		{nfssT1, "lmr", "m", "n", 5.5, "ec-lmr6", 5.5, false},
		{nfssOT1, "lmr", "m", "n", 9, "rm-lmr9", 9, false},
		{nfssOT1, "cmr", "m", "n", 10, "cmr10", 10, false},
		{nfssOT1, "cmr", "m", "n", 9, "cmr9", 9, false}, // gen*cmr
		{nfssOT1, "cmr", "m", "n", 11, "cmr10", 10.95, true},
		{nfssOT1, "cmr", "m", "n", 11.5, "cmr12", 12, true}, // 12 is nearer than 10.95
		{nfssOT1, "cmr", "m", "sl", 9, "cmsl9", 9, false},
		{nfssOT1, "cmr", "bx", "n", 7, "cmbx7", 7, false},
		{nfssOT1, "cmr", "m", "it", 6, "cmti7", 6, false},
		{nfssT1, "lmss", "m", "it", 10, "ec-lmsso10", 10, false}, // ssub*
		{nfssT1, "lmr", "b", "it", 12, "ec-lmbo10", 12, false},   // sub*
		{nfssT1, "lmtt", "m", "n", 12, "ec-lmtt12", 12, false},
	}
	for _, c := range cases {
		f, ok := nfssSelect(c.enc, c.fam, c.ser, c.shp, c.pt)
		if !ok {
			t.Errorf("%v: not selected", c)
			continue
		}
		if f.File != c.file || f.AtSp != nfssSp(c.at) || f.Substituted != c.substituted {
			t.Errorf("%s %s/%s/%s %gpt = %s at %g (subst %v); want %s at %g (subst %v)",
				c.enc, c.fam, c.ser, c.shp, c.pt, f.File, f.AtPt(), f.Substituted, c.file, c.at, c.substituted)
		}
	}
	if _, ok := nfssSelect(nfssT1, "cmr", "m", "n", 10); ok {
		t.Error("CM has no T1 declaration")
	}
}

// TestTFMGolden pins values read with tftopl from TeX Live's own files.
func TestTFMGolden(t *testing.T) {
	f, err := loadTFM("cmr10")
	if err != nil {
		t.Fatal(err)
	}
	s, err := f.ScaleDesign()
	if err != nil {
		t.Fatal(err)
	}
	// tftopl cmr10: SLANT 0, SPACE 0.333334, STRETCH 0.166667, SHRINK 0.111112,
	// XHEIGHT 0.430555, QUAD 0.777779, at 10pt (design size 10).
	if got := int(s.Param(2)); got != 218453 {
		t.Errorf("cmr10 \\fontdimen2 = %d sp, want 218453 (3.33333pt)", got)
	}
	// QUAD R 1.000003 (not the 10pt the engine used as the em): 10.00003pt.
	if got := int(s.Param(6)); got != 655361 {
		t.Errorf("cmr10 quad = %d sp, want 655361 (10.00003pt)", got)
	}
}

type nfssRow struct {
	enc           nfssEncoding
	fam, ser, shp string
	pt            string
}

// nfssRows lists every declared selection at the sizes under test, in a fixed
// order (the golden file and the pdflatex document follow it).
func nfssRows() []nfssRow {
	var rows []nfssRow
	sizes := []string{"5", "5.5", "6", "6.5", "7", "7.5", "8", "8.5", "9", "9.5", "10", "10.5", "10.95", "11", "12", "14.4", "15", "17.28", "20.74", "24.88"}
	for _, enc := range []nfssEncoding{nfssOT1, nfssT1} {
		var keys []string
		for _, tbl := range []map[string]string{nfssLMShapes, nfssCMShapes} {
			for fss := range tbl {
				if _, _, ok := nfssLookup(enc, fss); ok {
					keys = append(keys, fss)
				}
			}
		}
		sort.Strings(keys)
		for _, fss := range keys {
			p := strings.Split(fss, "/")
			for _, pt := range sizes {
				rows = append(rows, nfssRow{enc, p[0], p[1], p[2], pt})
			}
		}
	}
	return rows
}

const nfssGoldenPath = "testdata/nfss_pdflatex.golden"

// nfssGoldenFile is the golden file; NFSS_GOLDEN_OUT moves it, so a run on
// another host regenerates it where the caller can fetch it.
func nfssGoldenFile() string {
	if p := os.Getenv("NFSS_GOLDEN_OUT"); p != "" {
		return p
	}
	return nfssGoldenPath
}

// regenNFSSGolden asks pdflatex which TFM each row loads and at what size, and
// writes the golden file: one line per row, "enc fam ser shp pt<TAB>\fontname
// <TAB>sp". sp is the size of the loaded font as pdfTeX holds it
// (\pdffontsize, scanned back by TeX with \number\dimexpr, tex.web §448
// scan_dimen). The engine's rounding is never used to build the oracle.
func regenNFSSGolden(t *testing.T, bin string, rows []nfssRow) {
	t.Helper()
	var doc strings.Builder
	doc.WriteString("\\documentclass{article}\\begin{document}\n\\makeatletter\\scrollmode\n")
	for _, r := range rows {
		fmt.Fprintf(&doc, "\\normalfont\\fontencoding{%s}\\fontfamily{%s}\\fontseries{%s}\\fontshape{%s}\\fontsize{%s}{12}\\selectfont\\typeout{ROW:\\fontname\\font|\\number\\dimexpr\\pdffontsize\\font\\relax}\n",
			r.enc, r.fam, r.ser, r.shp, r.pt)
	}
	doc.WriteString("\\end{document}\n")
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/n.tex", []byte(doc.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "-interaction=nonstopmode", "-halt-on-error=0", "n.tex")
	cmd.Dir = dir
	_ = cmd.Run() // warnings are not failures; the log is read below
	logb, err := os.ReadFile(dir + "/n.log")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, ln := range strings.Split(string(logb), "\n") {
		if strings.HasPrefix(ln, "ROW:") {
			got = append(got, strings.TrimSpace(ln[4:]))
		}
	}
	if len(got) != len(rows) {
		t.Fatalf("pdflatex printed %d rows, want %d", len(got), len(rows))
	}
	var out strings.Builder
	for i, r := range rows {
		name, sp, ok := strings.Cut(got[i], "|")
		if !ok {
			t.Fatalf("row %d: no size in %q", i, got[i])
		}
		fmt.Fprintf(&out, "%s %s %s %s %s\t%s\t%s\n", r.enc, r.fam, r.ser, r.shp, r.pt, name, sp)
	}
	dest := nfssGoldenFile()
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte(out.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// pdflatexFont reads a golden answer: the \fontname ("name", or "name at Xpt")
// and TeX's own sp for the at size, 0 for the design size. It returns the file
// name and the size in sp, or -1 for the design size.
func pdflatexFont(fontname, sp string) (name string, at int64, err error) {
	name, _, _ = strings.Cut(fontname, " at ")
	at, err = strconv.ParseInt(sp, 10, 64)
	if err != nil || at < 0 {
		return "", 0, fmt.Errorf("bad sp %q", sp)
	}
	if at == 0 {
		at = -1
	}
	return name, at, nil
}

// TestNFSSAgainstPdflatex compares every selection with what pdflatex loaded,
// recorded in testdata/nfss_pdflatex.golden, so CI runs it without a TeX Live.
// NFSS_PDFLATEX=<pdflatex binary> regenerates the file first. A selection the
// engine cannot resolve, or one at another size, is a failure.
func TestNFSSAgainstPdflatex(t *testing.T) {
	rows := nfssRows()
	if bin := os.Getenv("NFSS_PDFLATEX"); bin != "" {
		regenNFSSGolden(t, bin, rows)
	}
	data, err := os.ReadFile(nfssGoldenFile())
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	if len(lines) != len(rows) {
		t.Fatalf("golden has %d rows, the tables give %d", len(lines), len(rows))
	}
	problems, err := nfssGoldenProblems(rows, lines, nfssSelect)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
	t.Logf("%d selections compared, %d differ", len(rows), len(problems))
}

// nfssGoldenProblems compares sel with the golden lines, one message per
// differing row. Split out so a test can hand it a selector that must fail.
func nfssGoldenProblems(rows []nfssRow, lines []string, sel func(nfssEncoding, string, string, string, float64) (nfssFont, bool)) ([]string, error) {
	var out []string
	for i, r := range rows {
		cols := strings.Split(lines[i], "\t")
		if len(cols) != 3 || cols[0] != fmt.Sprintf("%s %s %s %s %s", r.enc, r.fam, r.ser, r.shp, r.pt) {
			return nil, fmt.Errorf("golden row %d is %q, not %v", i, lines[i], r)
		}
		want := cols[1] + " [" + cols[2] + " sp]"
		wantName, wantAt, err := pdflatexFont(cols[1], cols[2])
		if err != nil {
			return nil, fmt.Errorf("golden row %d: %v", i, err)
		}
		pt, _ := strconv.ParseFloat(r.pt, 64)
		f, ok := sel(r.enc, r.fam, r.ser, r.shp, pt)
		problem := ""
		switch {
		case !ok:
			problem = "engine did not resolve it"
		case f.File != wantName:
			problem = fmt.Sprintf("engine loads %s", f.File)
		default:
			if wantAt < 0 {
				tf, err := loadTFM(f.File)
				if err != nil {
					return nil, err
				}
				wantAt = int64(tf.DesignSize)
			}
			if f.AtSp != wantAt {
				problem = fmt.Sprintf("engine loads %s at %d sp, pdflatex at %d sp", f.File, f.AtSp, wantAt)
			}
		}
		if problem != "" {
			out = append(out, fmt.Sprintf("%s %s/%s/%s %s: pdflatex %q: %s", r.enc, r.fam, r.ser, r.shp, r.pt, want, problem))
		}
	}
	return out, nil
}

// The oracle must be able to fail: a selector that finds nothing, one that
// ignores the size, and one that picks another file each produce problems.
func TestNFSSOracleCanFail(t *testing.T) {
	rows := nfssRows()
	data, err := os.ReadFile(nfssGoldenFile())
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	notFound := func(nfssEncoding, string, string, string, float64) (nfssFont, bool) { return nfssFont{}, false }
	wrongSize := func(e nfssEncoding, f, s, h string, pt float64) (nfssFont, bool) {
		r, ok := nfssSelect(e, f, s, h, pt)
		r.AtSp += 65536
		return r, ok
	}
	wrongFile := func(e nfssEncoding, f, s, h string, pt float64) (nfssFont, bool) {
		r, ok := nfssSelect(e, f, s, h, pt)
		r.File += "x"
		return r, ok
	}
	for name, sel := range map[string]func(nfssEncoding, string, string, string, float64) (nfssFont, bool){"not found": notFound, "wrong size": wrongSize, "wrong file": wrongFile} {
		p, err := nfssGoldenProblems(rows, lines, sel)
		if err != nil || len(p) != len(rows) {
			t.Errorf("%s: %d problems for %d rows, err %v", name, len(p), len(rows), err)
		}
	}
	if p, err := nfssGoldenProblems(rows, lines, nfssSelect); err != nil || len(p) != 0 {
		t.Errorf("the real selector: %d problems, %v", len(p), err)
	}
	if n, at, err := pdflatexFont("cmr12 at 5.5pt", "360448"); err != nil || n != "cmr12" || at != 360448 {
		t.Errorf("pdflatexFont at: %q %d %v", n, at, err)
	}
	if n, at, err := pdflatexFont("ec-lmr10", "0"); err != nil || n != "ec-lmr10" || at != -1 {
		t.Errorf("pdflatexFont design size: %q %d %v", n, at, err)
	}
	for _, sp := range []string{"x", "-5", ""} {
		if _, _, err := pdflatexFont("cmr10", sp); err == nil {
			t.Errorf("sp %q parsed", sp)
		}
	}
}

// The golden holds TeX's own sp, so a wrong conversion in the engine shows:
// these sizes have a fraction above one half of an sp, where floor and round
// differ (20.74pt = 1359216.64 sp).
func TestNFSSGoldenHoldsTeXsp(t *testing.T) {
	data, err := os.ReadFile(nfssGoldenFile())
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, ln := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(ln, "OT1 cmr m n 20.74\t") {
			found++
			if !strings.HasSuffix(ln, "\t1359217") {
				t.Errorf("golden %q: TeX rounds 20.74pt to 1359217 sp", ln)
			}
		}
	}
	if found != 1 {
		t.Errorf("found %d golden rows for OT1 cmr m n 20.74", found)
	}
}

// tex.web §1259: an at size of 2048pt or more, or one that rounds to 0 sp, is
// "Improper `at' size". The bounds are exact in sp.
func TestNFSSRefusesImproperAtSizes(t *testing.T) {
	for _, c := range []struct {
		pt float64
		ok bool
	}{
		{2048, false},
		{2047.99999, true}, // 134217727.35 sp rounds to 2^27-1
		{(1<<27 - 0.5) / 65536, false},
		{(1<<27 - 0.6) / 65536, true},
		{0.5 / 65536, true}, // rounds to 1 sp
		{0.4 / 65536, false},
		{0, false},
		{-1, false},
	} {
		f, ok := nfssSelect(nfssT1, "lmr", "m", "n", c.pt)
		if !ok {
			// Only a negative size is covered by no range (see nfssSelect).
			if c.pt >= 0 {
				t.Errorf("size %v: not selected", c.pt)
			}
			continue
		}
		// c.ok: the size is proper and kept; else TeX loads 10pt after the error.
		if proper := len(f.Errors) == 0; proper != c.ok {
			t.Errorf("size %v: errors %v, want proper=%v", c.pt, f.Errors, c.ok)
		}
		if !c.ok && f.AtSp != 10*65536 {
			t.Errorf("size %v: loaded at %d sp, want 10pt", c.pt, f.AtSp)
		}
	}
}

func TestNFSSRefusesUnrepresentableSizes(t *testing.T) {
	for _, pt := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), -10, 1e9} {
		if f, ok := nfssSelect(nfssT1, "lmr", "m", "n", pt); ok {
			t.Errorf("size %v selected %v", pt, f)
		}
	}
	if _, ok := nfssSelect(nfssT1, "lmr", "m", "n", 10); !ok {
		t.Error("10pt refused")
	}
}

// The TFM cache holds embedded fonts only: names with no file never enter it.
func TestLoadTFMCacheIsBounded(t *testing.T) {
	tfmCacheMu.Lock()
	before := len(tfmCache)
	tfmCacheMu.Unlock()
	for i := 0; i < 100; i++ {
		if _, err := loadTFM(fmt.Sprintf("nonesuch%d", i)); err == nil {
			t.Fatal("a missing TFM loaded")
		}
	}
	tfmCacheMu.Lock()
	after := len(tfmCache)
	tfmCacheMu.Unlock()
	if after != before {
		t.Errorf("cache grew from %d to %d on missing names", before, after)
	}
}

// A cached loadTFM copies nothing: embed.FS.ReadFile allocates the whole file
// on every call (13 KB, 3 allocs), which the cache lookup must come before.
func TestLoadTFMCachedHitAllocatesNothing(t *testing.T) {
	if _, err := loadTFM("cmr10"); err != nil {
		t.Fatal(err)
	}
	if n := testing.AllocsPerRun(100, func() { _, _ = loadTFM("cmr10") }); n != 0 {
		t.Errorf("a cached loadTFM allocates %v times, want 0", n)
	}
}

// BenchmarkNFSSSelectAndScale is the cost of resolving a font the way a
// \selectfont does: select the file, take the parsed TFM from the cache, scale.
func BenchmarkNFSSSelectAndScale(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		f, ok := nfssSelect(nfssT1, "lmr", "m", "n", 10.95)
		if !ok {
			b.Fatal("not selected")
		}
		t, err := loadTFM(f.File)
		if err != nil {
			b.Fatal(err)
		}
		if _, err := t.Scale(tfm.Sp(f.AtSp)); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkTFMColdParse is the one-time cost of the first load of a file.
func BenchmarkTFMColdParse(b *testing.B) {
	b.ReportAllocs()
	data, err := tfmFS.ReadFile("fonts/tfm/lm/ec-lmr10.tfm")
	if err != nil {
		b.Fatal(err)
	}
	for i := 0; i < b.N; i++ {
		if _, err := tfm.Parse(data); err != nil {
			b.Fatal(err)
		}
	}
}

func TestNFSSParseRefusals(t *testing.T) {
	for _, body := range []string{
		`<5 foo`,      // unterminated <
		`<x> foo`,     // single size that is no number
		`<x-> foo`,    // lower bound that is no number
		`<-y> foo`,    // upper bound that is no number
		`foo`,         // a name with no size in front of it
		`<5> foo <6>`, // sizes with no name after them
		`<5><6>`,      // the same, with nothing before
	} {
		func() {
			// A refusal that went missing must read as a failed assertion, not
			// as a crash further down the parser.
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("parseNFSSShape(%q) panicked: %v", body, r)
				}
			}()
			if _, err := parseNFSSShape(body); err == nil {
				t.Errorf("parseNFSSShape(%q) = nil error", body)
			}
		}()
	}
	func() {
		defer func() {
			if r := recover(); r != nil {
				t.Errorf("unterminated < panicked: %v", r)
			}
		}()
		if _, err := parseNFSSShape(`<5 foo`); err == nil || !strings.Contains(err.Error(), "unterminated") {
			t.Errorf("unterminated < reported as %v", err)
		}
	}()
	sh, err := parseNFSSShape(`<-5.5> a <5.5-> b <7>c`)
	if err != nil || len(sh.groups) != 3 || len(sh.singles) != 1 {
		t.Errorf("good body: %+v, %v", sh, err)
	}
}

func TestNFSSSelectRefusals(t *testing.T) {
	// A shape that substitutes itself must stop at the depth cap.
	nfssLMShapes["lmloop/m/n"] = `<->sub*lmloop/m/n`
	// A range-only shape with no exact size has nothing to substitute to.
	nfssLMShapes["lmrange/m/n"] = `<5-6> @lmr5`
	t.Cleanup(func() {
		delete(nfssLMShapes, "lmloop/m/n")
		delete(nfssLMShapes, "lmrange/m/n")
	})
	if _, ok := nfssSelect(nfssT1, "lmloop", "m", "n", 10); ok {
		t.Error("self-referencing sub* was resolved")
	}
	if _, ok := nfssSelect(nfssT1, "lmrange", "m", "n", 10); ok {
		t.Error("a size outside every range with no exact size was resolved")
	}
	if _, ok := nfssSelect(nfssT1, "lmr", "zz", "n", 10); ok {
		t.Error("undeclared series was resolved")
	}
	if _, ok := nfssSelect("U", "lmr", "m", "n", 10); ok {
		t.Error("unknown encoding was resolved")
	}
	if _, ok := nfssSelect(nfssT1, "lmss", "m", "it", 10); !ok {
		t.Error("ssub* to an existing shape failed")
	}
	// A sub* to a missing shape fails as a whole.
	nfssLMShapes["lmbad/m/n"] = `<->sub*lmnone/m/n`
	t.Cleanup(func() { delete(nfssLMShapes, "lmbad/m/n") })
	if _, ok := nfssSelect(nfssT1, "lmbad", "m", "n", 10); ok {
		t.Error("sub* to a missing shape was resolved")
	}
}

func TestNFSSParsedShapeIsCached(t *testing.T) {
	if _, _, ok := nfssLookup(nfssT1, "lmr/m/n"); !ok {
		t.Fatal("lookup")
	}
	a := testing.AllocsPerRun(50, func() { nfssLookup(nfssT1, "lmr/m/n") })
	if a > 1 {
		t.Errorf("a cached lookup allocates %v times; the body was parsed again", a)
	}
}

func TestLoadTFMRefusals(t *testing.T) {
	if f, err := parseTFM("junk", []byte("not a tfm")); err == nil || f != nil || !strings.Contains(err.Error(), `"junk"`) {
		t.Errorf("parseTFM of junk = %v, %v", f, err)
	}
	if _, err := loadTFM("no-such-font"); err == nil || !strings.Contains(err.Error(), "no embedded TFM") {
		t.Errorf("a missing TFM reported as %v", err)
	}
	a, err := loadTFM("ec-lmr10")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := loadTFM("ec-lmr10")
	if a != b {
		t.Error("the TFM was parsed twice")
	}
	if tfmPath("ec-lmr10") != "fonts/tfm/lm/ec-lmr10.tfm" || tfmPath("rm-lmr10") != "fonts/tfm/lm/rm-lmr10.tfm" || tfmPath("cmr10") != "fonts/tfm/cm/cmr10.tfm" {
		t.Error("tfmPath")
	}
}
