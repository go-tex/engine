// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"os"
	"slices"
	"strconv"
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

func TestFontSizeErrorsMatchPdflatex(t *testing.T) {
	raw, err := os.ReadFile("testdata/nfss_improper_pdflatex.golden")
	if err != nil {
		t.Fatal(err)
	}
	name10, errs10 := fontNameOf(t, "10")
	if errs10 != nil {
		t.Fatalf("10pt: errors %q, want none", errs10)
	}
	rows := 0
	for line := range strings.SplitSeq(strings.TrimRight(string(raw), "\n"), "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 4 {
			t.Fatalf("golden line %q: %d fields, want 4", line, len(f))
		}
		rows++
		size, sp, wantErrs := f[0], f[2], f[3]
		name, got := fontNameOf(t, size)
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
		if sp == "655360" {
			if name != name10 {
				t.Errorf("size %s: %s, want the 10pt font %s", size, name, name10)
			}
			continue
		}
		v, err := strconv.ParseFloat(size, 64)
		if err != nil {
			t.Fatal(err)
		}
		if at := " at " + formatPt(ptToSP(max(v, 1))); !strings.HasSuffix(name, at) {
			t.Errorf("size %s: %s, want a font loaded%s", size, name, at)
		}
	}
	if rows != 13 {
		t.Fatalf("golden has %d rows, want 13: the table this test was written against", rows)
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
