// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package main

// Per-category subscores for -layout. The combined divergence score (layout.go,
// scoreLayout) folds everything into ONE number; it stays exactly as it was so
// past numbers remain comparable. Beside it, five subscores say WHERE the loss
// comes from. Every subscore is a FIDELITY in [0,1]: 1 means the two PDFs agree
// on that category, 0 means nothing agrees (or there was no evidence of
// agreement, as lineAgree already treats an empty match set). The dominant
// category of a paper is the lowest one.
//
//	content    recall of the reference's content words (|ref ∩ got| / |ref| over
//	           the masked word sets, the same measure as the default mode).
//	geometry   (1 - min(1, p95 of the BODY words' residual displacement)) ×
//	           (fraction of body words that agree on starting a line) ×
//	           (1 - min(1, |refPages-gotPages| / refPages)).
//	           Body words are matched words that are NOT float material.
//	placement  captionAgreement × (1 - min(1, mean residual displacement of the
//	           FLOAT words)), where captionAgreement = min/max of the two sides'
//	           caption counts (1 when both are zero). Float words are the words of
//	           a caption paragraph and the words painted inside an image/form box.
//	graphics   Dice coefficient 2m/(nRef+nGot) of the image and form XObjects,
//	           where two graphics match on the same page with width and height
//	           each within 10%. Position is not compared (that is placement), only
//	           presence, count and size. 1 when neither side has any.
//	style      fraction of matched words, with a font on both sides, whose font
//	           name is equal and whose size agrees within 2%.
//
// ⛔ RE-ANCHORING. One early defect (a float moved, a line lost) shifts every
// later word, and a score that charges each word its raw displacement would
// charge that single cause again on every following page. So displacements are
// measured against the offset observed at the LAST ANCHOR: a matched pair that
// both engines flagged as a stable landmark — a caption start, or a heading line
// (a line start set in a size >= 1.15 x the document's median). A body anchor (a
// heading) resets the body offset and a caption anchor resets the float offset,
// separately, because a float that moved is not body drift and must not teach the
// body its offset. Each word is therefore charged only the drift that is NEW
// since the last anchor of its own class. The idea is go-avkit's framewalk
// resync: after bytes that do not fit, find the next place the chain restarts.
// The same walk reports, per category, the first anchor at which it becomes
// non-zero: the "first divergence" that used to be found by hand.

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/go-deltasync/seqdiff"

	"github.com/go-tex/engine/cmd/internal/pdfruns"
)

const (
	// residualEps is the residual displacement (page-relative, see normWord) below
	// which a word counts as in place: about 1% of a page, 6-8 pt.
	residualEps = 0.01
	// styleSizeTol is the relative font-size difference still counted as equal.
	styleSizeTol = 0.02
	// gfxSizeTol is the relative width/height difference at which two graphics
	// still count as the same one.
	gfxSizeTol = 0.10
	// gfxMinPt drops graphics smaller than this in either dimension (hairlines
	// drawn as images carry no figure).
	gfxMinPt = 4.0
	// headingRatio is the size, relative to the median, from which a line start is
	// a heading anchor.
	headingRatio = 1.15
	// captionMaxLines bounds how many lines a caption paragraph may span.
	captionMaxLines = 12
	// captionGap is the largest baseline step, in line heights, within one caption.
	captionGap = 1.6
)

// graphic is a placed image or form XObject, in pdftotext's coordinates (points,
// y down from the top of the page). page is 0-based.
type graphic struct {
	page           int
	x0, y0, x1, y1 float64
	// id is the graphic's content identity (see pdfruns.Graphic.ID); empty is
	// unknown and compatible with any id.
	id string
	// digest is pdfruns.Graphic.Digest: a hint that confirms a pair or breaks a
	// tie between equal sizes, never one that forbids a pair.
	digest string
	// why is pdfruns.Graphic.DigestWhy: why a form has no digest. A graphic with
	// neither digest nor why is not a form.
	why string
}

