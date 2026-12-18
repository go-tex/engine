// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"fmt"
	"os"
	"os/exec"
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

// TestNFSSAgainstPdflatex asks pdflatex which TFM each selection loads and
// compares. It needs a TeX Live: set NFSS_PDFLATEX to the pdflatex binary.
func TestNFSSAgainstPdflatex(t *testing.T) {
	bin := os.Getenv("NFSS_PDFLATEX")
	if bin == "" {
		t.Skip("NFSS_PDFLATEX not set")
	}
	type row struct {
		enc           nfssEncoding
		fam, ser, shp string
		pt            string
	}
	var rows []row
	var doc strings.Builder
	doc.WriteString("\\documentclass{article}\\begin{document}\n\\makeatletter\\scrollmode\n")
	sizes := []string{"5", "5.5", "6", "6.5", "7", "7.5", "8", "8.5", "9", "9.5", "10", "10.5", "10.95", "11", "12", "14.4", "15", "17.28", "20.74", "24.88"}
	for _, enc := range []nfssEncoding{nfssOT1, nfssT1} {
		for _, tbl := range []map[string]string{nfssLMShapes, nfssCMShapes} {
			for fss := range tbl {
				if _, _, ok := nfssLookup(enc, fss); !ok {
					continue
				}
				p := strings.Split(fss, "/")
				for _, pt := range sizes {
					rows = append(rows, row{enc, p[0], p[1], p[2], pt})
					fmt.Fprintf(&doc, "\\normalfont\\fontencoding{%s}\\fontfamily{%s}\\fontseries{%s}\\fontshape{%s}\\fontsize{%s}{12}\\selectfont\\typeout{ROW:\\fontname\\font}\n",
						enc, p[0], p[1], p[2], pt)
				}
			}
		}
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
	bad := 0
	seen := map[string]bool{}
	for i, r := range rows {
		pt, _ := strconv.ParseFloat(r.pt, 64)
		f, ok := nfssSelect(r.enc, r.fam, r.ser, r.shp, pt)
		want := got[i]
		have := ""
		if ok {
			have = f.File
		}
		// pdflatex prints "name at Xpt" only when the size differs from the design size.
		if name, _, _ := strings.Cut(want, " at "); ok && name == have {
			continue
		}
		if !ok {
			continue // declared nowhere here; pdflatex falls back to its default font
		}
		bad++
		if k := r.enc.key(r.fam, r.ser, r.shp); !seen[k] {
			seen[k] = true
			t.Errorf("%s %s/%s/%s %s: pdflatex %q, engine %q", r.enc, r.fam, r.ser, r.shp, r.pt, want, have)
		}
	}
	t.Logf("%d selections compared, %d differ", len(rows), bad)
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
