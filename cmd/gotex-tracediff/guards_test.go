// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDivergenceWriteNamesAnAbsentSide(t *testing.T) {
	var b bytes.Buffer
	Divergence{Kind: "page", Index: 3, Where: "breakpoint 1", Ours: "% t=1"}.write(&b)
	got := b.String()
	if !strings.Contains(got, "ref    (none)\n") || !strings.Contains(got, "ours   % t=1\n") {
		t.Fatalf("write:\n%s", got)
	}
	b.Reset()
	Divergence{Kind: "page", Index: 3, Where: "w", Ref: "r", Anchor: "abc"}.write(&b)
	got = b.String()
	if !strings.Contains(got, "ref    r\n") || !strings.Contains(got, "ours   (none)\n") || !strings.Contains(got, "text   abc\n") {
		t.Fatalf("write:\n%s", got)
	}
}

func TestDiffPageGoalLine(t *testing.T) {
	base := Page{Goal: "100.0", MaxDepth: "4.0"}
	for _, c := range []struct {
		name string
		b    Page
		want bool
	}{
		{"same", Page{Goal: "100.0", MaxDepth: "4.0"}, false},
		{"goal", Page{Goal: "99.0", MaxDepth: "4.0"}, true},
		{"depth", Page{Goal: "100.0", MaxDepth: "5.0"}, true},
	} {
		d, ok := diffPage(1, base, c.b)
		if ok != c.want {
			t.Errorf("%s: diverges = %v, want %v", c.name, ok, c.want)
		}
		if ok && d.Where != "goal line" {
			t.Errorf("%s: where = %q", c.name, d.Where)
		}
	}
}

func TestAnchorSkipsBreaksWithoutTextAndClips(t *testing.T) {
	p := Paragraph{Passes: []Pass{{Breaks: []Break{{}, {Text: "hello"}}}}}
	if got := anchor(p); got != "hello" {
		t.Errorf("anchor = %q, want hello", got)
	}
	long := strings.Repeat("x", 100)
	p = Paragraph{Passes: []Pass{{Breaks: []Break{{Text: long}}}}}
	if got := anchor(p); got != long[:60] {
		t.Errorf("anchor = %q, want 60 runes", got)
	}
	if got := anchor(Paragraph{}); got != "" {
		t.Errorf("anchor of nothing = %q", got)
	}
}

func TestDiffParagraphPassCountAndNames(t *testing.T) {
	one := Paragraph{Passes: []Pass{{Name: "firstpass"}}}
	two := Paragraph{Passes: []Pass{{Name: "firstpass"}, {Name: "secondpass"}}}
	d, ok := diffParagraph(1, two, one)
	if !ok || d.Where != "pass count" || d.Ref != "@firstpass @secondpass" || d.Ours != "@firstpass" {
		t.Errorf("ref longer: %+v ok=%v", d, ok)
	}
	d, ok = diffParagraph(1, one, two)
	if !ok || d.Where != "pass count" || d.Ref != "@firstpass" || d.Ours != "@firstpass @secondpass" {
		t.Errorf("ours longer: %+v ok=%v", d, ok)
	}
	d, ok = diffParagraph(1, one, Paragraph{Passes: []Pass{{Name: "secondpass"}}})
	if !ok || d.Where != "pass 1" || d.Ref != "@firstpass" || d.Ours != "@secondpass" {
		t.Errorf("names: %+v ok=%v", d, ok)
	}
	if _, ok = diffParagraph(1, two, two); ok {
		t.Error("identical paragraphs diverge")
	}
}

func TestIdenticalParagraphsDoNotDiverge(t *testing.T) {
	ref := parseFile(t, "para_ref.log")
	if ds := DiffParagraphs(ref.Paragraphs, ref.Paragraphs); len(ds) != 0 {
		t.Fatalf("identical logs diverge: %+v", ds)
	}
}

// A node's back link is printed, so a re-pointed node is a break difference.
func TestDiffParagraphNodeLink(t *testing.T) {
	mk := func(prev int) Paragraph {
		return Paragraph{Passes: []Pass{{Name: "firstpass", Breaks: []Break{
			{Nodes: []Node{{Serial: 1, Line: 1, Fit: 2, T: 10}, {Serial: 2, Line: 1, Fit: 2, T: 10}}},
			{Nodes: []Node{{Serial: 3, Line: 2, Fit: 2, T: 20, Prev: prev}}},
		}}}}
	}
	// Prev is printed by Node.String, so a differing prev is caught earlier as a
	// break difference; equal prevs must not diverge.
	if _, ok := diffParagraph(1, mk(1), mk(1)); ok {
		t.Error("equal paragraphs diverge")
	}
	d, ok := diffParagraph(1, mk(1), mk(2))
	if !ok || !strings.Contains(d.Where, "break 2") {
		t.Errorf("%+v ok=%v", d, ok)
	}
}

func TestPassCompleteNeedsNodesAndPar(t *testing.T) {
	par := []Cand{{Kind: `\par`}}
	disc := []Cand{{Kind: `\discretionary`}}
	node := []Node{{Serial: 1}}
	for _, c := range []struct {
		name string
		p    Pass
		want bool
	}{
		{"no breaks", Pass{}, false},
		{"par without nodes", Pass{Breaks: []Break{{Cands: par}}}, false},
		{"nodes without par", Pass{Breaks: []Break{{Cands: disc, Nodes: node}}}, false},
		{"par and nodes", Pass{Breaks: []Break{{Cands: par, Nodes: node}}}, true},
		{"par then discretionary", Pass{Breaks: []Break{{Cands: append(append([]Cand{}, disc...), par...), Nodes: node}}}, true},
	} {
		if got := passComplete(c.p); got != c.want {
			t.Errorf("%s: passComplete = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestParseRefusesAnOverlongLine(t *testing.T) {
	if _, err := Parse(strings.NewReader(strings.Repeat("a", maxLineBytes+10))); err == nil {
		t.Fatal("a line over maxLineBytes was accepted")
	}
}

func TestRunReportsErrors(t *testing.T) {
	var out, errb bytes.Buffer
	if c := execute([]string{"--bogus"}, &out, &errb); c != 2 || strings.Contains(errb.String(), "usage: gotex-tracediff") ||
		!strings.Contains(errb.String(), "bogus") {
		t.Errorf("bad flag: exit %d, stderr %q", c, errb.String())
	}
	for _, args := range [][]string{nil, {"a", "b", "c"}} {
		errb.Reset()
		if c := execute(args, &out, &errb); c != 2 || !strings.Contains(errb.String(), "usage:") {
			t.Errorf("args %v: exit %d, stderr %q", args, c, errb.String())
		}
	}

	errb.Reset()
	if c := execute([]string{"testdata/missing.log", "testdata/ref.log"}, &out, &errb); c != 2 || !strings.Contains(errb.String(), "open testdata/missing.log") {
		t.Errorf("missing: exit %d, stderr %q", c, errb.String())
	}

	big := filepath.Join(t.TempDir(), "big.log")
	if err := os.WriteFile(big, bytes.Repeat([]byte("a"), maxLineBytes+10), 0o600); err != nil {
		t.Fatal(err)
	}
	errb.Reset()
	if c := execute([]string{"testdata/ref.log", big}, &out, &errb); c != 2 || !strings.Contains(errb.String(), big+":") {
		t.Errorf("overlong: exit %d, stderr %q", c, errb.String())
	}
}
