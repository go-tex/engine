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

// Improper `at' sizes, against pdflatex. tex.web §1259 (tex.web:23392-23402)
// reports the error and loads the font at 10pt; the golden records what a real
// pdflatex printed and loaded for each size, one line per size:
//
//	size <TAB> \fontname <TAB> \pdffontsize in sp <TAB> errors joined by " | "
//
// NFSS_IMPROPER_PDFLATEX=<pdflatex binary> regenerates it first,
// NFSS_IMPROPER_GOLDEN_OUT moves it (a run on another host).
const improperGoldenPath = "testdata/nfss_improper_pdflatex.golden"

var improperSizes = []string{
	"2047.99", "2048", "2049", "3000", "16383", "16384", "20000",
	"0", "-5", "0.00001",
}

// Sizes under 0.5 sp are not here: pdflatex printed no error and loaded 10pt
// for 0.000007pt, while 0 drew §1259's error; the cause (LaTeX's \fontsize, not
// tex.web) is not established, so the engine claims nothing about them.

func improperGoldenFile() string {
	if p := os.Getenv("NFSS_IMPROPER_GOLDEN_OUT"); p != "" {
		return p
	}
	return improperGoldenPath
}

func regenImproperGolden(t *testing.T, bin string) {
	t.Helper()
	var doc strings.Builder
	doc.WriteString("\\documentclass{article}\\begin{document}\n\\makeatletter\\scrollmode\n")
	for i, s := range improperSizes {
		fmt.Fprintf(&doc, "\\typeout{BEGIN:%d}\\normalfont\\fontencoding{T1}\\fontfamily{lmr}\\fontseries{m}\\fontshape{n}\\fontsize{%s}{12}\\selectfont\\typeout{ROW:\\fontname\\font|\\number\\dimexpr\\pdffontsize\\font\\relax}\n", i, s)
	}
	doc.WriteString("\\end{document}\n")
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/n.tex", []byte(doc.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "-interaction=nonstopmode", "-halt-on-error=0", "n.tex")
	cmd.Dir = dir
	_ = cmd.Run()
	logb, err := os.ReadFile(dir + "/n.log")
	if err != nil {
		t.Fatal(err)
	}
	errs := map[int][]string{}
	rows := map[int]string{}
	cur := -1
	for _, ln := range strings.Split(string(logb), "\n") {
		ln = strings.TrimRight(ln, "\r")
		switch {
		case strings.HasPrefix(ln, "BEGIN:"):
			cur, _ = strconv.Atoi(ln[6:])
		case strings.HasPrefix(ln, "ROW:"):
			rows[cur] = strings.TrimSpace(ln[4:])
		case strings.HasPrefix(ln, "! ") && cur >= 0:
			if _, done := rows[cur]; !done {
				errs[cur] = append(errs[cur], strings.TrimSuffix(ln[2:], "."))
			}
		}
	}
	var out strings.Builder
	for i, s := range improperSizes {
		name, sp, ok := strings.Cut(rows[i], "|")
		if !ok {
			t.Fatalf("size %s: no row in %q", s, rows[i])
		}
		fmt.Fprintf(&out, "%s\t%s\t%s\t%s\n", s, name, sp, strings.Join(errs[i], " | "))
	}
	dest := improperGoldenFile()
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte(out.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// improperProblems compares sel with the golden, one message per difference.
func improperProblems(lines []string, sel func(nfssEncoding, string, string, string, float64) (nfssFont, bool)) ([]string, error) {
	if len(lines) != len(improperSizes) {
		return nil, fmt.Errorf("golden has %d rows, want %d", len(lines), len(improperSizes))
	}
	var out []string
	for i, s := range improperSizes {
		cols := strings.Split(lines[i], "\t")
		if len(cols) != 4 || cols[0] != s {
			return nil, fmt.Errorf("golden row %d is %q", i, lines[i])
		}
		wantName, wantAt, err := pdflatexFont(cols[1], cols[2])
		if err != nil {
			return nil, fmt.Errorf("golden row %d: %v", i, err)
		}
		pt, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil, err
		}
		f, ok := sel(nfssT1, "lmr", "m", "n", pt)
		var problem string
		switch {
		case wantName == "cmr10":
			// LaTeX found no font for the size ("Font ... not found") and fell back
			// to its default: the selector says so by refusing.
			if ok {
				problem = fmt.Sprintf("engine loads %s, pdflatex fell back to cmr10", f.File)
			}
		case !ok:
			problem = "engine did not resolve it"
		case f.File != wantName:
			problem = fmt.Sprintf("engine loads %s, pdflatex %s", f.File, wantName)
		case wantAt >= 0 && f.AtSp != wantAt:
			problem = fmt.Sprintf("engine loads at %d sp, pdflatex at %d sp", f.AtSp, wantAt)
		case strings.Join(f.Errors, " | ") != cols[3]:
			problem = fmt.Sprintf("engine errors %q, pdflatex %q", strings.Join(f.Errors, " | "), cols[3])
		}
		if problem != "" {
			out = append(out, fmt.Sprintf("size %s: %s", s, problem))
		}
	}
	return out, nil
}

func readImproperGolden(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(improperGoldenFile())
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func TestNFSSImproperSizesAgainstPdflatex(t *testing.T) {
	if bin := os.Getenv("NFSS_IMPROPER_PDFLATEX"); bin != "" {
		regenImproperGolden(t, bin)
	}
	problems, err := improperProblems(readImproperGolden(t), nfssSelect)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
}

// The oracle must be able to fail.
func TestNFSSImproperOracleCanFail(t *testing.T) {
	lines := readImproperGolden(t)
	for name, sel := range map[string]func(nfssEncoding, string, string, string, float64) (nfssFont, bool){
		"refuses": func(nfssEncoding, string, string, string, float64) (nfssFont, bool) { return nfssFont{}, false },
		"no error": func(e nfssEncoding, f, s, h string, pt float64) (nfssFont, bool) {
			r, ok := nfssSelect(e, f, s, h, pt)
			r.Errors = nil
			return r, ok
		},
		"keeps size": func(e nfssEncoding, f, s, h string, pt float64) (nfssFont, bool) {
			r, ok := nfssSelect(e, f, s, h, pt)
			r.AtSp = nfssSp(pt)
			return r, ok
		},
	} {
		p, err := improperProblems(lines, sel)
		if err != nil || len(p) == 0 {
			t.Errorf("%s: %d problems, err %v", name, len(p), err)
		}
	}
}

// §103 print_scaled, on the values the §1259 message prints.
func TestNFSSPrintScaled(t *testing.T) {
	for _, c := range []struct {
		sp   int64
		want string
	}{
		{0, "0.0"}, {65536, "1.0"}, {-5 * 65536, "-5.0"}, {2049 * 65536, "2049.0"},
		{nfssMaxDim, "16383.99998"}, {1, "0.00002"}, {32768, "0.5"}, {655360, "10.0"},
	} {
		if got := nfssPrintScaled(c.sp); got != c.want {
			t.Errorf("print_scaled(%d) = %q, want %q", c.sp, got, c.want)
		}
	}
}
