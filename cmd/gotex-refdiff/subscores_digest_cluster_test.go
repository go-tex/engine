// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"strings"
	"testing"

	"github.com/go-deltasync/seqdiff"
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

// A swap inside a cluster that falls back to the size rule is invisible to the
// score (graphics 1.000, moved 0), so the row SAYS that a cluster was compared by
// size alone: the printed text carries the count, and an ordinary row carries
// none.
func TestGraphicsClusterFallbackIsVisibleInTheRow(t *testing.T) {
	ref := []graphic{gfxAt(0, 100, "a"), gfxAt(1, 117, "b")}
	got := []graphic{gfxAt(0, 92, "z"), gfxAt(1, 109, "a")}
	s := subsOf(subDoc(), ref, got)
	if s.clustersBySize != 1 {
		t.Fatalf("clustersBySize %d, want 1", s.clustersBySize)
	}
	var sb strings.Builder
	reportSubscores([]layoutResult{{id: "2601.00001", status: statusOK, score: layoutScore{sub: s}}}, &sb)
	if !strings.Contains(sb.String(), " sizecluster 1") {
		t.Errorf("row does not say a cluster was compared by size:\n%s", sb.String())
	}
	// Digests that agree everywhere: nothing falls back, nothing is printed.
	ok := []graphic{gfxAt(0, 100, "a"), gfxAt(1, 300, "b")}
	s = subsOf(subDoc(), ok, ok)
	sb.Reset()
	reportSubscores([]layoutResult{{id: "2601.00002", status: statusOK, score: layoutScore{sub: s}}}, &sb)
	if s.clustersBySize != 0 || strings.Contains(sb.String(), "sizecluster") {
		t.Errorf("clustersBySize %d, and the row says:\n%s", s.clustersBySize, sb.String())
	}
}

// rowText is the printed subscore row of one paper.
func rowText(s subScores) string {
	var sb strings.Builder
	reportSubscores([]layoutResult{{id: "2601.00003", status: statusOK, score: layoutScore{sub: s}}}, &sb)
	return sb.String()
}

// Every other place where a graphics comparison is skipped or degraded is visible
// in the row: a graphic under the size floor, an alignment that is not the proven
// best, and a document with too many graphics to group by digest.
func TestGraphicsSkippedOrDegradedComparisonsAreVisible(t *testing.T) {
	tiny := graphic{page: 0, x0: 0, y0: 0, x1: 100, y1: 1}
	ref := []graphic{gfxAt(0, 100, "a"), tiny}
	if s := subsOf(subDoc(), ref, ref); s.gfxTiny != 2 || !strings.Contains(rowText(s), " tiny 2") {
		t.Errorf("tiny %d, row:\n%s", s.gfxTiny, rowText(s))
	}

	saved := gfxAlign
	defer func() { gfxAlign = saved }()
	gfxAlign = func(a, b []int, eq func(x, y int) bool, o *seqdiff.Options) (seqdiff.Script, error) {
		sc, err := saved(a, b, eq, o)
		sc.Exact = false
		return sc, err
	}
	two := []graphic{gfxAt(0, 100, ""), gfxAt(1, 300, "")}
	if s := subsOf(subDoc(), two, two); !s.gfxApprox || !strings.Contains(rowText(s), " alignapprox") {
		t.Errorf("gfxApprox %v, row:\n%s", s.gfxApprox, rowText(s))
	}
	gfxAlign = saved

	defer func(n int) { gfxMaxClusterWork = n }(gfxMaxClusterWork)
	gfxMaxClusterWork = 1
	dg := []graphic{gfxAt(0, 100, "a"), gfxAt(1, 300, "b")}
	if s := subsOf(subDoc(), dg, dg); !s.digestsSkipped || !strings.Contains(rowText(s), " digestsskipped") {
		t.Errorf("digestsSkipped %v, row:\n%s", s.digestsSkipped, rowText(s))
	}
	// An ordinary row says none of this.
	gfxMaxClusterWork = 1 << 22
	if txt := rowText(subsOf(subDoc(), dg, dg)); strings.Contains(txt, "tiny") || strings.Contains(txt, "alignapprox") || strings.Contains(txt, "digestsskipped") {
		t.Errorf("an ordinary row carries a warning:\n%s", txt)
	}
}
