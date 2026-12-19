// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"strings"
	"testing"

	"github.com/go-tex/engine/cmd/internal/pdfruns"
)

func gfxAt(page int, w float64, digest string) graphic {
	return graphic{page: page, x0: 100, y0: 100, x1: 100 + w, y1: 150, digest: digest}
}

// A document that swaps two equal-size figures AND has an unrelated figure pair
// the 10 % size rule pairs but digests cannot (widths 100/117 against 92/109,
// the digest of 100 agreeing with 109) must still show the swap: the choice
// between digest pairing and size pairing is made per cluster of compatible
// sizes, not for the document. Before, the conflict made the document fall back
// to size pairing and the swap read graphics 1.000, moved 0.
func TestGraphicsDigestSwapSurvivesAnUnrelatedConflict(t *testing.T) {
	ref := []graphic{gfxAt(0, 300, "a"), gfxAt(1, 300, "b"), gfxAt(5, 100, "p"), gfxAt(5, 117, "q")}
	got := []graphic{gfxAt(0, 300, "b"), gfxAt(1, 300, "a"), gfxAt(5, 92, "z"), gfxAt(5, 109, "p")}
	s := subsOf(subDoc(), ref, got)
	if s.gfxMoved != 2 {
		t.Errorf("moved %d, want 2: the swap of pages 1 and 2 must be seen", s.gfxMoved)
	}
	if !near(s.graphics, 1) {
		t.Errorf("graphics %v, want 1: the conflicting cluster keeps its size pairing (both paired)", s.graphics)
	}
	// The same without the swap digests (size only) reads moved 0: the digests are
	// what shows the swap.
	plain := []graphic{gfxAt(0, 300, ""), gfxAt(1, 300, ""), gfxAt(5, 100, ""), gfxAt(5, 117, "")}
	gotPlain := []graphic{gfxAt(0, 300, ""), gfxAt(1, 300, ""), gfxAt(5, 92, ""), gfxAt(5, 109, "")}
	if sp := subsOf(subDoc(), plain, gotPlain); sp.gfxMoved != 0 || !near(sp.graphics, 1) {
		t.Fatalf("size-only control: moved %d graphics %v, want 0 and 1", sp.gfxMoved, sp.graphics)
	}
	if s.graphics < subsOf(subDoc(), plain, gotPlain).graphics {
		t.Errorf("graphics %v below the size-only score", s.graphics)
	}
}

// The property kept: a cluster where the digest pairing pairs fewer figures than
// the size rule falls back to the size rule, so the score is never below the
// size-only score; the price is that a swap inside THAT cluster is not seen.
func TestGraphicsDigestConflictClusterFallsBackToSize(t *testing.T) {
	// Same cluster: 100/117 vs 92/109 are one cluster by chaining (100~92, 117~109,
	// 100~109), and the swap of a and b across pages 1 and 2 is inside it.
	ref := []graphic{gfxAt(0, 100, "a"), gfxAt(1, 117, "b")}
	got := []graphic{gfxAt(0, 92, "z"), gfxAt(1, 109, "a")}
	s := subsOf(subDoc(), ref, got)
	if !near(s.graphics, 1) || s.gfxMoved != 0 {
		t.Errorf("conflict cluster: graphics %v moved %d, want the size pairing (1, 0)", s.graphics, s.gfxMoved)
	}
}

// The first divergence is the earliest page, whether it is a moved figure or an
// unmatched one: an unmatched figure on page 1 must not be named after a figure
// moved on page 6.
func TestGraphicsFirstDivergenceCountsUnmatchedFigures(t *testing.T) {
	ref := []graphic{gfxAt(0, 300, ""), gfxAt(5, 100, "")}
	got := []graphic{gfxAt(6, 100, "")}
	s := subsOf(subDoc(), ref, got)
	if want := "page 1"; !strings.HasPrefix(s.first["graphics"], want) {
		t.Errorf("first graphics = %q, want it to start with %q (the unmatched figure is earlier)", s.first["graphics"], want)
	}
}

// A form with no digest is counted, by reason, so a size-only comparison is never
// silent.
func TestGraphicsCountsFormsComparedBySizeOnly(t *testing.T) {
	form := func(page int, w float64, digest, why string) graphic {
		g := gfxAt(page, w, digest)
		g.why = why
		return g
	}
	ref := []graphic{
		form(0, 300, "a", ""),
		form(1, 300, "", pdfruns.WhyLimit),
		form(2, 200, "", pdfruns.WhyBudget),
		gfxAt(3, 150, ""), // an image: not a form
	}
	got := []graphic{
		form(0, 300, "a", ""),
		form(1, 300, "", pdfruns.WhyLimit),
		form(2, 200, "", pdfruns.WhyUndecodable),
		gfxAt(3, 150, ""),
	}
	s := subsOf(subDoc(), ref, got)
	if s.forms != 6 || s.formsSizeOnly != 4 {
		t.Errorf("forms %d size-only %d, want 6 and 4", s.forms, s.formsSizeOnly)
	}
	if n := s.sizeOnlyWhy; n[pdfruns.WhyLimit] != 2 || n[pdfruns.WhyBudget] != 1 || n[pdfruns.WhyUndecodable] != 1 {
		t.Errorf("reasons %v, want limit 2, budget 1, undecodable 1", n)
	}
	if got, want := sizeOnlyNote(s), "sizeonly 4/6 (limit 2, budget 1, undecodable 1)"; got != want {
		t.Errorf("note %q, want %q", got, want)
	}
	// Every form with a digest: nothing to say.
	all := []graphic{form(0, 300, "a", "")}
	if note := sizeOnlyNote(subsOf(subDoc(), all, all)); note != "" {
		t.Errorf("note %q for a document whose forms all have digests, want none", note)
	}
}
