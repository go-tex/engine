// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package main

// This file implements the -layout mode: the geometric complement to the
// word-recall fidelity measure. Recall says WHAT text gotex reproduced; the
// layout diff says WHERE it landed. For each sampled paper it compiles a
// reference PDF (tectonic) and a gotex PDF (reusing the same sampler, top-level
// resolution and compile wiring as the recall mode), extracts per-word bounding
// boxes from both with `pdftotext -bbox`, aligns the two word streams by content
// and measures how far matched words drift, whether the page count matches, and
// whether the same words start new lines. The result is ranked worst-first by a
// single layout-divergence score, so the biggest LAYOUT problems surface as fix
// targets.
//
// The measure is robust to the three known-expected engine differences that the
// recall mode already documents (see contentWords in analyze.go): page numbers
// are masked (the footer band plus the pure-numeric drop), math rendered as
// vector paths carries no extractable words on gotex's side and its single-glyph
// reference words are dropped with the single-character rule, and fi/fl-class
// ligatures are folded — so the score reflects REAL layout divergence, not the
// by-design engine differences.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-tex/engine/cmd/internal/pdfruns"
)

// footerBand is the fraction of a page's height, measured from the bottom, whose
// words are treated as the running footer and masked out. A page number sits in
// this band; the reference emits one and gotex (\pagestyle{empty}) does not, so
// leaving it in would register as a spurious extra word with no counterpart.
const footerBand = 0.06

// lineTolFrac decides when a word begins a new line: a word whose vertical
// position differs from the current line's baseline by more than this fraction
// of its own height starts a new line. pdftotext already emits words grouped by
// line, so a small tolerance absorbs sub-pixel jitter without merging real lines.
const lineTolFrac = 0.5

// lcsCap bounds the LCS dynamic-programming table (in cells). A paper whose two
// word streams multiply out to more than this falls back to the linear greedy
// aligner, so the tool never allocates an unbounded table on a pathological
// paper. 4e6 cells is ~16 MB of int32 — comfortable, and far above any real
// arXiv paper's word count product for a handful of sampled papers.
const lcsCap = 4_000_000

// wordBox is one extracted word and its bounding box on a page. Coordinates are
// in PDF points with the y axis pointing DOWN (pdftotext's convention: yMin is
// the top edge). page is 0-based. lineStart marks the first word of a text line.
type wordBox struct {
	text                   string
	page                   int
	xMin, yMin, xMax, yMax float64
	lineStart              bool

	// Set by annotate (subscores.go) from the PDF's content streams; zero when the
	// PDF could not be read that far.
	font     string  // BaseFont of the run that painted the word
	size     float64 // effective font size of that run, in points
	float    bool    // caption paragraph or inside a graphic's box
	capStart bool    // first word of a caption ("Figure 3:")
	heading  bool    // line start set much larger than the median size
}

// pageDim is one page's width and height in PDF points.
type pageDim struct{ w, h float64 }

// pdfLayout is a parsed `pdftotext -bbox` document: the page dimensions (index =
// 0-based page number) and the words in reading order across all pages.
type pdfLayout struct {
	pages []pageDim
	words []wordBox
	// graphics are the page's image/form XObjects, set by annotate.
	graphics []graphic
	// readErrs lists what annotatePDF could not read: the PDF itself, a page's
	// fonts, or a page's graphics (including an XObject that could not be
	// resolved). Style and graphics are "not measured" (n/a) when the side that
	// carries them was not fully read, never agreement and never loss.
	readErrs []string
	// fontsUnread and gfxUnread are set when the font runs, respectively the
	// graphics, of at least one page could not be read. Both reach scoreSubs
	// (through unread) and make style, respectively graphics, not measured.
	fontsUnread, gfxUnread bool
}

