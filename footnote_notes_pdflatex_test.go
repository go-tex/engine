// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// How many lines each page holds when notes pile up, against pdflatex.
//
// Two things the page breaker charges for a note have to match what the page really
// holds (tex.web §1009: page_goal := page_goal - h - width(skip), h being the HEIGHT
// PLUS DEPTH of the vbox that will be inserted):
//
//   - a note is \rule\z@\footnotesep ... \@finalstrut\strutbox, so a one-line note is
//     6.65 + 2.85 = 9.5pt, not the 5.3pt of its text alone; and notes follow each
//     other with nothing between them (§1101: prev_depth := ignore_depth);
//   - \skip\footins is the document's own, whatever it holds: "0pt plus 1fil" is a
//     register that was SET, not one that was left alone.
//
// The document: article 10pt, parindent = parskip = 0, 100 rules 1pt x 10pt (12pt
// baselines, \write-1 marking each line's page in the log), notes on the lines named.
// The golden has one row per case:  name <TAB> lines per page.
// FOOTNOTE_PDFLATEX=<pdflatex binary> regenerates it, FOOTNOTE_NOTES_GOLDEN_OUT moves
// it; the committed one is pdfTeX of the offload host (version line in its header).
const footnoteNotesGoldenPath = "testdata/footnote_notes_pdflatex.golden"

const footnoteNoteText = "A short note of text."

var footnoteNotesRows = []struct {
	name  string
	pre   string
	notes map[int]string // line -> note body
	vskip map[int]string // line -> \vskip before it
}{
	{name: "six-text-notes", notes: map[int]string{1: footnoteNoteText, 5: footnoteNoteText, 10: footnoteNoteText,
		15: footnoteNoteText, 20: footnoteNoteText, 25: footnoteNoteText}},
	{name: "skip-fil-zero-width", pre: "\\skip\\footins=0pt plus 1fil\\relax",
		notes: map[int]string{1: "\\rule[-4pt]{2pt}{24pt}"}, vskip: map[int]string{43: "7pt"}},
	{name: "skip-explicit-zero", pre: "\\skip\\footins=0pt\\relax",
		notes: map[int]string{1: "\\rule[-4pt]{2pt}{24pt}"}, vskip: map[int]string{43: "7pt"}},
	{name: "skip-default", notes: map[int]string{1: "\\rule[-4pt]{2pt}{24pt}"}, vskip: map[int]string{43: "7pt"}},
}

func footnoteNotesDoc(pre string, notes, vskip map[int]string, mark bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\\documentclass{article}\\setlength{\\parindent}{0pt}\\setlength{\\parskip}{0pt}\n%s\n\\begin{document}\n", pre)
	for i := 1; i <= 100; i++ {
		if v, ok := vskip[i]; ok {
			fmt.Fprintf(&b, "\\vskip%s\n", v)
		}
		b.WriteString("\\rule{1pt}{10pt}")
		if mark {
			b.WriteString("\\write-1{@@L\\thepage}")
		}
		if n, ok := notes[i]; ok {
			fmt.Fprintf(&b, "\\footnote{%s}", n)
		}
		b.WriteString("\\par\n")
	}
	b.WriteString("\\end{document}\n")
	return b.String()
}

var footnoteNotesMark = regexp.MustCompile(`@@L(\d+)`)

func pdflatexLinesPerPage(log string) string {
	per := map[string]int{}
	var order []string
	for _, m := range footnoteNotesMark.FindAllStringSubmatch(log, -1) {
		if _, ok := per[m[1]]; !ok {
			order = append(order, m[1])
		}
		per[m[1]]++
	}
	var out []string
	for _, k := range order {
		out = append(out, fmt.Sprint(per[k]))
	}
	return strings.Join(out, " ")
}

