// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// ⛔ The size \fontsize asks for used to be replaced WITHOUT A WORD: 0 and below were
// dropped, 2048pt and above became 10pt in boundFontPt, and the caller could not tell
// (go-tex/engine#1074). nfssSelect already applied tex.web §1259 and recorded its
// error, but the document's own path did not go through it. The oracle is pdflatex on
// lmodern T1 (testdata/nfss_improper_pdflatex.golden: size, \fontname, the at size in
// sp, errors joined by " | ").

// fontNameOf compiles \fontsize{size}{12}\selectfont and reports \fontname of the font
// it selected ("ec-lmr17 at 2047.99pt"), and the font errors the engine recorded.
func fontNameOf(t *testing.T, size string) (string, []string) {
	t.Helper()
	e, err := compile([]byte(`\documentclass{article}\begin{document}`+
		`{\fontsize{`+size+`}{12}\selectfont\typeout{ZZV=\fontname\font}}x\end{document}`),
		Options{Lenient: true})
	if err != nil {
		t.Fatal(err)
	}
	d := e.Diagnostics()
	i := strings.Index(d.Messages, "ZZV=")
	if i < 0 {
		t.Fatalf("size %s: no value reported: %q", size, d.Messages)
	}
	rest := d.Messages[i+4:]
	if j := strings.IndexByte(rest, '\n'); j >= 0 {
		rest = rest[:j]
	}
	return strings.TrimSpace(rest), d.FontErrors
}

// texFontName spells the design of an embedded Latin Modern Roman file ("lmroman17-regular")
// the way pdflatex's T1 \fontname does ("ec-lmr17"); the rest of the name ("at 10.0pt") is
// kept as is.
func texFontName(name string) string {
	file, rest, _ := strings.Cut(name, " ")
	if n, ok := strings.CutPrefix(file, "lmroman"); ok {
		if n, ok = strings.CutSuffix(n, "-regular"); ok {
			file = "ec-lmr" + n
		}
	}
	if rest == "" {
		return file
	}
	return file + " " + rest
}

func TestFontSizeErrorsMatchPdflatex(t *testing.T) {
	raw, err := os.ReadFile("testdata/nfss_improper_pdflatex.golden")
	if err != nil {
		t.Fatal(err)
	}
	name10, errs10 := fontNameOf(t, "10")
	if errs10 != nil {
		t.Fatalf("10pt: errors %q, want none", errs10)
	}
	name10 = texFontName(name10)
	rows := 0
	for line := range strings.SplitSeq(strings.TrimRight(string(raw), "\n"), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			t.Fatalf("golden line %q: %d fields, want 4", line, len(f))
		}
		rows++
		size, sp, wantErrs := f[0], f[2], f[3]
		name, got := fontNameOf(t, size)
		name = texFontName(name)
		var want []string
		if wantErrs != "" {
			want = strings.Split(wantErrs, " | ")
		}
		if !slices.Equal(got, want) {
			t.Errorf("size %s: errors %q, pdflatex %q", size, got, want)
		}
		// Where pdflatex fell back to 10pt (655360sp) the engine must load what a plain
		// \fontsize{10} loads; the face differs from pdflatex's cmr10 when the font is not
		// found (a known gap, see checkFontSize). Otherwise the font is loaded at the size
		// asked for, floored to 1pt (the other known gap).
		// f[1] is pdflatex's \fontname of the font it loaded: NFSS picks the DESIGN for
		// the size asked for (ec-lmr17 for 2048 to 16383pt, ec-lmr5 for 0) and tex.web
		// §1259 then replaces only the at size, by 10pt.
		wantDesign, _, _ := strings.Cut(f[1], " ")
		gotDesign, _, _ := strings.Cut(name, " ")
		switch {
		case wantDesign == "cmr10":
			// Narrowed rows (16384, 20000, -5): LaTeX's "Font ... not found" recovery
			// falls back to its default face cmr10; the engine keeps the current face at
			// 10pt (a known gap, see checkFontSize). Only the size is compared.
			if name != name10 {
				t.Errorf("size %s: %s, want the 10pt font %s (golden: %s)", size, name, name10, f[1])
			}
		case sp == "1":
			// Narrowed rows (0.00001, 0.000008): pdflatex loads 1sp, doFontSizeAt floors
			// to 1pt (known gap). The design is still compared.
			if gotDesign != wantDesign {
				t.Errorf("size %s: design %s, pdflatex %s", size, gotDesign, wantDesign)
			}
		default:
			if name != f[1] {
				t.Errorf("size %s: font %q, pdflatex %q", size, name, f[1])
			}
		}
	}
	if rows != 13 {
		t.Fatalf("golden has %d rows, want 13: the table this test was written against", rows)
	}
}

