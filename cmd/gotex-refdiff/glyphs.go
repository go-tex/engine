package main

// glyphs.go is the -glyphs mode: it localises TEXT divergences between the
// gotex PDF and the pdflatex reference that the anchor displacement score cannot
// see (a lost line, a different hyphenation). Per paired page it takes the
// ordered token sequence of each PDF (go-pdfkit/extract runs grouped into
// lines), aligns the two with go-deltasync/seqdiff (Myers) and turns every
// maximal run of non-equal ops into a hunk, classified by kind.
//
// Bounds. Myers costs O((N+M)·D); the search is capped by MaxD per page. With
// Degrade on, a page past the cap still gets a VALID script (the undecided range
// deleted then inserted, Exact=false). Such a page is reported as degraded.
// ⛔ Only the number of EDITED TOKENS of a degraded page is an upper bound (the
// script is valid, never shorter than the minimal one). Its HUNK COUNT is not:
// degrading merges many real hunks into a few large ones (100 isolated
// substitutions on a 300-word page read 1 hunk), and their kinds collapse. So a
// degraded page contributes to neither the hunk total nor the per-kind counts; it
// contributes its edited tokens to degraded-edited-tokens, and its hunks are
// listed marked degraded. A page whose script fails Verify, or whose alignment
// errors, is counted as unaligned. No path reports a clean page without an
// exact, verified script.

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/go-deltasync/seqdiff"
	"github.com/go-pdfkit/extract"

	"github.com/go-tex/engine/cmd/internal/pdfruns"
)

// token is one element of a page sequence.
type token struct {
	text string
	line int // line index on the page, for the position in a hunk
}

// Token units, chosen by measuring (see the README row).
const (
	unitLine  = "line"
	unitWord  = "word"
	unitGlyph = "glyph"
)

// Hunk kinds.
const (
	kindHyphen   = "hyphenation"
	kindMissing  = "word-missing"
	kindAdded    = "word-added"
	kindLigature = "ligature"
	kindOther    = "other"
	// kindDegraded marks a hunk of a degraded page: its boundaries and kind are
	// not meaningful (see the file comment), so it is never classified.
	kindDegraded = "degraded"
)

var hunkKinds = []string{kindHyphen, kindMissing, kindAdded, kindLigature, kindOther}

// aligner is the call site of the edit-script search, so seqdiff.MyersKeyed can
// replace seqdiff.Myers without touching the rest.
type aligner func(a, b []string, o *seqdiff.Options) (seqdiff.Script, error)

func myersAligner(a, b []string, o *seqdiff.Options) (seqdiff.Script, error) {
	return seqdiff.Myers(a, b, func(x, y string) bool { return x == y }, o)
}

// glyphHunk is one divergence: tokens deleted from the reference and inserted by
// gotex, with their positions (page 1-based, token index and line, 0-based).
type glyphHunk struct {
	page             int
	refPos, gotPos   int
	refLine, gotLine int
	del, ins         []string
	kind             string
	degraded         bool
}

type glyphReport struct {
	pages     int         // pages compared (paired)
	unpaired  int         // pages present in one PDF only
	degraded  int         // pages past MaxD: their hunk count and kinds are not meaningful
	unaligned int         // pages whose alignment errored or failed Verify
	hunks     []glyphHunk // every hunk, degraded ones marked (for listing)
	counts    map[string]int
	// exactHunks is the number of hunks on exact pages (the sum of counts).
	exactHunks int
	// degradedEdited is the number of tokens deleted or inserted on degraded
	// pages: an upper bound on the true edit distance there.
	degradedEdited int
	err            string
}

// glyphConfig is the -glyphs setting carried by the pipeline.
type glyphConfig struct {
	unit  string
	maxD  int
	align aligner
}

// tokenize turns the runs of one page into tokens of the given unit.
func tokenize(runs []extract.Run, unit string) []token {
	vis := make([]extract.Run, 0, len(runs))
	for _, r := range runs {
		if !r.Invisible {
			vis = append(vis, r)
		}
	}
	var out []token
	for li, line := range extract.Lines(vis) {
		text := extract.Join(line)
		switch unit {
		case unitLine:
			if t := strings.Join(strings.Fields(text), " "); t != "" {
				out = append(out, token{t, li})
			}
		case unitGlyph:
			for _, r := range text {
				if r != ' ' && r != '\t' && r != '\u00a0' {
					out = append(out, token{string(r), li})
				}
			}
		default:
			for _, w := range strings.Fields(text) {
				out = append(out, token{w, li})
			}
		}
	}
	return out
}