// normWord is a masked, content-normalised word reduced to the two page-relative
// coordinates the layout diff compares: hpos is the horizontal centre in [0,1]
// of the page width, and vpos is the vertical centre stacked across pages
// (float64(page) + centre/height), so a word one page later than its counterpart
// is a full 1.0 of vertical divergence. lineStart is carried through from the raw
// stream so line-break agreement can be measured on matched words.
type normWord struct {
	text      string
	hpos      float64
	vpos      float64
	lineStart bool

	// Carried from wordBox for the subscores (subscores.go).
	font                     string
	size                     float64
	float, capStart, heading bool
}

// bboxElemRe matches, in document order, either a <page> open tag (its
// attributes captured) or a whole <word>…</word> element (its attributes and its
// text captured). A deliberately robust byte scanner rather than an XML parser:
// `pdftotext -bbox` regularly emits extracted glyphs that are not valid XML
// characters (control bytes, invalid UTF-8 from a PDF's custom encoding), on
// which encoding/xml aborts — which would silently truncate a long reference
// document to however many pages precede the first bad byte, inflating every
// downstream page-count and displacement measure. The regex reacts only to the
// two tags it needs and is immune to whatever bytes a word carries.
var bboxElemRe = regexp.MustCompile(`(?s)<page\b([^>]*)>|<word\b([^>]*)>(.*?)</word>`)

// attrRe extracts name="value" attribute pairs from a tag's attribute run.
var attrRe = regexp.MustCompile(`([A-Za-z]+)="([^"]*)"`)

// parseBBox parses the XHTML that `pdftotext -bbox` emits into a pdfLayout,
// tagging the first word of each text line. It reacts only to <page> and <word>
// elements and ignores everything else (the html/head/body boilerplate), and —
// unlike an XML parser — never aborts on content: a word carrying bytes that are
// not valid XML does not stop the scan, so a long reference document is parsed in
// full.
func parseBBox(data []byte) pdfLayout {
	var pl pdfLayout
	page := -1        // current 0-based page index (-1 before the first <page>)
	lineY := 0.0      // baseline (yMin) of the current line
	haveLine := false // whether a line is open on the current page
	for _, m := range bboxElemRe.FindAllSubmatch(data, -1) {
		if bytes.HasPrefix(m[0], []byte("<page")) {
			a := attrMap(m[1])
			pl.pages = append(pl.pages, pageDim{w: a["width"], h: a["height"]})
			page++
			haveLine = false
			continue
		}
		if page < 0 {
			continue // a <word> before any <page>: no geometry to anchor it
		}
		a := attrMap(m[2])
		wb := wordBox{
			page: page,
			text: html.UnescapeString(string(m[3])),
			xMin: a["xMin"],
			yMin: a["yMin"],
			xMax: a["xMax"],
			yMax: a["yMax"],
		}
		tol := lineTolFrac * (wb.yMax - wb.yMin)
		if !haveLine || math.Abs(wb.yMin-lineY) > tol {
			wb.lineStart = true
			lineY = wb.yMin
			haveLine = true
		}
		pl.words = append(pl.words, wb)
	}
	return pl
}

// attrMap parses the numeric name="value" attributes out of a tag's attribute
// run. Non-numeric values (and absent attributes) are simply omitted, so a
// missing or unparseable dimension reads back as the zero value.
func attrMap(attrs []byte) map[string]float64 {
	out := make(map[string]float64)
	for _, kv := range attrRe.FindAllSubmatch(attrs, -1) {
		if f, err := strconv.ParseFloat(string(kv[2]), 64); err == nil {
			out[string(kv[1])] = f
		}
	}
	return out
}

// normalize masks and projects a pdfLayout into the comparable word stream. It
// applies the same three known-difference normalisations as contentWords —
// ligatures folded, pure-numeric tokens dropped, single-character tokens dropped
// — and additionally drops words in the footer band, then projects each surviving
// word onto its (hpos, vpos) page-relative coordinates. Words whose page has no
// recorded dimensions, or a zero dimension, are skipped (no geometry to compare).
func normalize(pl pdfLayout) []normWord {
	out := make([]normWord, 0, len(pl.words))
	for _, wb := range pl.words {
		if wb.page < 0 || wb.page >= len(pl.pages) {
			continue
		}
		dim := pl.pages[wb.page]
		if dim.w <= 0 || dim.h <= 0 {
			continue
		}
		tok := foldToken(wb.text)
		if !isContentToken(tok) {
			continue
		}
		cy := (wb.yMin + wb.yMax) / 2
		if cy/dim.h > 1-footerBand {
			continue // running footer (page number): masked
		}
		cx := (wb.xMin + wb.xMax) / 2
		out = append(out, normWord{
			text:      tok,
			hpos:      cx / dim.w,
			vpos:      float64(wb.page) + cy/dim.h,
			lineStart: wb.lineStart,
			font:      wb.font,
			size:      wb.size,
			float:     wb.float,
			capStart:  wb.capStart,
			heading:   wb.heading,
		})
	}
	return out
}

