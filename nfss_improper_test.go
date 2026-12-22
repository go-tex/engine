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
	"0", "-5", "0.00001", "0.000007", "0.000001", "0.000008",
}

// Sizes under 0.5 sp. latex.ltx:11033-11034 (\set@fontsize) assigns the
// argument to a dimen (\@defaultunits\@tempdimb#2pt, scan_dimen rounds to sp)
// and takes \f@size from \strip@pt of it (latex.ltx:10084), so 0.000007pt is
// the size "0" before TeX sees it and takes §1259's path; 0.000008pt rounds
// to 1 sp. Each size runs in its own document, because a font name already
// loaded draws no second error.

func improperGoldenFile() string {
	if p := os.Getenv("NFSS_IMPROPER_GOLDEN_OUT"); p != "" {
		return p
	}
	return improperGoldenPath
}

func regenImproperGolden(t *testing.T, bin string) {
	t.Helper()
	// One document per size: LaTeX loads a font once per \font@name
	// (latex.ltx:11095), so a second request for the same name, such as
	// 0.000007 after 0, draws no error.
	errs := map[int][]string{}
	rows := map[int]string{}
	for i, s := range improperSizes {
		doc := fmt.Sprintf("\\documentclass{article}\\begin{document}\n\\makeatletter\\scrollmode\n\\typeout{BEGIN:%d}\\normalfont\\fontencoding{T1}\\fontfamily{lmr}\\fontseries{m}\\fontshape{n}\\fontsize{%s}{12}\\selectfont\\typeout{ROW:\\fontname\\font|\\number\\dimexpr\\pdffontsize\\font\\relax}\n\\end{document}\n", i, s)
		dir := t.TempDir()
		if err := os.WriteFile(dir+"/n.tex", []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, "-interaction=nonstopmode", "-halt-on-error=0", "n.tex")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "max_print_line=10000", "error_line=254", "half_error_line=238")
		_ = cmd.Run()
		logb, err := os.ReadFile(dir + "/n.log")
		if err != nil {
			t.Fatal(err)
		}
		scanImproperLog(string(logb), errs, rows)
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

func scanImproperLog(log string, errs map[int][]string, rows map[int]string) {
	cur := -1
	for _, ln := range strings.Split(log, "\n") {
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

// A shape that lists exact sizes loads the nearest one (\try@size@substitution,
// ltfsstrc.dtx), and §1259 judges that size, not the one \fontsize asked for.
// Measured with tectonic 0.17.0 (\fontname\font, \f@size) for OT1/cmr/m/n:
//
//	\fontsize{0}     -> cmr5  at 5pt,     no error
//	\fontsize{4}     -> cmr5  at 5pt,     no error
//	\fontsize{11.5}  -> cmr12 at 12pt,    no error
//	\fontsize{3000}  -> cmr17 at 24.88pt, no error
func TestNFSSImproperJudgesTheLoadedSize(t *testing.T) {
	for _, c := range []struct {
		pt   float64
		file string
		at   int64
	}{
		{0, "cmr5", 5 * 65536},
		{4, "cmr5", 5 * 65536},
		{11.5, "cmr12", 12 * 65536},
		{3000, "cmr17", nfssSp(24.88)},
	} {
		f, ok := nfssSelect(nfssOT1, "cmr", "m", "n", c.pt)
		if !ok {
			t.Errorf("size %v: not selected", c.pt)
			continue
		}
		if f.File != c.file || f.AtSp != c.at || len(f.Errors) != 0 {
			t.Errorf("size %v: loads %s at %d sp, errors %v; tectonic: %s at %d sp, none", c.pt, f.File, f.AtSp, f.Errors, c.file, c.at)
		}
	}
}
