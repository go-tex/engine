// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The italic correction a text command adds, against pdflatex.
//
// LaTeX's \maybe@ic@ (ltfntcmd) adds \/ only when the CURRENT font is upright:
//
//	\ifdim\fontdimen\@ne\font>\z@ \else ... \sw@slant \fi
//
// \check@icl runs after the command's own font switch, so on the left it is the
// inner font that is tested (\textup after italic text corrects the italic
// letter before it); \check@icr runs after the group, so on the right it is the
// outer font (\textit inside italic text adds nothing).
//
// \fontdimen1 is the slant, 0.25pt for cmti10. It used to be readable through
// \the only, so the \ifdim read 0 and \textit{f} inside italic text got a
// correction pdflatex does not add (go-tex/engine#1074 review).
//
// Each row measures one quantity the engine's glyph advances cannot disturb:
// the width of the line with the text command minus the width of the same line
// with a bare group, i.e. exactly the corrections \check@icl and \check@icr
// added. The golden records pdflatex's difference, one line per row:
//
//	name <TAB> difference
//
// ITALCORR_PDFLATEX=<pdflatex binary> regenerates it first and logs it,
// ITALCORR_GOLDEN_OUT moves it (a run on another host). The committed golden is
// pdflatex of TeX Live 2025/dev/Debian on the offload host, with lmodern. The
// first two rows are the review's; its third, \emph{out \emph{f} x}, also
// depends on \em turning a nested \emph upright, which \em here does not do
// (latex.go's \def\em{\it}), so textit-in-textit stands for it.
const italcorrGoldenPath = "testdata/italcorr_pdflatex.golden"

var italcorrRows = []struct{ name, with, without string }{
	// The outer font is italic: no correction after the group.
	{"it-textit-f", `\itshape a \textit{f} x`, `\itshape a {\itshape f} x`},
	{"it-textit-of", `\itshape a \textit{of} x`, `\itshape a {\itshape of} x`},
	{"textit-in-textit", `\textit{out \textit{f} x}`, `\textit{out {\itshape f} x}`},
	// The inner font is upright: the italic f before it is corrected.
	{"it-f-textup-x", `\itshape f\textup{x}`, `\itshape f{\upshape x}`},
	// The outer font is upright: the correction is made, unless "." follows.
	{"rm-textit-f-x", `a \textit{f} x`, `a {\itshape f} x`},
	{"rm-x-textit-f", `x\textit{f}`, `x{\itshape f}`},
	{"rm-textit-f-dot", `a \textit{f}.`, `a {\itshape f}.`},
}

func italcorrDoc() string {
	var b strings.Builder
	// lmodern: the engine reads Latin Modern's TFMs, and Computer Modern's
	// corrections differ (cmti10's f is 2.11945pt, Latin Modern's 1.7278pt).
	b.WriteString("\\documentclass{article}\\usepackage{lmodern}\\begin{document}\n")
	for _, r := range italcorrRows {
		fmt.Fprintf(&b, "\\setbox0\\hbox{%s}\\setbox2\\hbox{%s}\\typeout{ROW:%s|\\the\\wd0|\\the\\wd2}\n", r.with, r.without, r.name)
	}
	b.WriteString("\\end{document}\n")
	return b.String()
}

// italcorrDiffs reads the ROW lines of a log or of the engine's output and
// returns, per row, the width with the command minus the width without it.
func italcorrDiffs(out string) (map[string]float64, error) {
	got := map[string]float64{}
	// The engine's \typeout lines are not always separated by a newline, so the
	// rows are cut on their marker; a row ends at the first space.
	pieces := strings.Split(out, "ROW:")
	for _, piece := range pieces[1:] {
		row, _, _ := strings.Cut(strings.TrimSpace(piece), " ")
		row, _, _ = strings.Cut(row, "\n")
		cols := strings.Split(strings.TrimSpace(row), "|")
		if len(cols) != 3 {
			return nil, fmt.Errorf("row %q", row)
		}
		var w [2]float64
		for i, c := range cols[1:] {
			v, err := strconv.ParseFloat(strings.TrimSuffix(c, "pt"), 64)
			if err != nil {
				return nil, fmt.Errorf("row %q: %v", row, err)
			}
			w[i] = v
		}
		got[cols[0]] = w[0] - w[1]
	}
	return got, nil
}