// alignWords aligns two content-normalised word streams by their text, returning
// the matched index pairs in reading order. It uses a longest-common-subsequence
// alignment — robust to the insertions and deletions the known recall gaps
// produce (a missing math glyph, an extra footer word slipping through) — and
// falls back to a linear greedy aligner when the streams are large enough that
// the LCS table would exceed lcsCap.
func alignWords(ref, got []normWord) []alignPair {
	rt := texts(ref)
	gt := texts(got)
	if len(rt) == 0 || len(gt) == 0 {
		return nil
	}
	if len(rt)*len(gt) <= lcsCap {
		return lcsPairs(rt, gt)
	}
	return greedyPairs(rt, gt)
}

// alignPair is one matched word: index ri in the reference stream aligned to
// index gi in the gotex stream.
type alignPair struct{ ri, gi int }

// lcsPairs computes the longest common subsequence of two token slices and
// returns the matched index pairs in order. Standard O(n*m) dynamic programming
// with an int32 table (bounded by the caller via lcsCap) and a backtrack.
func lcsPairs(a, b []string) []alignPair {
	n, m := len(a), len(b)
	// dp[i][j] = LCS length of a[i:] and b[j:]; one extra row/col of zeros.
	dp := make([][]int32, n+1)
	for i := range dp {
		dp[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	var pairs []alignPair
	for i, j := 0, 0; i < n && j < m; {
		switch {
		case a[i] == b[j]:
			pairs = append(pairs, alignPair{i, j})
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			i++
		default:
			j++
		}
	}
	return pairs
}

// greedyPairs is the linear fallback aligner for streams too large for the LCS
// table. It is a two-pointer diff heuristic: on a mismatch it advances the
// pointer whose current token reappears sooner on the other side (bounded by a
// small look-ahead window), which recovers cleanly from short insertions and
// deletions without ever allocating a quadratic table.
func greedyPairs(a, b []string) []alignPair {
	const window = 64
	var pairs []alignPair
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		if a[i] == b[j] {
			pairs = append(pairs, alignPair{i, j})
			i++
			j++
			continue
		}
		di := lookAhead(a[i], b, j+1, window) // distance to a[i] on b's side
		dj := lookAhead(b[j], a, i+1, window) // distance to b[j] on a's side
		if dj <= di {
			i++ // b[j] reappears sooner in a: a[i] is an insertion, skip it
		} else {
			j++
		}
	}
	return pairs
}

// lookAhead returns the offset of the first occurrence of tok in s[from:] within
// the next window elements, or window+1 when it is not found in that window.
func lookAhead(tok string, s []string, from, window int) int {
	for k := 0; k < window && from+k < len(s); k++ {
		if s[from+k] == tok {
			return k
		}
	}
	return window + 1
}

// texts extracts the token slice from a normWord stream.
func texts(ws []normWord) []string {
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = w.text
	}
	return out
}

// layoutScore is the per-paper geometric verdict. All displacements are in
// page-relative units (see normWord): 1.0 horizontally spans the page width, and
// 1.0 vertically spans one whole page.
type layoutScore struct {
	matched    int     // number of aligned words the statistics are built on
	medianDisp float64 // median matched-word displacement
	p95Disp    float64 // 95th-percentile matched-word displacement (the tail)
	refPages   int
	gotPages   int
	lineAgree  float64   // fraction of matched words that agree on line-start
	divergence float64   // the single worst-first ranking score
	sub        subScores // per-category subscores, beside the combined score
}