// subScores is the per-category verdict for one paper.
type subScores struct {
	content, geometry, placement, graphics, style float64

	bodyPairs, floatPairs, stylePairs int
	refGfx, gotGfx                    int
	// gfxMoved counts graphics matched on a different page than the reference's.
	gfxMoved int
	// forms counts the forms among the graphics compared (both sides), and
	// formsSizeOnly those of them with no digest, by why: a form with no digest is
	// compared by size alone, which cannot see two equal-size figures swapped.
	forms, formsSizeOnly int
	sizeOnlyWhy          map[string]int
	// clustersBySize counts the clusters of graphics whose digests paired fewer
	// figures than the size rule, so they were compared by size alone.
	clustersBySize int
	// gfxTiny counts graphics under gfxMinPt, left out of the comparison;
	// gfxApprox says an alignment was not the proven best (its bound was hit, or it
	// failed); digestsSkipped says there were too many graphics to group, so no
	// digest was used.
	gfxTiny          int
	gfxApprox        bool
	digestsSkipped   bool
	refCaps, gotCaps int
	// first maps a category name to the anchor at which it first became non-zero
	// ("" when it never did).
	first map[string]string
}

// categories is the fixed report order; dominant ties resolve to the earlier one.
var categories = []string{"content", "geometry", "placement", "graphics", "style"}

// value returns the subscore for a category name.
func (s subScores) value(cat string) float64 {
	switch cat {
	case "content":
		return s.content
	case "geometry":
		return s.geometry
	case "placement":
		return s.placement
	case "graphics":
		return s.graphics
	}
	return s.style
}

// measured reports whether a category has evidence behind it. A category that
// was not measured is NaN and takes part in neither the dominant pick nor any
// corpus mean.
func (s subScores) measured(cat string) bool { return !math.IsNaN(s.value(cat)) }

// dominant is the measured category with the lowest fidelity (the biggest loss).
// Not-measured categories never win; with none measured it is "n/a".
func (s subScores) dominant() string {
	best := ""
	for _, c := range categories {
		if !s.measured(c) {
			continue
		}
		if best == "" || s.value(c) < s.value(best) {
			best = c
		}
	}
	if best == "" {
		return "n/a"
	}
	return best
}

// captionStart reports whether the word at i opens a caption: a line-start
// "Figure"/"Fig."/"Table"/"Algorithm"/"Listing" followed by a number that carries
// its caption punctuation ("3:" or "3."). Requiring the punctuation keeps a body
// line that merely begins "Figure 3 shows" from being taken for a caption; the
// cost is a caption set as "Figure 3 Title" with no punctuation going unseen.
func captionStart(ws []wordBox, i int) bool {
	w := ws[i]
	if !w.lineStart || i+1 >= len(ws) || ws[i+1].page != w.page {
		return false
	}
	switch strings.TrimSuffix(strings.ToLower(w.text), ".") {
	case "figure", "fig", "table", "algorithm", "listing":
	default:
		return false
	}
	n := ws[i+1].text
	if n == "" || n[0] < '0' || n[0] > '9' {
		return false
	}
	last := n[len(n)-1]
	return last == ':' || last == '.'
}

// annotate attaches to every word of pl the font and size of the run it was
// painted by, and flags float material, caption starts and heading anchors. runs
// and gfx are indexed by 0-based page and are in PDF user space (y up); they may
// be nil or shorter than the page list, in which case the words simply carry no
// font and no graphics are known.
func annotate(pl *pdfLayout, runs [][]pdfruns.Run, gfx [][]pdfruns.Graphic) {
	pl.graphics = pl.graphics[:0]
	for pg, gs := range gfx {
		if pg >= len(pl.pages) {
			break
		}
		h := pl.pages[pg].h
		for _, g := range gs {
			pl.graphics = append(pl.graphics, graphic{page: pg, x0: g.X0, x1: g.X1, y0: h - g.Y1, y1: h - g.Y0, id: g.ID, digest: g.Digest, why: g.DigestWhy})
		}
	}
	for i := range pl.words {
		w := &pl.words[i]
		if w.page >= len(runs) || w.page >= len(pl.pages) {
			continue
		}
		w.font, w.size = fontAt(runs[w.page], pl.pages[w.page].h, *w)
	}
	// Floats: caption paragraphs, then words inside a graphic's box.
	for i := range pl.words {
		if !captionStart(pl.words, i) {
			continue
		}
		pl.words[i].capStart = true
		lines, prevY := 0, pl.words[i].yMin
		for j := i; j < len(pl.words) && pl.words[j].page == pl.words[i].page; j++ {
			w := &pl.words[j]
			if w.lineStart && j > i {
				ht := w.yMax - w.yMin
				lines++
				if lines >= captionMaxLines || captionStart(pl.words, j) || w.yMin-prevY > captionGap*ht || w.yMin < prevY {
					break
				}
			}
			if w.lineStart {
				prevY = w.yMin
			}
			w.float = true
		}
	}
	for i := range pl.words {
		w := &pl.words[i]
		cx, cy := (w.xMin+w.xMax)/2, (w.yMin+w.yMax)/2
		for _, g := range pl.graphics {
			if g.page == w.page && cx >= g.x0 && cx <= g.x1 && cy >= g.y0 && cy <= g.y1 {
				w.float = true
				break
			}
		}
	}
	// Headings: a line start much larger than the median run size.
	var sizes []float64
	for _, w := range pl.words {
		if w.size > 0 {
			sizes = append(sizes, w.size)
		}
	}
	if len(sizes) > 0 {
		sort.Float64s(sizes)
		med := sizes[len(sizes)/2]
		for i := range pl.words {
			w := &pl.words[i]
			w.heading = w.lineStart && w.size >= headingRatio*med && !w.float
		}
	}
}