func italcorrGoldenFile() string {
	if p := os.Getenv("ITALCORR_GOLDEN_OUT"); p != "" {
		return p
	}
	return italcorrGoldenPath
}

func regenItalcorrGolden(t *testing.T, bin string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ic.tex"), []byte(italcorrDoc()), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "-interaction=nonstopmode", "ic.tex")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "max_print_line=10000")
	_ = cmd.Run()
	logb, err := os.ReadFile(filepath.Join(dir, "ic.log"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := italcorrDiffs(string(logb))
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, r := range italcorrRows {
		d, ok := got[r.name]
		if !ok {
			t.Fatalf("pdflatex printed no row %s", r.name)
		}
		fmt.Fprintf(&out, "%s\t%.5f\n", r.name, d)
	}
	t.Logf("golden:\n%s", out.String())
	dest := italcorrGoldenFile()
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte(out.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func parseItalcorrGolden(data []byte) (map[string]float64, error) {
	want := map[string]float64{}
	for _, ln := range goldenLines(data) {
		name, v, ok := strings.Cut(ln, "\t")
		if !ok {
			return nil, fmt.Errorf("golden line %q", ln)
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return nil, fmt.Errorf("golden line %q: %v", ln, err)
		}
		want[name] = f
	}
	return want, nil
}

func readItalcorrGolden(t *testing.T) map[string]float64 {
	t.Helper()
	data, err := os.ReadFile(italcorrGoldenFile())
	if err != nil {
		t.Fatal(err)
	}
	want, err := parseItalcorrGolden(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(want) != len(italcorrRows) {
		t.Fatalf("golden has %d rows, want %d", len(want), len(italcorrRows))
	}
	return want
}

func TestItalicCorrectionDecisionAgainstPdflatex(t *testing.T) {
	if bin := os.Getenv("ITALCORR_PDFLATEX"); bin != "" {
		regenItalcorrGolden(t, bin)
	}
	want := readItalcorrGolden(t)
	e, err := compile([]byte(italcorrDoc()), Options{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := italcorrDiffs(e.out.String())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range italcorrRows {
		g, ok := got[r.name]
		if !ok {
			t.Errorf("%s: no row printed", r.name)
			continue
		}
		if d := g - want[r.name]; d > 0.005 || d < -0.005 {
			t.Errorf("%s: the text command adds %.5fpt, pdflatex %.5fpt", r.name, g, want[r.name])
		}
	}
}

// The oracle must be able to fail: pdflatex adds no correction in some rows and
// one in others, so an engine that always or never corrects fails a row.
func TestItalicCorrectionGoldenHasBothOutcomes(t *testing.T) {
	var zero, some int
	for _, v := range readItalcorrGolden(t) {
		if v > -0.005 && v < 0.005 {
			zero++
		} else {
			some++
		}
	}
	if zero == 0 || some == 0 {
		t.Errorf("golden: %d rows without a correction, %d with one", zero, some)
	}
}

// \fontdimen is read where a <dimen> is wanted, not only after \the.
func TestFontDimenReadAsADimen(t *testing.T) {
	e, err := compile([]byte("\\documentclass{article}\\begin{document}\n"+
		"\\itshape\\dimen0=\\fontdimen1\\font\\typeout{SLANT:\\the\\dimen0}"+
		"\\ifdim\\fontdimen1\\font>0pt \\typeout{SLANTED}\\fi\n\\end{document}\n"), Options{})
	if err != nil {
		t.Fatal(err)
	}
	out := e.out.String()
	if !strings.Contains(out, "SLANT:0.25pt") || !strings.Contains(out, "SLANTED") {
		t.Errorf("\\fontdimen1 of italic read as a dimen: %q", out)
	}
}