// scoreLayout aligns the two normalised streams and reduces them to a
// layoutScore. The divergence score combines the three signals on one
// page-relative scale, so gross failures dominate the ranking:
//
//		divergence = p95Disp + |refPages-gotPages| + (1 - lineAgree)
//
//	  - p95Disp is the tail of the per-word displacement: a wholesale shift or a
//	    paragraph that reflowed onto the wrong part of the page pushes it up;
//	  - |refPages-gotPages| is a full unit per surplus/missing page, so page
//	    overflow or a dropped page immediately outranks sub-page drift;
//	  - (1 - lineAgree) adds up to one unit as the same words stop starting lines
//	    together (line breaking diverging in justified paragraphs).
//
// When alignment finds no common words at all the two documents share no
// comparable layout, which is itself a gross divergence: a full unit is added.
func scoreLayout(ref, got []normWord, refPages, gotPages int) layoutScore {
	return scoreFromPairs(plausiblePairs(alignWords(ref, got), ref, got), ref, got, refPages, gotPages)
}

// scoreLayoutFull is scoreLayout plus the per-category subscores, aligning the
// two streams once. The combined score is bit-for-bit scoreLayout's.
func scoreLayoutFull(ref, got []normWord, refPages, gotPages int, refG, gotG []graphic) layoutScore {
	return scoreLayoutRead(ref, got, refPages, gotPages, refG, gotG, unread{})
}

// unread says what a side's PDF read could not deliver in full: the fonts of at
// least one page, the graphics of at least one page. Each makes its category not
// measured (n/a) rather than scored on the part that happened to be readable.
type unread struct{ fonts, gfx bool }

// scoreLayoutRead is scoreLayoutFull for sides whose fonts or graphics may not
// have been read in full: style, respectively graphics, is then not measured.
func scoreLayoutRead(ref, got []normWord, refPages, gotPages int, refG, gotG []graphic, un unread) layoutScore {
	pairs := plausiblePairs(alignWords(ref, got), ref, got)
	s := scoreFromPairs(pairs, ref, got, refPages, gotPages)
	s.sub = scoreSubs(pairs, ref, got, refPages, gotPages, refG, gotG, un)
	return s
}

func scoreFromPairs(pairs []alignPair, ref, got []normWord, refPages, gotPages int) layoutScore {
	disp := displacements(pairs, ref, got)
	med, p95 := medianP95(disp)
	agree := lineBreakAgreement(pairs, ref, got)
	s := layoutScore{
		matched:    len(pairs),
		medianDisp: med,
		p95Disp:    p95,
		refPages:   refPages,
		gotPages:   gotPages,
		lineAgree:  agree,
	}
	s.divergence = p95 + math.Abs(float64(refPages-gotPages)) + (1 - agree)
	if len(pairs) == 0 {
		s.divergence += 1 // no shared layout to measure: a gross divergence
	}
	return s
}

// maxPairPages is how far apart the two halves of a matched word may sit before
// the match is disbelieved, in pages (vpos counts 1.0 per page).
const maxPairPages = 1.0

// plausiblePairs drops matches whose two halves sit more than maxPairPages apart.
// Such a pair is an ALIGNMENT error, not a layout observation: the aligner walks
// both streams in order, so once they disagree about a run — a figure this engine
// floats to the top of a page while the reference leaves it inline, say — it can
// stay locked on a systematic offset and go on pairing the same words tens of pages
// apart. Left in, one paper reported a 95th-percentile displacement of 37.8 PAGES
// while its median was 0.14 and its page count matched the reference exactly; the
// statistic was describing the aligner, not the layout.
//
// Dropping them costs nothing that was ever meaningful: a word is not "displaced by
// 37 pages", it is unmatched. What survives is the local displacement the score is
// meant to measure, and `matched` reports the pairs actually believed.
func plausiblePairs(pairs []alignPair, ref, got []normWord) []alignPair {
	out := pairs[:0:0]
	for _, p := range pairs {
		if math.Abs(ref[p.ri].vpos-got[p.gi].vpos) <= maxPairPages {
			out = append(out, p)
		}
	}
	return out
}