// fontAt finds the run that painted the word w on a page of height h: the run
// whose baseline falls within the word's box and whose horizontal extent covers
// the word's centre (a run of unknown width covers everything from its origin to
// the next run). Among several, the baseline nearest the word's expected baseline
// wins, so a superscript does not steal its neighbour's font.
func fontAt(runs []pdfruns.Run, h float64, w wordBox) (string, float64) {
	cx := (w.xMin + w.xMax) / 2
	base := w.yMax - 0.22*(w.yMax-w.yMin)
	bestD := math.MaxFloat64
	var best *pdfruns.Run
	for i := range runs {
		r := &runs[i]
		yt := h - r.Y
		if yt < w.yMin-1 || yt > w.yMax+1 {
			continue
		}
		if r.W > 0 {
			if cx < r.X-1 || cx > r.X+r.W+1 {
				continue
			}
		} else if r.X > cx {
			continue
		}
		d := math.Abs(yt - base)
		if r.W == 0 {
			d += (cx - r.X) / 1000 // among width-less runs, the nearest origin
		}
		if d < bestD {
			bestD, best = d, r
		}
	}
	if best == nil {
		return "", 0
	}
	return best.Font, best.Size
}

// scoreSubs computes the five subscores from the matched pairs. A subscore with
// no evidence behind it is NaN ("not measured", see measured): no body pair for
// geometry, nothing placed for placement, no pair with a font on both sides for
// style (or un.fonts, a side's fonts could not be read), no graphic on either
// side (or un.gfx, a side's graphics could not be read) for graphics. It is never a 0 or a 1.
func scoreSubs(pairs []alignPair, ref, got []normWord, refPages, gotPages int, refG, gotG []graphic, un unread) subScores {
	s := subScores{first: map[string]string{}}
	mark := func(cat, label string) {
		if _, ok := s.first[cat]; !ok {
			s.first[cat] = label
		}
	}
	// content: recall over the word sets.
	rset, gset := map[string]struct{}{}, map[string]struct{}{}
	for _, w := range ref {
		rset[w.text] = struct{}{}
	}
	for _, w := range got {
		gset[w.text] = struct{}{}
	}
	s.content, _, _ = recall(rset, gset)
	for i, w := range ref {
		if _, ok := gset[w.text]; !ok {
			mark("content", anchorLabel(ref, i)) // first reference word gotex lacks
			break
		}
	}

	// geometry, placement, style: one walk with re-anchoring.
	var bodyRes, floatRes []float64
	var bodyOdh, bodyOdv, floatOdh, floatOdv float64
	lineAgree, styleAgree := 0, 0
	label := "start"
	for _, p := range pairs {
		r, g := ref[p.ri], got[p.gi]
		dh, dv := r.hpos-g.hpos, r.vpos-g.vpos
		isFloat := r.float || g.float
		if isFloat {
			res := math.Hypot(dh-floatOdh, dv-floatOdv)
			floatRes = append(floatRes, res)
			if res > residualEps {
				mark("placement", label)
			}
			if r.capStart && g.capStart {
				floatOdh, floatOdv = dh, dv
				label = anchorLabel(ref, p.ri)
			}
		} else {
			res := math.Hypot(dh-bodyOdh, dv-bodyOdv)
			bodyRes = append(bodyRes, res)
			if r.lineStart == g.lineStart {
				lineAgree++
			} else {
				mark("geometry", label)
			}
			if res > residualEps {
				mark("geometry", label)
			}
			if r.heading && g.heading {
				bodyOdh, bodyOdv = dh, dv
				label = anchorLabel(ref, p.ri)
			}
		}
		if r.font != "" && g.font != "" {
			s.stylePairs++
			if fontsAgree(r.font, g.font) && math.Abs(r.size-g.size) <= styleSizeTol*math.Max(r.size, g.size) {
				styleAgree++
			} else {
				mark("style", label)
			}
		}
	}
	s.bodyPairs, s.floatPairs = len(bodyRes), len(floatRes)

	s.geometry = math.NaN() // no body pair: not measured
	if len(bodyRes) > 0 {
		_, p95 := medianP95(bodyRes)
		pageTerm := 1.0
		if refPages > 0 {
			pageTerm = 1 - math.Min(1, math.Abs(float64(refPages-gotPages))/float64(refPages))
		}
		s.geometry = (1 - math.Min(1, p95)) * float64(lineAgree) / float64(len(bodyRes)) * pageTerm
	}
	for _, w := range ref {
		if w.capStart {
			s.refCaps++
		}
	}
	for _, w := range got {
		if w.capStart {
			s.gotCaps++
		}
	}
	capAgree := 1.0
	if mx := math.Max(float64(s.refCaps), float64(s.gotCaps)); mx > 0 {
		capAgree = math.Min(float64(s.refCaps), float64(s.gotCaps)) / mx
	}
	s.placement = capAgree
	if s.refCaps+s.gotCaps == 0 && len(floatRes) == 0 {
		s.placement = math.NaN() // no caption, no float word: nothing was placed
	}
	if len(floatRes) > 0 {
		var sum float64
		for _, r := range floatRes {
			sum += r
		}
		s.placement = capAgree * (1 - math.Min(1, sum/float64(len(floatRes))))
	}
	if s.refCaps != s.gotCaps {
		mark("placement", "caption count")
	}
	s.style = math.NaN()
	if s.stylePairs > 0 && !un.fonts {
		s.style = float64(styleAgree) / float64(s.stylePairs)
	}
	s.graphics = math.NaN()
	if !un.gfx {
		s.graphics = scoreGraphics(refG, gotG, &s, mark)
	} else {
		s.refGfx, s.gotGfx = len(refG), len(gotG)
	}
	return s
}