func tokenTexts(ts []token) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.text
	}
	return out
}

// pageRuns is the run extractor; a variable so a test can make one page unreadable.
var pageRuns = extract.Runs

// readPages extracts the per-page token sequences of a PDF. A page whose runs
// cannot be read yields an error: an unread page must not look like an empty one.
func readPages(path, unit string) ([][]token, error) {
	doc, err := pdfruns.OpenFile(path)
	if err != nil {
		return nil, err
	}
	n := doc.PageCount()
	pages := make([][]token, 0, n)
	for p := 1; p <= n; p++ {
		runs, err := pageRuns(doc, p)
		if err != nil {
			return nil, fmt.Errorf("page %d: %w", p, err)
		}
		pages = append(pages, tokenize(runs, unit))
	}
	return pages, nil
}

// classify names the kind of one hunk from its deleted and inserted tokens.
func classify(del, ins []string) string {
	if len(del) == 0 {
		return kindAdded
	}
	if len(ins) == 0 {
		return kindMissing
	}
	rd, ri := strings.Join(del, ""), strings.Join(ins, "")
	// The extractor does NOT fold ligatures: a PDF whose fonts have no Unicode map
	// for fi/fl (pdflatex with \pdfgentounicode=0) extracts them as U+FB01/U+FB02,
	// and then this kind fires. ligatureFolder (analyze.go) compares them with
	// their letters.
	fd, fi := ligatureFolder.Replace(rd), ligatureFolder.Replace(ri)
	hd, hi := strings.ReplaceAll(fd, "-", ""), strings.ReplaceAll(fi, "-", "")
	if hd != hi {
		return kindOther
	}
	if fd != fi {
		return kindHyphen // only hyphens differ (possibly with a ligature too)
	}
	if rd != ri {
		return kindLigature
	}
	return kindOther // same letters, split differently
}

// pageHunks aligns one page pair and returns its hunks. ok is false when the
// page could not be aligned (error or failed Verify); degraded is true when the
// script is not minimal.
func pageHunks(page int, ref, got []token, cfg glyphConfig) (hunks []glyphHunk, degraded, ok bool) {
	a, b := tokenTexts(ref), tokenTexts(got)
	opts := &seqdiff.Options{MaxD: cfg.maxD, Degrade: true}
	sc, err := cfg.align(a, b, opts)
	if err != nil {
		return nil, false, false
	}
	if err := seqdiff.Verify(sc.Ops, a, b, func(x, y string) bool { return x == y }); err != nil {
		return nil, false, false
	}
	degraded = !sc.Exact
	var cur *glyphHunk
	flush := func() {
		if cur != nil {
			cur.degraded = degraded
			if degraded {
				cur.kind = kindDegraded
			} else {
				cur.kind = classify(cur.del, cur.ins)
			}
			hunks = append(hunks, *cur)
			cur = nil
		}
	}
	for _, op := range sc.Ops {
		if op.Kind == seqdiff.Equal {
			flush()
			continue
		}
		if cur == nil {
			cur = &glyphHunk{page: page, refPos: -1, gotPos: -1}
		}
		if op.A >= 0 {
			if cur.refPos < 0 {
				cur.refPos, cur.refLine = op.A, ref[op.A].line
			}
			cur.del = append(cur.del, a[op.A])
		}
		if op.B >= 0 {
			if cur.gotPos < 0 {
				cur.gotPos, cur.gotLine = op.B, got[op.B].line
			}
			cur.ins = append(cur.ins, b[op.B])
		}
	}
	flush()
	return hunks, degraded, true
}