// displacements returns the page-relative displacement of every matched word:
// the Euclidean distance between the reference and gotex positions, with the
// vertical component spanning pages (so a word one page off contributes ~1.0).
func displacements(pairs []alignPair, ref, got []normWord) []float64 {
	out := make([]float64, len(pairs))
	for k, p := range pairs {
		dh := ref[p.ri].hpos - got[p.gi].hpos
		dv := ref[p.ri].vpos - got[p.gi].vpos
		out[k] = math.Hypot(dh, dv)
	}
	return out
}

// medianP95 returns the median and the 95th percentile of vals (nearest-rank,
// zero for an empty input). It sorts a copy, leaving the caller's slice intact.
func medianP95(vals []float64) (median, p95 float64) {
	if len(vals) == 0 {
		return 0, 0
	}
	s := make([]float64, len(vals))
	copy(s, vals)
	sort.Float64s(s)
	median = s[len(s)/2]
	// Nearest-rank: for any len>=1 this index lies in [0, len-1], so no clamp is
	// needed (ceil(0.95*len) is in [1, len]).
	rank := int(math.Ceil(0.95*float64(len(s)))) - 1
	p95 = s[rank]
	return median, p95
}

// lineBreakAgreement returns the fraction of matched words whose line-start flag
// agrees between the two engines — a signal for whether the SAME words begin new
// lines (i.e. whether line breaking matches). With no matched words it returns 0:
// no evidence of agreement.
func lineBreakAgreement(pairs []alignPair, ref, got []normWord) float64 {
	if len(pairs) == 0 {
		return 0
	}
	agree := 0
	for _, p := range pairs {
		if ref[p.ri].lineStart == got[p.gi].lineStart {
			agree++
		}
	}
	return float64(agree) / float64(len(pairs))
}

// layoutResult is one paper's layout outcome, mirroring paperResult. status is
// one of the shared statusXxx constants (statusOK, statusNoToplevel,
// statusRefMissing, statusGotexFailed, statusExtractError, statusTimedOut).
// diag carries a human-readable reason when status is statusExtractError or
// statusTimedOut.
type layoutResult struct {
	id     string
	class  string
	status string
	score  layoutScore
	diag   string
	// refEngine names the reference the paper was scored against.
	refEngine string
	// readErrs lists what could not be read from either PDF (see pdfLayout).
	readErrs []string
	// glyph holds the -glyphs hunks; nil when the mode is off.
	glyph *glyphReport
}

