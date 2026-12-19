package engine

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// \fontdimen 1 to 7 and the italic correction of the text faces, against
// pdflatex (lmodern, T1). Each row is one selection; the golden holds what a
// real pdflatex printed, so CI needs no TeX Live. The engine reads the same
// numbers from the TFM that pdflatex loaded (tfm_face.go), never from the
// OpenType outline.
//
// NFSS_DIMEN_PDFLATEX=<pdflatex binary> regenerates the golden first and
// NFSS_DIMEN_GOLDEN_OUT moves it (a run on another host).
const dimenGoldenPath = "testdata/tfm_fontdimen_pdflatex.golden"

type dimenRow struct{ name, sw, size string }

func dimenRows() []dimenRow {
	var rows []dimenRow
	for _, sw := range []struct{ n, s string }{
		{"rm", `\rmfamily`}, {"it", `\itshape`}, {"sl", `\slshape`},
		{"bf", `\bfseries`}, {"sf", `\sffamily`}, {"tt", `\ttfamily`}, {"sfbf", `\sffamily\bfseries`},
	} {
		for _, sz := range []string{"7", "9", "10", "10.95", "12", "17.28"} {
			rows = append(rows, dimenRow{sw.n + " " + sz, sw.s, sz})
		}
	}
	return rows
}

// dimenDoc is the body both programs run. The italic correction of a character
// is the width \/ adds: wd{c\/} - wd{c}. Output is one \typeout line per row,
// "ROW:name|d1|...|d7|ic(f)|ic(A)|ic(T)|ic(1)|ic(W)" in TeX's own print_scaled.
func dimenDoc(rows []dimenRow) string {
	var b strings.Builder
	b.WriteString(`\makeatletter\scrollmode` + "\n")
	// The family switch comes AFTER \fontsize\selectfont: the engine's
	// \ttfamily is `\tt` (classkernel.go:603), which does not set \f@family, so
	// a later \selectfont puts the roman family back. A separate defect, kept
	// out of this stage; the order below is what both programs agree on.
	// \setbox is not expandable, so the italic corrections are accumulated
	// with \xdef (assignments) and typed afterwards.
	b.WriteString(`\def\ICof#1{\setbox0\hbox{#1}\dimen1=\wd0 \setbox0\hbox{#1\/}\dimen0=\wd0 \advance\dimen0-\dimen1 ` +
		`\xdef\acc{\acc|\the\dimen0}}` + "\n")
	for _, r := range rows {
		fmt.Fprintf(&b, `{\normalfont\fontsize{%s}{12}\selectfont%s\xdef\acc{%s|`+
			`\the\fontdimen1\font|\the\fontdimen2\font|\the\fontdimen3\font|\the\fontdimen4\font|`+
			`\the\fontdimen5\font|\the\fontdimen6\font|\the\fontdimen7\font}`+
			`\ICof f\ICof A\ICof T\ICof 1\ICof W\typeout{ROW:\acc}}`+"\n", r.size, r.sw, r.name)
	}
	return b.String()
}

func dimenGoldenFile() string {
	if p := os.Getenv("NFSS_DIMEN_GOLDEN_OUT"); p != "" {
		return p
	}
	return dimenGoldenPath
}

