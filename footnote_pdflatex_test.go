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

// Where the first footnote of a page breaks the page, against pdflatex.
//
// tex.web §1009 ("Create a page insertion node") charges \skip\footins in three
// places on the first insert of a page: its width off page_goal, its stretch into
// page_so_far[2+order], its SHRINK into page_shrink. A page that overshoots the
// lowered goal by less than the shrink is accepted (§1005, badness of the shrink
// ratio); without the skip's shrink the same page is awful_bad and the break falls
// one line earlier.
//
// The document: article 10pt, \parindent=\parskip=0, a column of 10pt rules (12pt
// baselines), a footnote holding a 24pt rule (4pt deep, so the note is 24pt
// tall whatever \footnotesep's strut is) on the first, and a \vskip of x pt before
// line 43. \skip\footins is 9pt plus 4pt minus 2pt, so the goal is 550-9-24=517 and
// the page can shrink by 2pt: page_total at line 43 is 514+x, x=2 fits, x=4 overshoots
// by 1pt (inside the shrink), x=7 by 4pt (beyond it). Without §1009's shrink the
// middle row breaks one line early.
//
// Each row of the golden is  name <TAB> lines on page 1 <TAB> the fire line of
// \tracingpages. FOOTNOTE_PDFLATEX=<pdflatex binary> regenerates it and logs it,
// FOOTNOTE_GOLDEN_OUT moves it. The committed golden is pdfTeX of TeX Live 2025/dev/Debian on
// the offload host (version line in the golden's header).
const footnoteGoldenPath = "testdata/footnote_break_pdflatex.golden"

var footnoteRows = []struct {
	name string
	x    float64 // height of the 44th line, in pt
}{
	{"fits-under-goal", 2},
	{"over-goal-within-shrink", 4},
	{"over-goal-beyond-shrink", 7},
}

func footnoteBreakDoc(x float64) string {
	var b strings.Builder
	b.WriteString("\\documentclass{article}\\setlength{\\parindent}{0pt}\\setlength{\\parskip}{0pt}\n" +
		"\\tracingpages=1 \\tracingonline=1\n\\begin{document}\n")
	for i := 1; i <= 47; i++ {
		// \baselineskip evens out a taller line, so the extra height is a \vskip
		// (glue, a legal break, where a kern would need the glue after it) between lines 42 and 43: page_total at line 43 is 514 + x.
		if i == 43 {
			fmt.Fprintf(&b, "\\vskip%spt\n", strconv.FormatFloat(x, 'f', -1, 64))
		}
		// A 24pt rule (4pt deep) makes the note's height independent of
		// \footnotesep's strut and the mark: goal = 550 - 9 - 24 = 517.
		note := ""
		if i == 1 {
			note = "\\footnote{\\rule[-4pt]{1pt}{24pt}}"
		}
		fmt.Fprintf(&b, "\\rule{1pt}{10pt}%s\\par\n", note)
	}
	b.WriteString("\\end{document}\n")
	return b.String()
}

// pdflatexFirstPageFire returns the number of breakpoints up to and including the
// one TeX chose for page 1 (the last "#"), and that trace line.
func pdflatexFirstPageFire(log string) (int, string, error) {
	lines := strings.Split(log, "\n")
	goals := 0
	k, best := 0, ""
	bestK := 0
	for _, ln := range lines {
		switch {
		case strings.HasPrefix(ln, "%% goal height="):
			goals++
			if goals == 2 {
				if bestK == 0 {
					return 0, "", fmt.Errorf("no # line on page 1")
				}
				return bestK, best, nil
			}
		case goals == 1 && strings.HasPrefix(ln, "% t=") && !strings.HasPrefix(ln, "% t=0.0 "):
			// The breakpoint at t=0.0 is before the first line; the one after the
			// k-th line is the k-th of the others.
			k++
			if strings.HasSuffix(ln, "#") {
				bestK, best = k, ln
			}
		}
	}
	return 0, "", fmt.Errorf("log has %d page goals, want 2", goals)
}

func regenFootnoteGolden(t *testing.T, bin string) {
	t.Helper()
	var out strings.Builder
	ver, _ := exec.Command(bin, "--version").Output()
	first, _, _ := strings.Cut(string(ver), "\n")
	fmt.Fprintf(&out, "# %s\n", first)
	for _, r := range footnoteRows {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "fn.tex"), []byte(footnoteBreakDoc(r.x)), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, "-interaction=nonstopmode", "fn.tex")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "max_print_line=10000")
		_ = cmd.Run()
		logb, err := os.ReadFile(filepath.Join(dir, "fn.log"))
		if err != nil {
			t.Fatal(err)
		}
		k, fire, err := pdflatexFirstPageFire(string(logb))
		if err != nil {
			t.Logf("log:\n%.6000s", logb)
			t.Fatalf("%s: %v", r.name, err)
		}
		fmt.Fprintf(&out, "%s\t%d\t%s\n", r.name, k, strings.TrimSpace(fire))
	}
	t.Logf("golden:\n%s", out.String())
	dest := footnoteGoldenPath
	if p := os.Getenv("FOOTNOTE_GOLDEN_OUT"); p != "" {
		dest = p
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte(out.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFootnoteGolden(t *testing.T) map[string]int {
	t.Helper()
	path := footnoteGoldenPath
	if p := os.Getenv("FOOTNOTE_GOLDEN_OUT"); p != "" {
		path = p
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{}
	for _, ln := range strings.Split(string(data), "\n") {
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		cols := strings.SplitN(ln, "\t", 3)
		if len(cols) != 3 {
			t.Fatalf("golden line %q", ln)
		}
		n, err := strconv.Atoi(cols[1])
		if err != nil {
			t.Fatalf("golden line %q: %v", ln, err)
		}
		want[cols[0]] = n
	}
	if len(want) != len(footnoteRows) {
		t.Fatalf("golden has %d rows, want %d", len(want), len(footnoteRows))
	}
	return want
}

// pageRuleCount counts the 1pt-wide rules of page 0 — the document's lines.
func pageRuleCount(list []node) int {
	n := 0
	for _, c := range list {
		switch v := c.(type) {
		case ruleNode:
			if v.width == unity && v.height == 10*unity { // not the note's 20pt rule
				n++
			}
		case *boxNode:
			n += pageRuleCount(v.list)
		}
	}
	return n
}

func TestFootnoteSkipShrinkMovesThePageBreakLikePdflatex(t *testing.T) {
	if bin := os.Getenv("FOOTNOTE_PDFLATEX"); bin != "" {
		regenFootnoteGolden(t, bin)
	}
	want := readFootnoteGolden(t)
	for _, r := range footnoteRows {
		e, err := buildEngine(Options{Lenient: true}, true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.Run(footnoteBreakDoc(r.x)); err != nil {
			t.Fatalf("%s: %v", r.name, err)
		}
		pages := e.Pages()
		if len(pages) < 2 {
			t.Fatalf("%s: %d pages", r.name, len(pages))
		}
		if got := pageRuleCount(pages[0].list); got != want[r.name] {
			t.Errorf("%s: page 1 holds %d lines, pdflatex %d", r.name, got, want[r.name])
		}
	}
}

// The oracle must be able to fail: the rows must not all break at the same line.
func TestFootnoteGoldenHasBothOutcomes(t *testing.T) {
	seen := map[int]bool{}
	for _, n := range readFootnoteGolden(t) {
		seen[n] = true
	}
	if len(seen) < 2 {
		t.Errorf("golden rows all break at the same line: %v", seen)
	}
}