// analyzeLayout runs the full per-paper layout pipeline: resolve the top-level
// .tex, compile it with both engines, extract and normalise both bbox streams,
// and score the geometric divergence. It mirrors analyzePaper's control flow and
// status reporting so the two modes classify papers identically.
func analyzeLayout(dir, id, workDir string, pipe layoutPipeline) layoutResult {
	res := layoutResult{id: id, class: "?"}
	tex, err := resolveToplevel(dir)
	if err != nil {
		res.status = statusNoToplevel
		return res
	}
	if b, err := os.ReadFile(tex); err == nil {
		res.class = documentClass(string(b))
	}
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		res.status = statusNoToplevel
		return res
	}
	refPDF := filepath.Join(workDir, "ref.pdf")
	gotPDF := filepath.Join(workDir, "got.pdf")

	// As in analyzePaper, classifyExtraction keeps a silently-failed extractor
	// (a real PDF that the bbox extractor could not read) apart from a genuinely
	// missing reference or a gotex compile that produced nothing, so a broken
	// extractor cannot masquerade as total layout divergence.
	//
	// ⛔ And, as there, the clock is asked first on BOTH sides: a compile that
	// only ran out of its budget leaves no PDF, exactly like one that gave up,
	// and the paper leaves the measurement either way it happened. See
	// [errTimedOut] and #751.
	// A precomputed reference (pdflatex, via -ref-pdf / -ref-dir) is the default
	// path; tectonic is only the fallback when none exists for this paper.
	if pre := pipe.precomputed(id); pre != "" {
		refPDF = pre
	} else if err := pipe.compileRef(tex, refPDF); errors.Is(err, errTimedOut) {
		res.status = statusTimedOut
		res.diag = "reference: " + err.Error()
		return res
	}
	refX := pipe.extract(refPDF)
	refWords := normalize(refX.layout)
	if s, diag := classifyExtraction(refX.toolErr, refX.nonTrivial, len(refWords), "reference", statusRefMissing); s != "" {
		res.status = s
		res.diag = diag
		return res
	}

	if err := pipe.compileGot(tex, gotPDF); errors.Is(err, errTimedOut) {
		res.status = statusTimedOut
		res.diag = "gotex: " + err.Error()
		res.score.refPages = len(refX.layout.pages)
		return res
	}
	gotX := pipe.extract(gotPDF)
	gotWords := normalize(gotX.layout)
	if s, diag := classifyExtraction(gotX.toolErr, gotX.nonTrivial, len(gotWords), "gotex", statusGotexFailed); s != "" {
		res.status = s
		res.diag = diag
		res.score.refPages = len(refX.layout.pages)
		return res
	}
	res.score = scoreLayoutRead(refWords, gotWords, len(refX.layout.pages), len(gotX.layout.pages),
		refX.layout.graphics, gotX.layout.graphics, unread{
			fonts: refX.layout.fontsUnread || gotX.layout.fontsUnread,
			gfx:   refX.layout.gfxUnread || gotX.layout.gfxUnread,
		})
	for _, e := range refX.layout.readErrs {
		res.readErrs = append(res.readErrs, "reference: "+e)
	}
	for _, e := range gotX.layout.readErrs {
		res.readErrs = append(res.readErrs, "gotex: "+e)
	}
	res.refEngine = pipe.refEngineFor(id)
	if pipe.glyphs != nil {
		res.glyph = analyzeGlyphs(refPDF, gotPDF, *pipe.glyphs)
	}
	res.status = statusOK
	return res
}

// reportLayout prints the layout results ranked worst-first: scored papers by
// divergence DESCENDING (the biggest layout problems on top), then the papers
// that could not be scored. The breakdown columns are the raw evidence behind
// each divergence score, so a fix target can be read straight off the row.
func reportLayout(results []layoutResult, w io.Writer) {
	var scored, unscored []layoutResult
	for _, r := range results {
		if r.status == statusOK || r.status == statusGotexFailed {
			scored = append(scored, r)
		} else {
			unscored = append(unscored, r)
		}
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].score.divergence != scored[j].score.divergence {
			return scored[i].score.divergence > scored[j].score.divergence
		}
		return scored[i].id < scored[j].id
	})

	fmt.Fprintf(w, "layout-diff fidelity — %d paper(s) scored, worst first\n\n", len(scored))
	fmt.Fprintf(w, "%-12s %-14s %8s %8s %8s %5s %5s %7s %7s   %s\n",
		"id", "class", "diverge", "medDisp", "p95Disp", "refPg", "gotPg", "line%", "matched", "status")
	var sum float64
	for _, r := range scored {
		s := r.score
		fmt.Fprintf(w, "%-12s %-14s %8.3f %8.3f %8.3f %5d %5d %6.1f%% %7d   %s\n",
			r.id, truncate(r.class, 14), s.divergence, s.medianDisp, s.p95Disp,
			s.refPages, s.gotPages, s.lineAgree*100, s.matched, layoutNote(r))
		sum += s.divergence
	}
	if len(scored) > 0 {
		fmt.Fprintf(w, "\nmean divergence over scored papers: %.3f\n", sum/float64(len(scored)))
	}
	reportSubscores(scored, w)
	if len(unscored) > 0 {
		fmt.Fprintf(w, "\nnot scored (no ground truth, no top-level .tex, a failed extractor, or a compile that ran out of time):\n")
		for _, r := range unscored {
			fmt.Fprintf(w, "  %-12s %-14s %s%s\n", r.id, truncate(r.class, 14), r.status, diagSuffix(r.diag))
		}
	}
}