// TestFontSizeJudgedInSp: scan_dimen rounds to sp before tex.web §1259 judges the size, so
// -0.000001pt is 0sp and "Improper `at' size", not LaTeX's "Font ... not found" that -5pt
// gets (tectonic 0.17.0, T1/lmr: "! Improper `at' size (0.0pt), replaced by 10pt.").
func TestFontSizeJudgedInSp(t *testing.T) {
	_, errs := fontNameOf(t, "-0.000001")
	want := []string{"Improper `at' size (0.0pt), replaced by 10pt"}
	if !slices.Equal(errs, want) {
		t.Fatalf("-0.000001pt: errors %q, want %q", errs, want)
	}
	if _, errs := fontNameOf(t, "-5"); len(errs) != 1 || !strings.Contains(errs[0], "not found") {
		t.Fatalf("-5pt: errors %q, want one \"not found\"", errs)
	}
}

// TestFontSizeReplacedByTenIsAbsolute: "replaced by 10pt" is TeX's own 10pt, not a table entry
// to scale by Options.Size, so a 12pt class loads it at 10pt while \fontsize{10} follows the
// class (tex.web §1259).
func TestFontSizeReplacedByTenIsAbsolute(t *testing.T) {
	name := func(size string) string {
		e, err := compile([]byte(`\documentclass{article}\begin{document}`+
			`{\fontsize{`+size+`}{12}\selectfont\typeout{ZZV=\fontname\font}}x\end{document}`),
			Options{Lenient: true, Size: 12})
		if err != nil {
			t.Fatal(err)
		}
		m := e.Diagnostics().Messages
		_, rest, _ := strings.Cut(m, "ZZV=")
		line, _, _ := strings.Cut(rest, "\n")
		return strings.TrimSpace(line)
	}
	if got := name("3000"); !strings.HasSuffix(got, " at 10.0pt") {
		t.Errorf("size 3000 in a 12pt class: %s, want the replacement loaded at an absolute 10.0pt", got)
	}
	if got := name("10"); strings.HasSuffix(got, " at 10.0pt") {
		t.Errorf("size 10 in a 12pt class: %s, want a size that follows the class", got)
	}
}

// TestFontSizeErrorsAreTheControl proves the comparison above can fail: a size that
// loads cleanly records no error and keeps its own size, not the 10pt font.
func TestFontSizeErrorsAreTheControl(t *testing.T) {
	name10, _ := fontNameOf(t, "10")
	name, errs := fontNameOf(t, "20")
	if errs != nil {
		t.Fatalf("20pt: errors %q, want none", errs)
	}
	if name == name10 || !strings.HasSuffix(name, " at 20.0pt") {
		t.Fatalf("20pt: %s, want a font at 20.0pt, not the 10pt font %s", name, name10)
	}
}

// TestFontSizeUnreadKeepsTheFont: a size parsePtArg refuses (em depends on a font,
// see parsePtArg) leaves the font as it was and records no error. Without the !ok
// guard in doFontSizeAt the unread size would reach checkFontSize as 0 and be
// reported as an improper size the document never asked for.
func TestFontSizeUnreadKeepsTheFont(t *testing.T) {
	name10, _ := fontNameOf(t, "10")
	name, errs := fontNameOf(t, "12em")
	if errs != nil {
		t.Fatalf("12em: errors %q, want none: the size was not read", errs)
	}
	if name != name10 {
		t.Fatalf("12em: %s, want the font unchanged, %s", name, name10)
	}
}

// TestFontSizeNotANumber: strconv reads NaN and Inf, TeX reads a letter where a number
// belongs (tex.web §448, §459), so the size becomes 0 and then improper.
func TestFontSizeNotANumber(t *testing.T) {
	want := []string{"Missing number, treated as zero", "Illegal unit of measure (pt inserted)",
		"Improper `at' size (0.0pt), replaced by 10pt"}
	for _, s := range []string{"NaN", "Inf", "-Inf"} {
		if _, errs := fontNameOf(t, s); !slices.Equal(errs, want) {
			t.Errorf("size %s: errors %q, want %q", s, errs, want)
		}
	}
}
