// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func parseFile(t *testing.T, name string) *Trace {
	t.Helper()
	f, err := os.Open("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tr, err := Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

func TestParsePages(t *testing.T) {
	tr := parseFile(t, "ref.log")
	if len(tr.Pages) != 1 {
		t.Fatalf("pages = %d, want 1", len(tr.Pages))
	}
	p := tr.Pages[0]
	if p.Goal != "592.0" || p.MaxDepth != "4.0" || len(p.Lines) != 3 {
		t.Fatalf("page = %+v", p)
	}
	if l := p.Lines[1]; l.T != "22.0 plus 1.0 minus 0.5" || l.B != "3" || l.P != "-5" || l.C != "*" || l.Best {
		t.Errorf("line 2 = %+v", l)
	}
	if l := p.Lines[0]; !l.Best || l.C != "100000" {
		t.Errorf("line 1 = %+v", l)
	}
}

func TestParseParagraphs(t *testing.T) {
	tr := parseFile(t, "para_ref.log")
	if len(tr.Paragraphs) != 2 {
		t.Fatalf("paragraphs = %d, want 2 (a @firstpass after a complete pass is a new paragraph)", len(tr.Paragraphs))
	}
	p := tr.Paragraphs[0]
	if len(p.Passes) != 2 || p.Passes[0].Name != "firstpass" || p.Passes[1].Name != "secondpass" {
		t.Fatalf("passes = %+v", p.Passes)
	}
	// the first pass is empty; the second holds two breaks
	bs := p.Passes[1].Breaks
	if len(bs) != 2 {
		t.Fatalf("breaks = %d, want 2: %+v", len(bs), bs)
	}
	if len(bs[0].Cands) != 2 || bs[0].Cands[1].Kind != `\discretionary` || bs[0].Cands[1].D != "2744" {
		t.Errorf("break 1 = %+v", bs[0])
	}
	if n := bs[0].Nodes[0]; !n.Hyphen || n.Line != 1 || n.Fit != 2 || n.T != 2744 || n.Prev != 0 {
		t.Errorf("node = %+v", n)
	}
	if got := chosen(p.Passes[1]); got != "1.2-/t=2744 2.2/t=2844" {
		t.Errorf("chosen = %q", got)
	}
}

func TestWrappedLineIsJoined(t *testing.T) {
	head := "@\\par via @@12 b=0 p=-10000 d="
	first := head + strings.Repeat("7", maxPrintLine-len(head))
	log := "@firstpass\n" + first + "\n" + "89\n@@13: line 4.2 t=5 -> @@12\n"
	tr, _ := Parse(strings.NewReader(log))
	if len(tr.Paragraphs) != 1 {
		t.Fatalf("paragraphs = %+v", tr.Paragraphs)
	}
	c := tr.Paragraphs[0].Passes[0].Breaks[0].Cands[0]
	if c.D != strings.Repeat("7", maxPrintLine-len(head))+"89" {
		t.Errorf("d = %q: the wrapped continuation was not joined", c.D)
	}
}

func TestDiffPagesFindsFirstDivergence(t *testing.T) {
	ref, ours := parseFile(t, "ref.log"), parseFile(t, "ours.log")
	ds := DiffPages(ref.Pages, ours.Pages)
	if len(ds) != 1 {
		t.Fatalf("divergences = %d: %+v", len(ds), ds)
	}
	d := ds[0]
	if d.Index != 1 || !strings.Contains(d.Where, "breakpoint 2") || !strings.Contains(d.Where, "(t)") {
		t.Errorf("where = %q", d.Where)
	}
	if !strings.Contains(d.Ref, "plus 1.0") || !strings.Contains(d.Ours, "plus 1.5") {
		t.Errorf("ref=%q ours=%q", d.Ref, d.Ours)
	}
}

func TestDiffPagesIdentical(t *testing.T) {
	ref := parseFile(t, "ref.log")
	if ds := DiffPages(ref.Pages, ref.Pages); len(ds) != 0 {
		t.Fatalf("identical logs diverge: %+v", ds)
	}
}

func TestDiffParagraphs(t *testing.T) {
	ref, ours := parseFile(t, "para_ref.log"), parseFile(t, "para_ours.log")
	ds := DiffParagraphs(ref.Paragraphs, ours.Paragraphs)
	// ours holds one paragraph, the reference's SECOND; paragraph 1 therefore
	// differs (ours has no @secondpass) and paragraph 2 is missing.
	if len(ds) != 2 || ds[0].Index != 1 || ds[1].Index != 2 || !strings.Contains(ds[1].Where, "ours has none") {
		t.Fatalf("divergences = %+v", ds)
	}
}

func TestRunExitCodes(t *testing.T) {
	var out, errb bytes.Buffer
	if c := run([]string{"testdata/ref.log", "testdata/ours.log"}, &out, &errb); c != 1 {
		t.Fatalf("exit = %d, want 1\n%s%s", c, out.String(), errb.String())
	}
	if !strings.Contains(out.String(), "page 1: first divergence at breakpoint 2 (t)") {
		t.Errorf("output:\n%s", out.String())
	}
	out.Reset()
	if c := run([]string{"testdata/ref.log", "testdata/ref.log"}, &out, &errb); c != 0 || !strings.Contains(out.String(), "no divergence") {
		t.Fatalf("exit = %d\n%s", c, out.String())
	}
	if c := run([]string{"testdata/missing.log", "testdata/ref.log"}, &out, &errb); c != 2 {
		t.Fatalf("missing file: exit = %d, want 2", c)
	}
	if c := run([]string{"one"}, &out, &errb); c != 2 {
		t.Fatalf("usage: exit = %d, want 2", c)
	}
}

func FuzzParse(f *testing.F) {
	for _, n := range []string{"ref.log", "ours.log", "para_ref.log", "para_ours.log"} {
		b, err := os.ReadFile("testdata/" + n)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(string(b))
	}
	f.Fuzz(func(t *testing.T, s string) {
		tr, err := Parse(strings.NewReader(s))
		if err != nil {
			return
		}
		// whatever it parsed must be comparable with itself without divergence
		if ds := DiffPages(tr.Pages, tr.Pages); len(ds) != 0 {
			t.Fatalf("self-diff of pages: %+v", ds)
		}
		if ds := DiffParagraphs(tr.Paragraphs, tr.Paragraphs); len(ds) != 0 {
			t.Fatalf("self-diff of paragraphs: %+v", ds)
		}
	})
}