// layoutNote annotates a scored row with the dominant gross failure, if any, so
// the worst rows read as fix targets rather than bare numbers.
func layoutNote(r layoutResult) string {
	if r.status == statusGotexFailed {
		return "gotex-failed"
	}
	s := r.score
	switch {
	case s.gotPages > s.refPages:
		return fmt.Sprintf("PAGE OVERFLOW (+%d)", s.gotPages-s.refPages)
	case s.gotPages < s.refPages:
		return fmt.Sprintf("MISSING PAGES (-%d)", s.refPages-s.gotPages)
	case s.matched == 0:
		return "NO SHARED LAYOUT"
	default:
		return "ok"
	}
}

// layoutPipeline is the set of external actions analyzeLayout needs, injected so
// the per-paper logic is testable without tectonic, gotex or a network. It
// mirrors pipeline, but the extractor returns a parsed bbox layout rather than
// plain text.
type layoutPipeline struct {
	compileRef func(texPath, outPDF string) error
	compileGot func(texPath, outPDF string) error
	extract    func(pdf string) layoutExtraction
	// refFor, when set, names a precomputed reference PDF for a paper id ("" =
	// none). Set from -ref-pdf / -ref-dir.
	refFor func(id string) string
	// refName names the engine compileRef runs ("pdflatex" or "tectonic"), so a
	// report says what its numbers are against.
	refName string
	// glyphs, when set, adds the -glyphs text-divergence hunks to every paper.
	glyphs *glyphConfig
}

// refEngineFor names the reference behind a paper's numbers: a precomputed PDF
// (supplied by the operator, pdflatex by contract) or the compiling engine.
func (p layoutPipeline) refEngineFor(id string) string {
	if p.precomputed(id) != "" {
		return "precomputed PDF"
	}
	if p.refName == "" {
		return "unspecified"
	}
	return p.refName
}

// precomputed returns the existing precomputed reference PDF for id, or "".
func (p layoutPipeline) precomputed(id string) string {
	if p.refFor == nil {
		return ""
	}
	f := p.refFor(id)
	// An empty name fails the Stat below, so it needs no guard of its own.
	if fi, err := os.Stat(f); err != nil || fi.IsDir() {
		return ""
	}
	return f
}

// refLookup builds the refFor function: file (one PDF for every paper, meant
// for a single-paper run) wins over dir (<dir>/<id>.pdf). Both empty gives nil.
func refLookup(file, dir string) func(string) string {
	switch {
	case file != "":
		return func(string) string { return file }
	case dir != "":
		return func(id string) string { return filepath.Join(dir, id+".pdf") }
	}
	return nil
}

// layoutExtraction is the layout-mode counterpart of extraction: the parsed bbox
// layout plus the two silent-failure signals. nonTrivial is set when the source
// PDF was large enough to hold real content; toolErr is set when the bbox
// extractor errored on a present PDF.
type layoutExtraction struct {
	layout     pdfLayout
	nonTrivial bool
	toolErr    bool
}

// realLayoutPipeline wires the external binaries for layout mode: tectonic for
// the reference, gotex for the candidate (both reusing the recall mode's
// runners), and `pdftotext -bbox` for per-word bounding boxes.
func realLayoutPipeline(gotexBin string, timeout time.Duration) layoutPipeline {
	tectonic := toolRunner("tectonic")
	bbox := bboxRunner("pdftotext")
	compileRef := func(texPath, outPDF string) error {
		return runTectonic(tectonic, timeout, texPath, outPDF)
	}
	refName := "tectonic"
	// pdflatex (TeX Live) is the reference engine; tectonic stays the fallback
	// for a machine that has none.
	if bin, err := exec.LookPath("pdflatex"); err == nil {
		refName = "pdflatex"
		compileRef = func(texPath, outPDF string) error {
			return runPdflatex(bin, timeout, texPath, outPDF)
		}
	}
	return layoutPipeline{
		refName:    refName,
		compileRef: compileRef,
		compileGot: func(texPath, outPDF string) error {
			return runCmd(timeout, gotexBin, "-lenient", "-o", outPDF, texPath)
		},
		extract: func(pdf string) layoutExtraction {
			return extractLayout(bbox, timeout, pdf)
		},
	}
}