// anchorLabel names the last anchor at or before index i of the stream, the
// landmark a first divergence is reported against.
func anchorLabel(ws []normWord, i int) string {
	for k := i; k >= 0; k-- {
		if ws[k].capStart || ws[k].heading {
			return fmt.Sprintf("%q p%d", ws[k].text, int(ws[k].vpos)+1)
		}
	}
	return "start"
}

// unusedIdx lists the indices not yet used, in order.
func unusedIdx(used []bool) []int {
	var out []int
	for i, u := range used {
		if !u {
			out = append(out, i)
		}
	}
	return out
}

// orderedPairs aligns two index sequences with seqdiff's Myers (a longest common
// subsequence under eq) and returns the matched (ref, got) index pairs in order.
// The cost is bounded (graphics number in the tens); past the bound the search
// degrades to a valid but non-minimal script, which can only pair FEWER figures,
// never a swapped pair.
func orderedPairs(ri, gi []int, eq func(i, j int) bool) [][2]int {
	out, _ := orderedPairsApprox(ri, gi, eq)
	return out
}

// orderedPairsApprox is orderedPairs that also says whether the alignment is not
// the proven best (the search hit its bound and degraded, or failed): the pairs
// are then a lower bound and the caller must say so.
func orderedPairsApprox(ri, gi []int, eq func(i, j int) bool) ([][2]int, bool) {
	sc, err := gfxAlign(ri, gi, eq, &seqdiff.Options{MaxD: gfxMaxD, Degrade: true})
	if err != nil {
		return nil, true // an alignment that failed pairs nothing: no credit without a script
	}
	var out [][2]int
	for _, op := range sc.Ops {
		if op.Kind == seqdiff.Equal {
			out = append(out, [2]int{ri[op.A], gi[op.B]})
		}
	}
	return out, !sc.Exact
}