func regenDimenGolden(t *testing.T, bin string, rows []dimenRow) {
	t.Helper()
	doc := `\documentclass{article}\usepackage{lmodern}\usepackage[T1]{fontenc}\begin{document}` + "\n" + dimenDoc(rows) + `\end{document}` + "\n"
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/n.tex", []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "-interaction=nonstopmode", "-halt-on-error=0", "n.tex")
	cmd.Dir = dir
	// The log wraps at 79 columns; a row is longer, so lift the limit.
	cmd.Env = append(os.Environ(), "max_print_line=10000", "error_line=254", "half_error_line=238")
	_ = cmd.Run()
	logb, err := os.ReadFile(dir + "/n.log")
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	n := 0
	for _, ln := range strings.Split(string(logb), "\n") {
		if strings.HasPrefix(ln, "ROW:") {
			out.WriteString(strings.TrimSpace(ln[4:]) + "\n")
			n++
		}
	}
	if n != len(rows) {
		t.Fatalf("pdflatex printed %d rows, want %d", n, len(rows))
	}
	dest := dimenGoldenFile()
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte(out.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// engineDimenRows runs the same body through the engine and returns its ROW
// lines (the engine's \typeout goes through the message stream).
func engineDimenRows(t *testing.T, rows []dimenRow) []string {
	t.Helper()
	got := say(t, dimenDoc(rows))
	var out []string
	// \message output arrives as one string, messages joined by a space.
	for _, part := range strings.Split(got, "ROW:")[1:] {
		out = append(out, strings.TrimSpace(part))
	}
	return out
}

// dimenProblems compares engine rows with the golden, one message per
// differing field. Split out so a test can hand it rows that must fail.
func dimenProblems(golden, engine []string) []string {
	var out []string
	if len(golden) != len(engine) {
		return []string{fmt.Sprintf("golden has %d rows, engine %d", len(golden), len(engine))}
	}
	names := []string{"name", "fontdimen1", "fontdimen2", "fontdimen3", "fontdimen4", "fontdimen5", "fontdimen6", "fontdimen7", "ic(f)", "ic(A)", "ic(T)", "ic(1)", "ic(W)"}
	for i := range golden {
		g, e := strings.Split(golden[i], "|"), strings.Split(engine[i], "|")
		if len(g) != len(names) || len(e) != len(names) {
			out = append(out, fmt.Sprintf("row %d: shapes differ: %q vs %q", i, golden[i], engine[i]))
			continue
		}
		for j := range g {
			if g[j] != e[j] {
				out = append(out, fmt.Sprintf("%s %s: pdflatex %s, engine %s", g[0], names[j], g[j], e[j]))
			}
		}
	}
	return out
}

func readDimenGolden(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(dimenGoldenFile())
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
}

func TestFontdimenAndItalicAgainstPdflatex(t *testing.T) {
	rows := dimenRows()
	if bin := os.Getenv("NFSS_DIMEN_PDFLATEX"); bin != "" {
		regenDimenGolden(t, bin, rows)
	}
	golden := readDimenGolden(t)
	problems := dimenProblems(golden, engineDimenRows(t, rows))
	for _, p := range problems {
		t.Error(p)
	}
	t.Logf("%d rows compared, %d fields differ", len(rows), len(problems))
}

// The oracle must be able to fail: a changed value in any field is reported.
func TestFontdimenOracleCanFail(t *testing.T) {
	golden := readDimenGolden(t)
	for j := 1; j <= 12; j++ {
		bad := append([]string(nil), golden...)
		f := strings.Split(bad[0], "|")
		f[j] += "1"
		bad[0] = strings.Join(f, "|")
		if p := dimenProblems(golden, bad); len(p) != 1 {
			t.Errorf("field %d changed: %d problems, want 1", j, len(p))
		}
	}
}

// The T1 and OT1 TFMs of a design agree exactly on \fontdimen 1 to 7 and to
// within 1000 sp on the italic correction of the ASCII letters and digits,
// which is why tfmItalic answers for those only and tfm_face.go links to the
// T1 file.
func TestTFMT1AndOT1AgreeOnWhatTheEngineReads(t *testing.T) {
	for _, stem := range []string{"lmr5", "lmr9", "lmr10", "lmr17", "lmri10", "lmri7", "lmbx10", "lmro10", "lmss10", "lmsso10", "lmtt10", "lmtt8"} {
		ec, err := loadTFM("ec-" + stem)
		if err != nil {
			t.Fatal(err)
		}
		rm, err := loadTFM("rm-" + stem)
		if err != nil {
			t.Fatal(err)
		}
		a, _ := ec.ScaleDesign()
		b, _ := rm.ScaleDesign()
		for n := 1; n <= 7; n++ {
			if a.Param(n) != b.Param(n) {
				t.Errorf("%s \\fontdimen%d: T1 %d, OT1 %d", stem, n, a.Param(n), b.Param(n))
			}
		}
		for c := 0; c < 128; c++ {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9') {
				continue
			}
			// Not equal: the two LM encodings round the glyph differently, by
			// at most a few hundred sp (measured). The engine has no encoding
			// concept and links the T1 file, the oracle's own (\usepackage[T1]).
			d := a.Italic(c) - b.Italic(c)
			if d < 0 {
				d = -d
			}
			if d > 1000 {
				t.Errorf("%s italic of %c: T1 %d, OT1 %d (more than 1000 sp apart)", stem, c, a.Italic(c), b.Italic(c))
			}
		}
	}
}

func TestLMTFMName(t *testing.T) {
	for in, want := range map[string]string{
		"lmroman9-regular": "ec-lmr9", "lmroman10-italic": "ec-lmri10", "lmroman12-bold": "ec-lmbx12",
		"lmromanslant17-regular": "ec-lmro17", "lmmono8-regular": "ec-lmtt8", "lmsans10-boldoblique": "ec-lmssbo10",
		"": "", "lmroman-regular": "", "dejavu": "", "lmroman10-unknown": "",
	} {
		if got := lmTFMName(in); got != want {
			t.Errorf("lmTFMName(%q) = %q, want %q", in, got, want)
		}
	}
	// Every name the optical tables can produce must have its TFM.
	for _, fam := range []opticalFamily{lmRomanRegularSizes, lmRomanBoldSizes, lmRomanItalicSizes, lmRomanSlantSizes, lmMonoSizes, lmSansSizes, lmSansObliqueSizes, lmSansBoldSizes, lmSansBoldObliqueSizes} {
		for _, e := range fam {
			n := lmTFMName(e.name)
			if n == "" {
				t.Errorf("%s has no TFM name", e.name)
			} else if _, err := loadTFM(n); err != nil {
				t.Errorf("%s -> %s: %v", e.name, n, err)
			}
		}
	}
}