// extractLayout returns a PDF's parsed bbox layout via the given runner. Like
// extractText it distinguishes a genuine empty result (absent or zero-byte PDF)
// from a tool failure (a present PDF the runner ERRORS on → toolErr) and records
// whether the source PDF was non-trivial, so analyzeLayout can tell a broken
// extractor from real lost layout.
func extractLayout(run func(time.Duration, string) ([]byte, error), timeout time.Duration, pdf string) layoutExtraction {
	fi, err := os.Stat(pdf)
	if err != nil || fi.Size() == 0 {
		return layoutExtraction{}
	}
	nonTrivial := fi.Size() >= nonTrivialPDFBytes
	out, err := run(timeout, pdf)
	if err != nil {
		return layoutExtraction{nonTrivial: nonTrivial, toolErr: true}
	}
	pl := parseBBox(out)
	annotatePDF(&pl, pdf)
	return layoutExtraction{layout: pl, nonTrivial: nonTrivial}
}

// annotatePDF reads the PDF's content streams with go-pdfkit (via pdfruns: no
// poppler, no new dependency) and annotates pl with fonts, sizes, floats and
// graphics. A PDF that cannot be read that far leaves pl un-annotated, which the
// subscores read as "no evidence", never as agreement.
func annotatePDF(pl *pdfLayout, pdf string) {
	doc, err := pdfruns.OpenFile(pdf)
	if err != nil {
		pl.readErrs = append(pl.readErrs, err.Error())
		pl.fontsUnread, pl.gfxUnread = true, true
		return
	}
	n := doc.PageCount()
	runs := make([][]pdfruns.Run, n)
	gfx := make([][]pdfruns.Graphic, n)
	gr := pdfruns.NewGraphicsReader(doc) // one cache and budget for the whole document
	for p := 1; p <= n; p++ {
		if r, err := pdfruns.PageRuns(doc, p); err == nil {
			runs[p-1] = r
		} else {
			pl.readErrs = append(pl.readErrs, err.Error())
			pl.fontsUnread = true
		}
		g, err := gr.Page(p)
		if err != nil {
			pl.readErrs = append(pl.readErrs, err.Error())
			pl.gfxUnread = true
		}
		gfx[p-1] = g // partial on an unresolved XObject, nil on a decode failure
	}
	annotate(pl, runs, gfx)
}

// foldToken normalises one extracted bbox word to its comparable content form,
// applying the same folding as contentWords so the two engines' words align: the
// fi/fl-class ligatures are folded, the word is lower-cased, and any non
// alphanumeric characters (surrounding punctuation, an internal hyphen) are
// stripped so "words." and "words" are the same token. Both streams receive the
// identical transformation, so the alignment is consistent regardless of how a
// residual punctuation mark landed.
func foldToken(word string) string {
	folded := strings.ToLower(ligatureFolder.Replace(word))
	var b strings.Builder
	for _, r := range folded {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// bboxRunner returns a function that runs `pdftotext -bbox <pdf> -` and returns
// the XHTML bbox dump on stdout. Like captureRunner it decides PATH-vs-pkgx once,
// so a genuinely failing extractor is not silently retried through pkgx.
func bboxRunner(name string) func(timeout time.Duration, pdf string) ([]byte, error) {
	usePkgx := false
	if _, err := exec.LookPath(name); err != nil {
		usePkgx = true
	}
	return func(timeout time.Duration, pdf string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		var cmd *exec.Cmd
		if usePkgx {
			cmd = exec.CommandContext(ctx, "pkgx", pkgxArgs(name, "-bbox", pdf, "-")...)
		} else {
			cmd = exec.CommandContext(ctx, name, "-bbox", pdf, "-")
		}
		return cmd.Output()
	}
}
