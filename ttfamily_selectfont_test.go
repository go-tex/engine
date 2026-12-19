package engine

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// \ttfamily sets \f@family, and \selectfont reads it back (latex.ltx:12522ff
// \normalfont, ltfssbas.dtx \selectfont), so a size command after it, or a
// series or a shape, stays typewriter. The engine's \ttfamily was `\tt` and
// \selectfont then put the roman family back.
//
// The golden holds what a real pdflatex (lmodern, T1) loads for each switch:
//
//	switch <TAB> \fontname
//
// and the test compares the FAMILY (the lmtt, lmr, lmss prefix of the TFM name
// against the lmmono, lmroman, lmsans prefix of the OTF name); sizes and the
// shapes the engine has no face for are not asserted.
// TTFAMILY_PDFLATEX=<pdflatex binary> regenerates it, TTFAMILY_GOLDEN_OUT moves it.
const ttGoldenPath = "testdata/ttfamily_selectfont_pdflatex.golden"

var ttSwitches = []string{
	`\ttfamily\fontsize{9}{11}\selectfont`,
	`\ttfamily\selectfont`,
	`\ttfamily\small`,
	`\ttfamily\bfseries\fontsize{9}{11}\selectfont`,
	`\bfseries\ttfamily\fontsize{9}{11}\selectfont`,
	`\ttfamily\itshape\selectfont`,
	`\ttfamily\rmfamily\fontsize{9}{11}\selectfont`,
	`\ttfamily\sffamily\fontsize{9}{11}\selectfont`,
	`\sffamily\ttfamily\fontsize{12}{14}\selectfont`,
	`\rmfamily\fontsize{9}{11}\selectfont`,
	`\sffamily\fontsize{9}{11}\selectfont`,
	`\ttfamily\normalfont\fontsize{9}{11}\selectfont`,
}

func ttGoldenFile() string {
	if p := os.Getenv("TTFAMILY_GOLDEN_OUT"); p != "" {
		return p
	}
	return ttGoldenPath
}

func regenTTGolden(t *testing.T, bin string) {
	t.Helper()
	var b strings.Builder
	b.WriteString("\\documentclass{article}\\usepackage{lmodern}\\usepackage[T1]{fontenc}\\begin{document}\n\\makeatletter\\scrollmode\n")
	for i, s := range ttSwitches {
		fmt.Fprintf(&b, "{\\normalfont%s\\typeout{ROW:%d|\\fontname\\font}}\n", s, i)
	}
	b.WriteString("\\end{document}\n")
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/n.tex", []byte(b.String()), 0o644); err != nil {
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
	got := map[string]string{}
	for _, ln := range strings.Split(string(logb), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimRight(ln, "\r"), "ROW:"); ok {
			k, v, _ := strings.Cut(rest, "|")
			got[k] = v
		}
	}
	var out strings.Builder
	for i, s := range ttSwitches {
		v, ok := got[fmt.Sprint(i)]
		if !ok {
			t.Fatalf("switch %s: pdflatex printed no row", s)
		}
		fmt.Fprintf(&out, "%s\t%s\n", s, v)
	}
	if err := os.WriteFile(ttGoldenFile(), []byte(out.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ttFamilyOf names the family of a pdflatex TFM name ("ec-lmtt9 at 9.0pt") or of
// the engine's OTF name ("lmmono9-regular").
func ttFamilyOf(name string) string {
	name = strings.TrimPrefix(name, "ec-")
	switch {
	case strings.HasPrefix(name, "lmtt"), strings.HasPrefix(name, "lmtk"), strings.HasPrefix(name, "lmmono"):
		return "tt"
	case strings.HasPrefix(name, "lmss"), strings.HasPrefix(name, "lmsans"):
		return "sf"
	case strings.HasPrefix(name, "lmr"), strings.HasPrefix(name, "lmroman"):
		return "rm"
	}
	return "?" + name
}

func ttProblems(lines []string, fontname func(sw string) string) ([]string, error) {
	if len(lines) != len(ttSwitches) {
		return nil, fmt.Errorf("golden has %d rows, want %d", len(lines), len(ttSwitches))
	}
	var out []string
	for i, s := range ttSwitches {
		sw, name, ok := strings.Cut(lines[i], "\t")
		if !ok || sw != s {
			return nil, fmt.Errorf("golden row %d is %q", i, lines[i])
		}
		want, got := ttFamilyOf(name), ttFamilyOf(fontname(s))
		if want != got {
			out = append(out, fmt.Sprintf("%s: engine is %s (%s), pdflatex %s (%s)", s, got, fontname(s), want, name))
		}
	}
	return out, nil
}

func ttEngineFontname(t *testing.T) func(string) string {
	return func(sw string) string {
		return strings.TrimSpace(say(t, `{\normalfont`+sw+`\message{\fontname\font}}`))
	}
}

func TestTTFamilyKeepsFamilyAcrossSelectfontAgainstPdflatex(t *testing.T) {
	if bin := os.Getenv("TTFAMILY_PDFLATEX"); bin != "" {
		regenTTGolden(t, bin)
	}
	data, err := os.ReadFile(ttGoldenFile())
	if err != nil {
		t.Fatal(err)
	}
	problems, err := ttProblems(strings.Split(strings.TrimSuffix(string(data), "\n"), "\n"), ttEngineFontname(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
}

// The oracle must be able to fail: an engine whose \selectfont forgets the
// typewriter, as before, is caught.
func TestTTFamilyOracleCanFail(t *testing.T) {
	data, err := os.ReadFile(ttGoldenFile())
	if err != nil {
		t.Fatal(err)
	}
	roman := func(string) string { return "lmroman10-regular" }
	p, err := ttProblems(strings.Split(strings.TrimSuffix(string(data), "\n"), "\n"), roman)
	if err != nil || len(p) == 0 {
		t.Errorf("an all-roman engine: %d problems, err %v", len(p), err)
	}
}