func regenFootnoteNotesGolden(t *testing.T, bin string) {
	t.Helper()
	var out strings.Builder
	ver, _ := exec.Command(bin, "--version").Output()
	first, _, _ := strings.Cut(string(ver), "\n")
	fmt.Fprintf(&out, "# %s\n", first)
	for _, r := range footnoteNotesRows {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "fn.tex"), []byte(footnoteNotesDoc(r.pre, r.notes, r.vskip, true)), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(bin, "-interaction=nonstopmode", "fn.tex")
		cmd.Dir = dir
		_ = cmd.Run()
		logb, err := os.ReadFile(filepath.Join(dir, "fn.log"))
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&out, "%s\t%s\n", r.name, pdflatexLinesPerPage(string(logb)))
	}
	t.Logf("golden:\n%s", out.String())
	dest := footnoteNotesGoldenPath
	if p := os.Getenv("FOOTNOTE_NOTES_GOLDEN_OUT"); p != "" {
		dest = p
	}
	if err := os.WriteFile(dest, []byte(out.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFootnoteNotesGolden(t *testing.T) map[string]string {
	t.Helper()
	path := footnoteNotesGoldenPath
	if p := os.Getenv("FOOTNOTE_NOTES_GOLDEN_OUT"); p != "" {
		path = p
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for _, ln := range strings.Split(string(data), "\n") {
		// A Windows checkout may carry CRLF line ends (core.autocrlf):
		// the pinned page counts are the same, the "\r" is not data.
		ln = strings.TrimSuffix(ln, "\r")
		if ln == "" || strings.HasPrefix(ln, "#") {
			continue
		}
		name, pages, ok := strings.Cut(ln, "\t")
		if !ok {
			t.Fatalf("golden line %q", ln)
		}
		want[name] = pages
	}
	if len(want) != len(footnoteNotesRows) {
		t.Fatalf("golden has %d rows, want %d", len(want), len(footnoteNotesRows))
	}
	return want
}

func TestFootnoteNotesPageLinesMatchPdflatex(t *testing.T) {
	if bin := os.Getenv("FOOTNOTE_PDFLATEX"); bin != "" {
		regenFootnoteNotesGolden(t, bin)
	}
	want := readFootnoteNotesGolden(t)
	for _, r := range footnoteNotesRows {
		e, err := buildEngine(Options{Lenient: true}, true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.Run(footnoteNotesDoc(r.pre, r.notes, r.vskip, false)); err != nil {
			t.Fatalf("%s: %v", r.name, err)
		}
		var got []string
		for _, pg := range e.Pages() {
			got = append(got, fmt.Sprint(pageRuleCount(pg.list)))
		}
		if g := strings.Join(got, " "); g != want[r.name] {
			t.Errorf("%s: lines per page [%s], pdflatex [%s]", r.name, g, want[r.name])
		}
	}
}

// The oracle must be able to fail: the rows must not all paginate alike.
func TestFootnoteNotesGoldenRowsDiffer(t *testing.T) {
	seen := map[string]bool{}
	for _, v := range readFootnoteNotesGolden(t) {
		seen[v] = true
	}
	if len(seen) < 3 {
		t.Errorf("golden rows paginate alike: %v", seen)
	}
}

// The box the page is packed into must be able to use the glue the breaker credited:
// findPageBreak lets a page shrink by \skip\footins's shrink (§1009), so the packed
// text block has to carry that glue and reach \vsize exactly, not overflow it with
// glue_sign normal. Default 10pt article, a note 24pt tall, a 4pt \vskip before line
// 43: natural height 551.66pt against \vsize 550pt.
func TestFootnotePageIsPackedWithTheBreakersGlue(t *testing.T) {
	notes := map[int]string{1: "\\rule[-4pt]{2pt}{24pt}"}
	e, err := buildEngine(Options{Lenient: true}, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Run(footnoteNotesDoc("", notes, map[int]string{43: "4pt"}, false)); err != nil {
		t.Fatal(err)
	}
	pg := e.Pages()[0]
	tb := pg
	var find func(b *boxNode) *boxNode
	find = func(b *boxNode) *boxNode {
		if b.textBlock {
			return b
		}
		for _, c := range b.list {
			if cb, ok := c.(*boxNode); ok {
				if r := find(cb); r != nil {
					return r
				}
			}
		}
		return nil
	}
	if r := find(pg); r != nil {
		tb = r
	}
	if got := pageRuleCount(pg.list); got != 43 {
		t.Fatalf("page 1 holds %d lines, want 43 (the break is the premise of the test)", got)
	}
	nat := vpackSP(tb.list, packNatural, 0)
	if nat.height <= e.vsize {
		t.Fatalf("natural height %d <= vsize %d: the page needs no shrink, the test proves nothing", nat.height, e.vsize)
	}
	if tb.height != e.vsize {
		t.Errorf("text block height = %d, want vsize %d", tb.height, e.vsize)
	}
	if tb.glueSign != 2 || tb.glueSet <= 0 || tb.glueSet > 1 { // 2: shrinking (stomach.go:142)
		t.Errorf("glue sign/set = %d/%v, want shrinking by a ratio in (0,1]", tb.glueSign, tb.glueSet)
	}
}