// diffPages compares two documents page by page. A page present in one PDF only
// is one hunk (all missing or all added), so a lost page is never invisible.
func diffPages(ref, got [][]token, cfg glyphConfig) glyphReport {
	rep := glyphReport{counts: map[string]int{}}
	n := min(len(ref), len(got))
	for i := 0; i < n; i++ {
		rep.pages++
		hs, deg, ok := pageHunks(i+1, ref[i], got[i], cfg)
		if !ok {
			rep.unaligned++
			continue
		}
		if deg {
			rep.degraded++
		}
		rep.add(hs)
	}
	for i := n; i < len(ref); i++ {
		rep.unpaired++
		rep.add(wholePage(i+1, ref[i], nil))
	}
	for i := n; i < len(got); i++ {
		rep.unpaired++
		rep.add(wholePage(i+1, nil, got[i]))
	}
	return rep
}

func wholePage(page int, ref, got []token) []glyphHunk {
	if len(ref)+len(got) == 0 {
		return nil
	}
	h := glyphHunk{page: page, del: tokenTexts(ref), ins: tokenTexts(got)}
	h.kind = classify(h.del, h.ins)
	return []glyphHunk{h}
}

func (r *glyphReport) add(hs []glyphHunk) {
	for _, h := range hs {
		if h.degraded {
			r.degradedEdited += len(h.del) + len(h.ins)
			continue
		}
		r.counts[h.kind]++
		r.exactHunks++
	}
	r.hunks = append(r.hunks, hs...)
}

// analyzeGlyphs reads both PDFs and diffs them.
func analyzeGlyphs(refPDF, gotPDF string, cfg glyphConfig) *glyphReport {
	ref, err := readPages(refPDF, cfg.unit)
	if err != nil {
		return &glyphReport{err: "reference: " + err.Error()}
	}
	got, err := readPages(gotPDF, cfg.unit)
	if err != nil {
		return &glyphReport{err: "gotex: " + err.Error()}
	}
	rep := diffPages(ref, got, cfg)
	return &rep
}

var errGlyphUnit = errors.New("-glyph-unit must be line, word or glyph")

// newGlyphConfig validates the flags.
func newGlyphConfig(unit string, maxD int) (glyphConfig, error) {
	switch unit {
	case unitLine, unitWord, unitGlyph:
	default:
		return glyphConfig{}, errGlyphUnit
	}
	if maxD <= 0 {
		return glyphConfig{}, errors.New("-glyph-maxd must be positive: an unbounded search is not allowed")
	}
	return glyphConfig{unit: unit, maxD: maxD, align: myersAligner}, nil
}

// reportGlyphs prints, per paper, the hunk counts by kind and the first maxPrint
// hunks, then the bound status.
func reportGlyphs(results []layoutResult, w io.Writer, maxPrint int) {
	fmt.Fprintln(w, "\nGlyph/text divergence hunks (ref = pdflatex, got = gotex):")
	for _, r := range results {
		g := r.glyph
		if g == nil {
			continue
		}
		if g.err != "" {
			fmt.Fprintf(w, "%s: UNREAD (%s)\n", r.id, g.err)
			continue
		}
		fmt.Fprintf(w, "%s: pages=%d hunks=%d", r.id, g.pages, g.exactHunks)
		for _, k := range hunkKinds {
			fmt.Fprintf(w, " %s=%d", k, g.counts[k])
		}
		fmt.Fprintf(w, " unpaired-pages=%d degraded-pages=%d unaligned-pages=%d\n", g.unpaired, g.degraded, g.unaligned)
		if g.degraded > 0 {
			fmt.Fprintf(w, "  hunks and kinds above count exact pages only; the %d degraded page(s) are not counted in them (edited tokens there, an upper bound: %d)\n", g.degraded, g.degradedEdited)
		}
		hs := append([]glyphHunk(nil), g.hunks...)
		sort.SliceStable(hs, func(i, j int) bool { return hs[i].page < hs[j].page })
		for i, h := range hs {
			if i >= maxPrint {
				fmt.Fprintf(w, "  … %d more\n", len(hs)-maxPrint)
				break
			}
			fmt.Fprintf(w, "  p%d ref@%d(l%d) got@%d(l%d) [%s]%s - %q + %q\n",
				h.page, h.refPos, h.refLine, h.gotPos, h.gotLine, h.kind, degradedMark(h.degraded),
				strings.Join(h.del, " "), strings.Join(h.ins, " "))
		}
	}
}

func degradedMark(d bool) string {
	if d {
		return " (degraded page: boundaries and kind not meaningful)"
	}
	return ""
}