// gfxAlign is the call site of the edit-script search (swappable in tests, and
// for another seqdiff entry point).
var gfxAlign = func(a, b []int, eq func(x, y int) bool, o *seqdiff.Options) (seqdiff.Script, error) {
	return seqdiff.Myers(a, b, eq, o)
}

// gfxMaxD bounds the graphics alignment (edit distance).
const gfxMaxD = 4096

// gfxMaxClusterWork bounds the size comparisons made to group graphics into
// clusters (every reference graphic against every graphic of the other side):
// past it the digests are not used at all and the row says so.
var gfxMaxClusterWork = 1 << 22

// scoreGraphics is the Dice score of the two sides' graphics (see the file
// comment) and records the counts and the first page that disagrees.
func scoreGraphics(refG, gotG []graphic, s *subScores, mark func(cat, label string)) float64 {
	keep := func(gs []graphic) []graphic {
		var out []graphic
		for _, g := range gs {
			if g.x1-g.x0 >= gfxMinPt && g.y1-g.y0 >= gfxMinPt {
				out = append(out, g)
			} else {
				s.gfxTiny++ // a hairline is not compared, and the row says how many
			}
		}
		return out
	}
	refG, gotG = keep(refG), keep(gotG)
	s.refGfx, s.gotGfx = len(refG), len(gotG)
	near := func(a, b float64) bool { return math.Abs(a-b) <= gfxSizeTol*math.Max(a, b) }
	same := func(x, y graphic) bool {
		if x.id != "" && y.id != "" && x.id != y.id {
			return false // different image or form: the same size is a coincidence
		}
		return near(x.x1-x.x0, y.x1-y.x0) && near(x.y1-x.y0, y.y1-y.y0)
	}
	// Two passes: a graphic first pairs with one of the same size on its own page,
	// then the leftovers pair across pages. A figure that floated to the next page
	// in one engine is therefore still the same figure (the Dice score is not zeroed
	// for every later page by a one-page shift); the shift is reported as moved.
	//
	// ⛔ BOTH passes keep DOCUMENT ORDER: TeX keeps the floats of one class in the
	// order they were given, so a figure may move but two figures may not swap.
	// Each pass is an order-preserving alignment (seqdiff Myers, equality = same
	// size/identity), not a first-fit scan: two figures of DIFFERENT size (or with
	// different image ids) swapped across pages cannot both be paired, so cannot
	// both earn "moved" credit.
	//
	// ⛔ LIMIT: two figures of EQUAL size and no distinguishing id are the same
	// figure to this score, so swapping them is invisible (graphics 1.0, moved 0).
	// Images carry an id (pixel grid); a form (every included PDF figure) has none,
	// because hashing the stream of the OUTER form (the wrapper pdflatex adds for a
	// figure included with trim or clip) was measured to differ between pdflatex
	// and gotex for the same figure (see pdfruns.Graphic.ID). A form carries a
	// DIGEST of the form that really draws the figure (wrappers followed), which
	// confirms a pair and breaks a tie; the digest pairing is used only when it
	// pairs at least as many figures as the size rule alone, so the score is never
	// lower than without digests (two figures of 2605.13129 still differ for an
	// unknown reason); without a digest on both sides the limit stands. Pinned by
	// TestGraphicsEqualSizeFormsSwapUndetected and TestGraphicsDigest*.
	type gpair struct{ i, j int }
	// align pairs the graphics with the two passes above; with digests, the pairs
	// whose digests agree are taken first (a digest confirms a pair and breaks a
	// tie between equal sizes), same page then any page, and the size-compatible
	// pairs follow in the same two passes.
	align := func(digests bool) []gpair {
		usedR, usedG := make([]bool, len(refG)), make([]bool, len(gotG))
		var out []gpair
		first := 2
		if digests {
			first = 0
		}
		for step := first; step < 4; step++ {
			pass, strict := step%2, step < 2
			ri, gi := unusedIdx(usedR), unusedIdx(usedG)
			eq := func(i, j int) bool {
				x, y := refG[i], gotG[j]
				if strict && (x.digest == "" || x.digest != y.digest) {
					return false
				}
				return same(x, y) && (pass == 1 || x.page == y.page)
			}
			ps, approx := orderedPairsApprox(ri, gi, eq)
			if approx {
				s.gfxApprox = true
			}
			for _, p := range ps {
				usedR[p[0]], usedG[p[1]] = true, true
				out = append(out, gpair{p[0], p[1]})
			}
		}
		return out
	}
	pairs := align(false)
	hasDigest := false
	for _, g := range append(append([]graphic(nil), refG...), gotG...) {
		if g.why != "" || g.digest != "" {
			s.forms++
		}
		if g.why != "" {
			s.formsSizeOnly++
			if s.sizeOnlyWhy == nil {
				s.sizeOnlyWhy = map[string]int{}
			}
			s.sizeOnlyWhy[g.why]++
		}
		hasDigest = hasDigest || g.digest != ""
	}
	if hasDigest && len(refG)*len(gotG) > gfxMaxClusterWork {
		hasDigest = false
		s.digestsSkipped = true // too many graphics to group: size pairing alone
	}
	if hasDigest {
		// ⛔ The 10 % size rule is not transitive, so a pair taken because its
		// digests agree can take the partner another figure needed. The choice
		// between the digest pairing and the size pairing is made PER CLUSTER of
		// graphics (the connected components of "same size/identity", pages
		// ignored), never for the document: one cluster where the digests lose
		// pairs must not discard the digests of a cluster they serve (a document
		// that swaps two equal figures AND has one unrelated size conflict used
		// to read 1.000, moved 0). In each cluster the digest pairs are taken when
		// they pair at least as many figures as the size rule does, so the score
		// is never lower than without digests, and a swap is seen wherever its own
		// cluster allows. LIMIT: a swap inside a cluster that itself holds a size
		// conflict (digests pair fewer figures than sizes there) is not seen, and the cluster is COUNTED (the row prints sizecluster N).
		parent := make([]int, len(refG)+len(gotG))
		for k := range parent {
			parent[k] = k
		}
		find := func(x int) int {
			for parent[x] != x {
				parent[x] = parent[parent[x]]
				x = parent[x]
			}
			return x
		}
		for i, x := range refG {
			for j, y := range gotG {
				if same(x, y) {
					parent[find(i)] = find(len(refG) + j)
				}
			}
		}
		bySize, byDigest := map[int]int{}, map[int]int{}
		dpairs := align(true)
		for _, p := range pairs {
			bySize[find(p.i)]++
		}
		for _, p := range dpairs {
			byDigest[find(p.i)]++
		}
		// A cluster where the digests pair fewer figures than the size rule falls
		// back to the size pairing, where a swap is invisible: it is COUNTED, so
		// the row says that part of the comparison was by size alone.
		for c, n := range bySize {
			if byDigest[c] < n {
				s.clustersBySize++
			}
		}
		var merged []gpair
		for _, p := range dpairs {
			if c := find(p.i); byDigest[c] >= bySize[c] {
				merged = append(merged, p)
			}
		}
		for _, p := range pairs {
			if c := find(p.i); byDigest[c] < bySize[c] {
				merged = append(merged, p)
			}
		}
		pairs = merged
	}
	usedR, usedG := make([]bool, len(refG)), make([]bool, len(gotG))
	matched := len(pairs)
	// Every divergence is reported at the page of the figure it concerns, in
	// DOCUMENT order, whatever pass found it, so the first divergence is the
	// earliest one: a moved figure at its reference page, an unmatched one at its
	// own page.
	type mk struct {
		page  int
		label string
	}
	var marks []mk
	for _, p := range pairs {
		usedR[p.i], usedG[p.j] = true, true
		if refG[p.i].page != gotG[p.j].page {
			s.gfxMoved++
			marks = append(marks, mk{refG[p.i].page, fmt.Sprintf("page %d (moved to page %d)", refG[p.i].page+1, gotG[p.j].page+1)})
		}
	}
	for i, x := range refG {
		if !usedR[i] {
			marks = append(marks, mk{x.page, fmt.Sprintf("page %d", x.page+1)})
		}
	}
	for j, y := range gotG {
		if !usedG[j] {
			marks = append(marks, mk{y.page, fmt.Sprintf("page %d", y.page+1)})
		}
	}
	sort.SliceStable(marks, func(a, b int) bool { return marks[a].page < marks[b].page })
	for _, m := range marks {
		mark("graphics", m.label)
	}
	// With no graphic on either side this is 0/0 = NaN: not measured, not agreement.
	return 2 * float64(matched) / float64(len(refG)+len(gotG))
}
