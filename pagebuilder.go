// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import "math"

// This file is the page builder: it splits the main vertical list into pages no
// taller than \vsize using TeX's cost-based rule — at each legal breakpoint the
// cost is the page badness plus the breakpoint penalty, the page fires at the
// least-cost break once it would overflow, a forced break (\penalty ≤ −10000)
// fires immediately, and \penalty ≥ 10000 forbids a break. Glue/penalty/kern at
// a break is discarded. \vsplit reuses the simpler height-limited splitVList.
// (Insertions, \topskip and a token \output routine are future work.)

// vKind is how a node moves TeX's page_total / page_depth pair.
type vKind int

const (
	vNothing  vKind = iota // penalty, mark, whatsit: neither value moves
	vBoxLike               // a box or rule (tex.web:19519-19520)
	vGlueLike              // glue or kern (tex.web:19550)
)

// pageSoFar is TeX's page_total and page_depth (tex.web:19226-19229), which are
// TWO numbers and not one.
//
// ⛔ page_depth IS NOT CHARGED AGAINST page_goal. The badness that decides the
// break compares page_total alone (tex.web:19594-19599); the depth of the last box
// on the page enters page_total only when the NEXT box or glue arrives
// (tex.web:19519, 19550), and is capped at \maxdepth with the excess charged
// (tex.web:19525-19529). vert_break does the same for \vsplit, with cur_height and
// prev_dp (tex.web:18967, 19001) — and tex.web:18995 is the whole point in one
// line: the box that comes out of the break is cur_height+prev_dp tall, while the
// DECISION is taken on cur_height.
//
// Charging height+depth in one sum, as this did, loses a line on any page that
// fills exactly. Measured on a witness with nothing unusual set (default \parskip,
// ordinary prose, one column, article 10pt): \textheight 550pt, \baselineskip 12pt,
// \topskip 10pt — all ten vertical registers read identical to the reference's from
// inside both engines — and the reference puts 46 lines on page 2 because
// 10 + 45×12 = 550 is EXACTLY the goal and equality is accepted. We stopped at 45,
// with the first baseline matching to 0.02pt and the last exactly one \baselineskip
// higher, because the 46th line's own ~1.9pt descender was charged as if it had to
// fit above the bottom of the text block. It does not: that is what \maxdepth's 5pt
// is for. (go-tex/engine#622)
// ⛔⛔ AND THE PAGE'S GLUE, which this tracked none of. TeX keeps eight quantities in
// page_so_far (tex.web:19226-19232): the goal, the total, THREE ORDERS OF INFINITE
// STRETCH plus the finite one, the shrink, and the depth. This struct had two of
// them, so the old badness could only ever be a function of two heights — and TeX's
// badness is a function of the shortfall OVER THE GLUE AVAILABLE TO ABSORB IT
// (:19593-19599). The two ask different questions: a page ending in \vfill is badness
// 0 to TeX and was ~10000 here. Since the breakpoint cost is `badness + penalty` on
// both sides, every penalty was being compared against numbers on the wrong scale —
// which is why contributing faithful list penalties made the corpus measurably worse
// (go-tex/engine#685, #687).
//
// ⛔ The two-heights function itself (`pageBadness`) survived that fix as DEAD CODE
// for months: nothing called it, and Go does not report an unused function the way
// it reports an unused local or import. It cost a later reader — me — a detour
// through "the page badness is not TeX's" before `git grep` showed badnessOf is what
// decides (the only callers are the champion test and the final-page check). Removed,
// so the next reader of this file does not re-run that.
type pageSoFar struct {
	total   int    // page_total: charged against \vsize
	depth   int    // page_depth: NOT charged, capped at \maxdepth
	stretch [4]int // page_so_far[2..5]: finite, fil, fill, filll
	shrink  int    // page_so_far[6]
	// cut is what the page's insertions have taken off page_goal (tex.web:19638,
	// 19652): \skip\footins once, then the height+depth of every note. The goal
	// moves, page_total does not.
	cut int
	// splitUp and insertPenalties are §1008's: a note that did not fit, and the float
	// costs its insertions have added (insertNote).
	splitUp         bool
	insertPenalties int
}

// addNote is "Create a page insertion node" (tex.web §1009) and the insert case of
// §1008: the first note of a page pays \skip\footins in full — its width off
// page_goal, its stretch into page_so_far[2+stretch_order], its shrink into
// page_shrink (§1009: page_goal:=page_goal-h-width(q); page_so_far[2+stretch_order(q)]
// += stretch(q); page_shrink += shrink(q)); every note lowers the goal by its height
// and depth. page_total and page_depth are left alone.
//
// §1009 also reports "Infinite glue shrinkage inserted from \skip" for a shrink of
// non-normal order. TeX adds the shrink as finite whatever its order (glueSpec does
// carry shrinkOrder; it is deliberately ignored here), and the engine has no
// diagnostic channel on which that error could be raised, so it is not reported.
func (p *pageSoFar) addNote(fn footnoteNode, first bool, footins glueSpec) {
	if first {
		p.chargeFootins(footins)
	}
	p.cut += fn.body.height + fn.body.depth
}

// chargeFootins is the first half of §1009: \skip\footins off page_goal, its stretch and
// shrink into the page's glue.
func (p *pageSoFar) chargeFootins(footins glueSpec) {
	p.cut += footins.width
	o := footins.stretchOrder
	if o < 0 || o >= len(p.stretch) {
		o = 0
	}
	p.stretch[o] += footins.stretch
	p.shrink += footins.shrink
}

// footFloatPenalty is \floatingpenalty as latex.ltx's \@footnotetext sets it (\@MM,
// 20000) for the insertion; the ins node's float_cost.
const footFloatPenalty = 20000

// footSplitStandIn is what insertNote adds in place of a §1010 split the engine cannot
// perform. It is not a tex.web value: it is the least insert_penalties that makes every
// later breakpoint awful_bad (§1005).
const footSplitStandIn = 10000

// insertNote is §1008's insert case and as much of §1010 as needs no split. Once the
// first note has paid \skip\footins, a note whose height and depth fit in what the page
// has left (delta = page_goal - page_total - page_depth + page_shrink) lowers the goal
// by that much; once the page's insertion is split_up, every later note adds its
// float_cost to insert_penalties and lowers nothing (tex.web:19610, §1008).
//
// A note that does NOT fit goes to §1010: vert_break looks for a split at height
// page_goal - page_total - page_depth. When it answers null (a one-line note has nowhere
// to break) the WHOLE note stays on this page: its height and depth come off page_goal
// and insert_penalties takes eject_penalty, -10000 (tex.web:19668-19678). That negative
// penalty is in the cost of every later breakpoint, so the page ends at the last one
// that is not overfull, ahead of any ordinary penalty met earlier.
//
// NOT ported: the dimen(n) tests (\dimen\footins, the most note material per page), the
// count(n) scaling of the height, and the split itself. Where vert_break would split,
// this adds footSplitStandIn, so the page cannot end after the line that carries the
// note: a note pdfTeX would divide across two pages moves whole to the next one here.
//
// insertNote is what findPageBreak calls. addNote, above, is the §1009 half alone; no
// production code calls it, and only TestFootnoteLowersTheGoalNotTheTotal uses it.
func (p *pageSoFar) insertNote(fn footnoteNode, first bool, footins glueSpec, vsize int) {
	if p.splitUp {
		p.insertPenalties += footFloatPenalty
		return
	}
	if first {
		p.chargeFootins(footins)
	}
	h := fn.body.height + fn.body.depth
	delta := p.goalFor(vsize) - p.total - p.depth + p.shrink
	if h <= 0 || h <= delta {
		p.cut += h
		return
	}
	p.splitUp = true
	if !vertBreakAtEnd(fn.body.list, p.goalFor(vsize)-p.total-p.depth) {
		p.insertPenalties += footSplitStandIn
		return
	}
	p.cut += h
	p.insertPenalties -= 10000 // eject_penalty
}

// vertBreakAtEnd reports whether tex.web §970-976's vert_break, asked to break list at
// height h, answers null: the end of the list, so §1010 has nothing to carry over.
//
// The end is a forced break (pi = eject_penalty), so it beats every earlier one unless
// vert_break stopped before reaching it (§974: a forced penalty, or an overfull
// candidate) or the end is itself overfull, when it wins only as the sole candidate.
// \splitmaxdepth is \dp\strutbox there and the note's last line carries that strut, so
// no depth cap is applied.
func vertBreakAtEnd(list []node, h int) bool {
	var s pageSoFar
	breakable := false
	for i, n := range list {
		if ok, pi := legalPageBreak(list, i, 0); ok {
			if pi <= -10000 || s.badnessOf(h) >= awfulBad {
				return false
			}
			breakable = true
		}
		s.add(n, math.MaxInt)
	}
	return !breakable || s.badnessOf(h) < awfulBad
}

// goalFor is page_goal for a page whose \vsize is vsize: the goal TeX prints in
// \tracingpages ("%% goal height=...") and compares page_total against.
func (p *pageSoFar) goalFor(vsize int) int { return vsize - p.cut }

// add moves the pair for one node, exactly as tex.web:19519-19529 and 19550 do.
func (p *pageSoFar) add(n node, maxDepth int) {
	// The glue a node carries is accumulated whatever its kind: tex.web:19542-19548
	// adds the stretch and shrink of every glue node contributed to the page, and
	// 19550 then moves the heights. A box contributes none of its own.
	if g, ok := n.(glueNode); ok {
		o := g.spec.stretchOrder
		if o < 0 || o >= len(p.stretch) {
			o = 0
		}
		p.stretch[o] += g.spec.stretch
		p.shrink += g.spec.shrink
	}
	h, d, kind := vHeightDepth(n)
	switch kind {
	case vBoxLike:
		p.total += p.depth + h
		p.depth = d
		if p.depth > maxDepth {
			p.total += p.depth - maxDepth
			p.depth = maxDepth
		}
	case vGlueLike:
		p.total += p.depth + h
		p.depth = 0
	}
}

// badnessOf is tex.web:19593-19599, the badness of the page as it stands.
//
//	if page_total<page_goal then
//	  if (page_so_far[3]<>0) or (page_so_far[4]<>0) or (page_so_far[5]<>0) then b:=0
//	  else b:=badness(page_goal-page_total,page_so_far[2])
//	else if page_total-page_goal>page_shrink then b:=awful_bad
//	else b:=badness(page_total-page_goal,page_shrink)
//
// ⛔ ANY INFINITE STRETCH MAKES THE PAGE PERFECT, not merely good: a page that can be
// filled exactly is never a bad place to stop, so TeX scores it 0 and lets the
// penalties alone decide. A \vfill at the end of a chapter is the everyday case.
//
// ⛔ AND OVERFULL IS NOT "TALLER THAN \vsize". It is taller by more than the page's
// glue can SHRINK. Refusing every h > vsize, as this did, throws away pages TeX
// accepts by tightening them.
func (p *pageSoFar) badnessOf(vsize int) float64 {
	goal := p.goalFor(vsize)
	if p.total < goal {
		if p.stretch[1] != 0 || p.stretch[2] != 0 || p.stretch[3] != 0 {
			return 0
		}
		return float64(badness(goal-p.total, p.stretch[0]))
	}
	if p.total-goal > p.shrink {
		return awfulBad
	}
	return float64(badness(p.total-goal, p.shrink))
}

// vContribution is a node's contribution to the running page height (sp).
//
// It is the height AND the depth together — the natural size of the material,
// which is what a \vbox of it measures. The page breaker must not use it; it keeps
// the two apart through pageSoFar, for the reason written there.
func vContribution(n node) int {
	h, d, _ := vHeightDepth(n)
	return h + d
}

// vHeightDepth splits a node's vertical size into the height and the depth, and
// says which of TeX's three cases the node falls in.
func vHeightDepth(n node) (int, int, vKind) {
	switch c := n.(type) {
	case *boxNode:
		return c.height, c.depth, vBoxLike
	case spanNode: // a stray full-width band (normally lifted out by the two-column pager)
		if c.box != nil {
			return c.box.height, c.box.depth, vBoxLike
		}
		return 0, 0, vBoxLike
	case ruleNode:
		return c.height, c.depth, vBoxLike
	case kernNode:
		return c.width, 0, vGlueLike
	case glueNode:
		return c.spec.width, 0, vGlueLike
	case charNode:
		return c.height, c.depth, vBoxLike
	case mathNode:
		return c.height, c.depth, vBoxLike
	case imageNode:
		return c.height, c.depth, vBoxLike
	case frameNode:
		return c.height(), c.depth(), vBoxLike
	case decoNode:
		return c.height(), c.depth(), vBoxLike
	case transformNode:
		return c.height(), c.depth(), vBoxLike
	case linkNode:
		return c.height(), c.depth(), vBoxLike
	case internalLinkNode:
		return c.height(), c.depth(), vBoxLike
	case footnoteNode:
		// The note's own height, so the page breaks early enough to leave room for
		// the foot area even though the note is not painted inline (assemblePage
		// lifts it to the page bottom). The space the foot area itself costs —
		// \skip\footins — is charged ONCE per page, by findPageBreak, not here:
		// see footinsSkip.
		//
		// ⛔ Charged as a BOX and not as glue: a note reserves vertical room, so its
		// depth must be capped and carried like a box's. It is not painted here, so
		// nothing downstream reads the depth — but routing it through vGlueLike would
		// also ZERO page_depth, handing the page back the descender of the line the
		// note hangs off.
		return c.body.height, c.body.depth, vBoxLike
	}
	return 0, 0, vNothing
}

// Pages splits the main vertical list into pages using TeX's cost-based page
// builder (§1005): at each legal breakpoint it forms a cost = page badness +
// penalty, breaks at the least-cost point once the page would overflow, honours a
// forced break (\penalty ≤ −10000) immediately, and never breaks at \penalty ≥
// 10000. Each page is vpacked at natural height. (Insertions/\topskip are future.)
// maxPages bounds how many pages Pages() will emit. No real document approaches
// it (the largest in the arXiv corpus is ~150pp); it is a backstop against a
// class whose page-fitting machinery runs away — WileyNJD's \BX box-splitter can
// \vsplit a mis-sized box into hundreds of thousands of near-empty pages, which
// would otherwise write that many SVG files and exhaust memory/disk.
const maxPages = 5000

func (e *Engine) Pages() []*boxNode {
	defer e.useBodyVsize()()
	e.resetShipPics()
	// Every pagination starts from the document's own numbering: page 1, arabic, until
	// a pageCounterSetNode on the list says otherwise.
	e.folioDelta, e.pageNumStyle, e.carrySets = 0, 'a', nil
	if len(e.landscapeSpans) > 0 {
		return e.pagesByLandscape()
	}
	return e.pagesPlain()
}

// pagesPlain is the pagination of the whole main list: regions, the float placer, or
// the single-column breaker.
func (e *Engine) pagesPlain() []*boxNode {
	// \onecolumn / \twocolumn split the document into page-aligned regions (both
	// commands \clearpage first — verified against the reference), each paginated in
	// its own column mode; see twocolumn.go.
	// A document that only ever asked for ONE column still records a region once the
	// column machinery is live, and the region pager knows nothing about floats — it
	// would drop every captured one. So regions route there only when one of them
	// actually has two columns.
	if len(e.colRegions) > 0 && (!floatsEnabled() || !e.mvlHasFloats() || e.hasTwoColumnRegion()) {
		return e.pagesByRegion()
	}
	// Under GOTEX_FLOATS, a document that captured any figure/table float paginates
	// through the float placer (top/bottom/float-page placement + deferral); otherwise the
	// plain single-column breaker. mvlHasFloats is false unless the placer is enabled, so
	// with the flag off this is the ordinary path and the output is unchanged.
	if floatsEnabled() && e.mvlHasFloats() {
		return e.pagesWithFloats()
	}
	return e.paginateSingleList(e.mvl, 0)
}

// paginateSingleList splits one vertical list into single-column pages using the
// cost-based breaker, numbering them from pageOffset+1.
func (e *Engine) paginateSingleList(list []node, pageOffset int) []*boxNode {
	var pages []*boxNode
	// Whatsits from slices that held no box. TeX keeps them on the contribution
	// list rather than shipping a page for them; see pageIsUnshippable.
	var carry []node
	// ⛔⛔ THE FIRST PAGE STARTS AT ITS FIRST BOX, like every other one. While
	// page_contents < box_there, build_page DISCARDS a glue, kern or penalty node
	// outright — `goto done1`, tex.web:19495-19502 — so its width never reaches
	// page_total and its stretch and shrink never reach page_so_far; the page proper
	// begins when a box arrives and \topskip is inserted ahead of it (:19509-19516).
	//
	// Every page after the first already got this: the loop ends with
	// `skipDiscardable(list, end)`. Page ONE did not, because it starts at index 0 and
	// nothing had skipped for it. A document whose main vertical list opens with glue
	// — a \vskip from \maketitle, say — was charging that glue's height AND its
	// shrink to a page TeX had not begun yet. Both sites have to agree about where the
	// page starts, so the skip is done here, on the index the slice is taken from, and
	// not inside findPageBreak where only one of the two would see it.
	for start := skipDiscardable(list, 0); start < len(list); {
		end := e.findPageBreak(list, start)
		page := trimPageEnd(list[start:end])
		switch {
		case pageIsUnshippable(page):
			for _, n := range page {
				switch c := n.(type) {
				case specialNode:
					carry = append(carry, n)
				case pageCounterSetNode:
					// Not a page's own: it goes to whichever page ships next, even in
					// another region of the list.
					e.carrySets = append(e.carrySets, c)
				}
			}
		case len(page) > 0:
			full := make([]node, 0, len(carry)+len(page))
			full = append(append(full, carry...), page...)
			carry = nil
			pages = append(pages, e.assemblePage(full, pageOffset+len(pages)+1))
		}
		if end == len(list) {
			break
		}
		if pageOffset+len(pages) >= maxPages {
			if e.skippedCS == nil {
				e.skippedCS = map[string]int{}
			}
			e.skippedCS["gotex@pagelimit"]++
			break
		}
		// Discard the glue/penalty/kern at the break so the next page does not
		// restart inside that run. Advancing by the full run (not end+1) is what
		// keeps this loop linear: a long trailing discardable run would otherwise
		// be rescanned on every one-node step, making pagination O(n²).
		next := skipDiscardable(list, end)
		if next <= start { // safety: always make progress
			next = start + 1
		}
		start = next
	}
	return pages
}

// effectiveVsize is the page height used for breaking. It is \vsize, unless a
// class left \vsize at 0 (or negative): journal classes that compute their page
// height through a custom \output routine the engine does not run — aastex/ltxgrid,
// revtex — never set \vsize, so it stays 0. Breaking against 0 makes every legal
// breakpoint overfull, exploding a paper into hundreds of near-empty pages. Fall
// back to the plain-TeX default page height so such a document paginates normally.
// ⛔⛔ AND WHEN IT FIRES, THE RUN SAYS SO. 8.9in is 643.20pt against article's
// 550pt — 93pt, more than seven lines, of page per page — so a document broken
// against it is not being measured against anything the document asked for, and a
// Σ|deviation| that contains such a document says nothing about the engine.
// It used to fire in silence, which is how it ended up in `effectiveVsize`'s own
// comment as a fact about revtex and aastex that nobody had checked.
//
// ⚠ IT IS NOT A FACT: measured on 2307.10134, a revtex paper, the counter stays at
// zero — \vsize is set there and the fallback never runs. Whatever carries that
// population's bias, this is not it.
//
// ⛔ AND \textheight IS NOT A SECOND CHANCE HERE, however much ltoutput.dtx:183
// ("Page layout must initialize \@colht and \@colroom to \textheight") invites it:
// this engine \lets \textheight TO \vsize, so the two names are one register and
// `if \textheight > 0` after `if \vsize > 0` can never be true. The reference keeps
// three distinct quantities where we keep one —
//
//	\@colht   : the column's total height; \textheight in single-column (:288-291)
//	\@colroom : \@colht minus the floats committed top and bottom     (:293-296)
//	\vsize    : set globally to \@colroom by the output routine, per page (:1652)
//
// — and closing that gap is a page-layout change, not a fallback.
func (e *Engine) effectiveVsize() int {
	if e.vsize > 0 {
		return e.vsize
	}
	if e.skippedCS == nil {
		e.skippedCS = map[string]int{}
	}
	e.skippedCS["gotex@vsize-fallback"]++
	return ptToSP(8.9 * 7227.0 / 100.0) // plain TeX \vsize = 8.9in
}

// pageIsUnshippable reports whether a page slice holds nothing that would make the
// page non-empty for TeX. tex.web §1000 sets page_contents to box_there only for an
// hlist, vlist or rule node; a whatsit is contributed WITHOUT doing so, and the glue,
// kerns and penalties that reach a page holding no box are discarded outright
// ("goto done1"). So \newpage — \par\penalty-10000 — before any box ships nothing.
//
// Here it shipped a blank sheet as soon as a class preamble held a \special: oupau.cls
// writes \special{papersize=210mm,297mm} (line 81), and every document that class set
// therefore opened on an empty page, its title pushed to page 2.
func pageIsUnshippable(page []node) bool {
	for _, n := range page {
		switch n.(type) {
		case glueNode, penaltyNode, kernNode, specialNode, pageCounterSetNode:
		default:
			return false
		}
	}
	return true
}

// findPageBreak returns the exclusive end index of the page beginning at start.
func (e *Engine) findPageBreak(list []node, start int) int {
	vsize := e.effectiveVsize()
	// ⛔ The page starts with its \topskip glue, so its height is charged BEFORE
	// anything else. Left out, the break is chosen for a page that is then handed
	// one more glue node by assemblePage and overflows by that much — and the two
	// sites would disagree about what the page holds. Both go through
	// topskipGlueFor; TestTopskipHeightAndInsertionAgree asserts it.
	// page_total starts at the \topskip glue's width; page_depth at zero, since
	// glue zeroes it (tex.web:19550) and nothing has been contributed yet.
	page := pageSoFar{total: e.topskipHeightAt(list, start)}
	maxDepth := e.pageMaxDepth()
	sawFootnote := false
	best := -1
	least := math.Inf(1)
	for i := start; i < len(list); i++ {
		if ok, pen := legalPageBreak(list, i, start); ok {
			// ⛔⛔ THE BADNESS IS COMPUTED FIRST, EVEN FOR A FORCED BREAK, because
			// tex.web:19553-19560 computes b before it looks at pi at all, and the
			// FIRST thing it tests is b, not the penalty:
			//
			//	if b<awful_bad then
			//	  if pi<=eject_penalty then c:=pi
			//	  …
			//	else c:=b;
			//
			// So on a page that is already overfull beyond its shrink, a \newpage does
			// NOT get to choose the break. Its cost is awful_bad like everything else
			// on that page (:19560), it only becomes the champion if nothing better was
			// recorded (:19563, least_page_cost starts at awful_bad), and fire_up then
			// ships `best_page_break` — the earlier champion — leaving the material
			// between there and the \newpage to the next page, where the forced penalty
			// is met again.
			//
			// Returning at the forced break before computing b, as this did, put every
			// one of those overfull lines on the page the \newpage ends. Up to a whole
			// page on a document that ends a section with \newpage or \clearpage.
			// (go-tex/engine#695)
			b := page.badnessOf(vsize)
			forced := pen <= -10000
			// ⛔ awful_bad, not +Inf: tex.web:19556-19560 compares b against
			// awful_bad as a NUMBER, and :19572 fires the page when the cost reaches
			// it. A page whose excess exceeds its own shrink is beyond saving; one
			// that is merely tall is not.
			//
			// ⛔⛔ AND THIS IS THE ONLY THING THAT FIRES A FULL PAGE. build_page has no
			// "the total passed the goal" test anywhere (tex.web:19425-19432 loops
			// until the contribution list is empty; :19572 fires on c=awful_bad or a
			// forced penalty, and nothing else). This loop also returned as soon as
			// page_total crossed \vsize, at whatever node did the crossing — which
			// throws away the half of badnessOf that exists for exactly this moment:
			// a page is overfull when its excess beats its SHRINK, not when it is
			// merely taller than \vsize. With the early return in place, every page
			// whose glue could have been tightened stopped one item short, and the
			// shrink was computed and then never consulted.
			// insert_penalties >= 10000 makes c awful_bad whatever b is (tex.web §1005,
			// "if insert_penalties>=10000 then c:=awful_bad"), a forced break included.
			if b >= awfulBad || page.insertPenalties >= 10000 { // overfull, or a note that did not fit
				if best >= 0 {
					return best
				}
				return i
			}
			// c := pi <= eject_penalty fires the page here (:19557, :19572), but it takes
			// the champion only if c <= least_page_cost: an earlier breakpoint that a
			// negative insert_penalties made cheaper still is where the page ends.
			if forced {
				if float64(pen) <= least {
					return i
				}
				return best
			}
			// ⛔⛔ A PAGE THAT IS INFINITELY BAD COSTS `deplorable`, AND THE PENALTY DOES
			// NOT BUY IT BACK. tex.web:19556-19560 is a three-way choice, not a sum:
			//
			//	if pi<=eject_penalty then c:=pi
			//	else if b<inf_bad then c:=b+pi+insert_penalties
			//	else c:=deplorable
			//
			// The middle line — the one this had — applies ONLY while b < inf_bad. Once
			// the page is infinitely bad, every breakpoint on it costs the same 100000
			// whatever penalty sits there, so TeX stops letting a negative penalty make a
			// nearly-empty page look attractive. Summing instead, as this did, scored a
			// \penalty-300 on a badness-10000 page at 9700 — cheaper than a perfectly
			// full page at any positive penalty.
			//
			// ⚠ AND IT CHANGES NOTHING ON THE CORPUS, MEASURED TWICE. 154 arXiv papers
			// against tectonic, on this page builder and again on the one that fires a
			// page at a breakpoint rather than at the node that crosses \vsize (#693):
			// ZERO documents moved, both times — not an unchanged Σ that hides
			// compensating moves, zero displacement.
			//
			// This comment first claimed the rule was "the arithmetic behind" the three
			// measured regressions of #685, #690 and #691, which are all negative
			// penalties faithful to latex.ltx. That is an explanation nothing supports:
			// it was written before the sweep and the sweep refused it. The reason the
			// clause cannot reach those cases is visible in the rule itself — ties go to
			// the LATER breakpoint (`c <= least`), so when every candidate on a hopeless
			// page costs the same deplorable, the champion is the same one the sum would
			// have picked. It bites only where a negative penalty sits EARLIER than a
			// zero-penalty breakpoint on a page that stays infinitely bad, which the
			// test below builds deliberately and the corpus does not contain.
			//
			// It ships as a port, not as a fix: the equality oracle is tex.web, and a
			// faithful rule with no measured effect is worth more than an unfaithful one
			// with none.
			c := b + float64(pen) + float64(page.insertPenalties)
			if b >= infBad {
				c = deplorable
			}
			if c <= least {
				least, best = c, i
			}
		}
		// ⛔ A NOTE LOWERS THE GOAL; IT IS NOT PAGE_TOTAL. tex.web:19638 and
		// 19652-19655 (§1009, §1008): "Create a page insertion node" does
		// page_goal:=page_goal-h-width(skip n), and each later insert does
		// page_goal:=page_goal-h, with h the note's height (plus depth, an ins node
		// holds the vpacked box). page_total and page_depth do not move, so a note
		// does not reach the page's depth. But the FIRST note of a page also adds the
		// stretch and shrink of \skip\footins to the page's glue (§1009), so it DOES
		// change how far the page can stretch or shrink: pdflatex, skip 9pt plus 4pt
		// minus 2pt, prints "t=106.0 plus 8.0 g=550.0" before the note and
		// "t=118.0 plus 13.0 minus 2.0 g=531.45999" after it.
		//
		// \skip\footins is what the FIRST note of a page costs beyond its own height,
		// charged once (a flat 16pt per note reserved room nobody used: measured
		// against tectonic on a page of four footnotes, our foot area ended 45pt
		// above the bottom of the text block, and the body gave up 88.9pt against
		// the reference's 35.9).
		if fn, isFn := list[i].(footnoteNode); isFn {
			page.insertNote(fn, !sawFootnote, e.footinsGlue(), vsize)
			sawFootnote = true
			continue
		}
		page.add(list[i], maxDepth)
	}
	// ⛔⛔ THE END OF THE LIST IS A BREAKPOINT, AND IT IS WHAT FIRES THE LAST PAGE.
	// This is not an afterthought to the change above: with build_page's own firing
	// rule and nothing else, a page that overflows with no breakpoint left after it
	// would simply never fire. tex.web:20486-20500 is how TeX gets there —
	//
	//	tail_append(new_null_box); width(tail):=hsize;
	//	tail_append(new_glue(fill_glue));
	//	tail_append(new_penalty(-@'10000000000));
	//	build_page;
	//
	// \end does not hand the residue to the shipper. It appends an empty box, a
	// \vfill and a forced penalty and runs build_page ONE MORE TIME, so the last
	// page is decided at a real breakpoint like every other page. Two details of
	// that fixture matter here and both are read off the order in :19457-19470:
	//
	//   - the null box charges the pending page_depth into page_total (:19519), so
	//     the depth of the last box on the page is finally paid;
	//   - the \vfill is a legal breakpoint whose badness is taken BEFORE its own
	//     stretch is added (update_heights runs after the champion test), so the
	//     \vfill does not rescue a page that is already too tall.
	//
	// So: an overfull page fires at its champion, and a page that still fits keeps
	// everything to the end. 0x3FFFFFFF is awful_bad, @'7777777777 in WEB.
	// That forced penalty costs awful_bad too when insert_penalties >= 10000
	// (tex.web §1005), so a note that did not fit fires the page at its champion.
	final := page
	final.total += final.depth
	final.depth = 0
	if best >= 0 && (final.badnessOf(vsize) >= 0x3FFFFFFF || final.insertPenalties >= 10000) {
		return best
	}
	return len(list)
}

// pageMaxDepth is TeX's page_max_depth: \maxdepth as it stood when the page specs
// were frozen (tex.web:19376 and freeze_page_specs).
//
// ⛔ Zero is a VALUE here, not a missing reading. INITEX leaves \maxdepth at 0pt
// and plain.tex sets 4pt, article 5pt (size10.clo, .5\topskip); a cap of 0 charges
// every descender immediately, which is what this engine did everywhere before.
// So a default of 0 is both faithful and the control: the same document with
// \maxdepth=0pt must paginate as it did, and only a document that sets \maxdepth
// gains the line back.
//
// A NEGATIVE \maxdepth is legal (tex.web:18944-18946 raises it explicitly) and
// needs no special case: the cap in pageSoFar.add then charges page_total MORE
// than the box's depth, which is what TeX does.
func (e *Engine) pageMaxDepth() int {
	d, _ := e.namedDimen("maxdepth")
	return d
}

// legalPageBreak reports whether index i is a legal page breakpoint and its
// penalty: a penalty node (< 10000), or glue that follows box-like material.
func legalPageBreak(list []node, i, start int) (bool, int) {
	switch n := list[i].(type) {
	case penaltyNode:
		if n.penalty >= 10000 {
			return false, 0
		}
		return true, n.penalty
	case glueNode:
		if i > start && precedesBreak(list[i-1]) {
			return true, 0
		}
	}
	return false, 0
}

// precedesBreak is TeX's precedes_break, and it is a test on the node TYPE:
//
//	@d precedes_break(#)==(type(#)<math_node)        tex.web:3109
//
// `math_node = 9` (`:3092`), so it is true for every type below it: hlist 0, vlist 1,
// rule 2, ins 3, mark 4, adjust 5, ligature 6, disc 7 — and **whatsit 8** (`:3085`).
// build_page applies it to the last node already on the page before it will accept a
// glue node as a breakpoint (`:19496`).
//
// ⛔⛔ THIS MUST AGREE WITH vHeightDepth ABOUT WHAT A BOX IS, and the predicate it
// replaced did not. vHeightDepth calls twelve kinds of node box-like — boxes, rules,
// chars, display maths, spans, images, frames, decorations, transforms, both kinds of
// link and a footnote — and charges each one's height and depth to page_total as TeX
// charges an hlist's. The breakpoint test named FOUR of them. So the page builder
// would add an image's height to the page and then refuse to break after it: a page
// carrying a figure, a framed block or a link kept growing past the only place TeX
// would have stopped it. Two functions that classify the same node must classify it
// the same way, and the way to make that true is to have one of them answer, not to
// keep two lists in step.
//
// ⚠ mathNode is the one place this engine's model and TeX's numbering disagree, and
// box-like is the right answer here: TeX's math_node is an inline on/off marker that
// lives in a HORIZONTAL list and never reaches the main vertical list, while a
// mathNode on this engine's vertical list is a display equation — which TeX sets as
// an hlist, type 0.
func precedesBreak(n node) bool {
	// A whatsit is type 8 and 8 < 9: \special, \write and friends do not stop a break
	// from being taken after them. They are not box-like, so vHeightDepth says
	// nothing about them.
	if _, ok := n.(specialNode); ok {
		return true
	}
	// A mark is type 4, and 4 < 9: the list above this function names it ("ins 3,
	// mark 4, adjust 5"), so a break may be taken after one. The first version of
	// marks answered false here, because a markNode is not box-like and nothing
	// else claimed it.
	//
	// ⛔ THIS IS FAITHFUL AND IT FIXED NOTHING, which is worth saying where the
	// line is rather than only in a commit. It was written as the cause of a
	// measured regression — 2405.05720 going 9 pages to 10 with its ink identical
	// — and the re-sweep came back byte-for-byte the same, 273 and 46 again. The
	// real cause was a `\mark` in a class PREAMBLE being contributed to the main
	// vertical list (see doMark). Kept because the reference says mark precedes a
	// break and the engine should agree, not because it repaired that paper.
	if _, ok := n.(markNode); ok {
		return true
	}
	if _, ok := n.(shipPicNode); ok {
		return true
	}
	_, _, kind := vHeightDepth(n)
	return kind == vBoxLike
}

// skipDiscardable is where a page starts at or after list[i]: past every glue,
// kern and penalty that comes before the page's first box.
//
// ⛔⛔ A MARK, A WHATSIT OR AN INSERT DOES NOT END THE DISCARD. tex.web:19495-19502
// drops a glue, kern or penalty node while page_contents < box_there, and only a
// box or a rule raises it to box_there (:19509-19516). A mark or a whatsit is
// contributed without touching page_contents, and an insert raises it no higher
// than inserts_only, so the glue AFTER any of them is still thrown away. This
// stopped at the first node that was not glue, kern or penalty, and every amsart
// paper opens its list with one: \thispagestyle{plain} (amsart.cls:1894) is a
// pageStyleNode here. The \section beforeskip behind it, .7\linespacing = 8.40pt,
// stayed on the page and set the first heading that much below tectonic's.
//
// The nodes that are kept are MOVED, in their own order, to sit just before the
// first box, and the index returned is the first of them; the discarded run is
// left behind it. That rewrites list[i:box] in place, which is safe because
// nothing in that run is ever drawn or measured once the page starts after it, and
// doing it again finds it already in order. The box is what topskipFirstHeight
// calls one, so \topskip's search and this one end at the same node.
func skipDiscardable(list []node, i int) int {
	end := i
	for end < len(list) {
		if _, isBox := topskipFirstHeight(list[end]); isBox {
			break
		}
		end++
	}
	// Stable partition of list[i:end]: discardables first, then everything kept.
	keep := make([]node, 0, end-i)
	w := i
	for j := i; j < end; j++ {
		switch list[j].(type) {
		case glueNode, penaltyNode, kernNode:
			list[w] = list[j]
			w++
		default:
			keep = append(keep, list[j])
		}
	}
	copy(list[w:end], keep)
	return w
}

// trimTrailingGlue drops trailing glue/penalty/kern from a page's material.
func trimTrailingGlue(page []node) []node {
	for len(page) > 0 {
		switch page[len(page)-1].(type) {
		case glueNode, penaltyNode, kernNode:
			page = page[:len(page)-1]
		default:
			return page
		}
	}
	return page
}

// trimPageEnd is trimTrailingGlue for a page that will be PACKED to \vsize: it keeps
// the last glue with infinite stretch of the trimmed run.
//
// ⛔ TeX DISCARDS ONLY THE BREAK NODE AND WHAT FOLLOWS IT (tex.web:19835-19837); the
// glue before it stays on the page, which is how \vfill\penalty-10000 (\clearpage,
// \end{document}) makes a short page keep its natural height: the fill takes the
// slack. Dropping it was harmless while every page was \raggedbottom — its
// \@textbottom fil took the slack instead — and wrong the moment a page is
// \flushbottom, which every twoside class asks for: the last page then stretched
// its own glue to \textheight (amshead, 151pt gaps). A run that holds no such glue,
// and a page that would be empty without it, are trimmed exactly as before.
func trimPageEnd(page []node) []node {
	base := trimTrailingGlue(page)
	if len(base) == 0 {
		return base
	}
	for i := len(page) - 1; i >= len(base); i-- {
		if g, ok := page[i].(glueNode); ok && g.spec.stretchOrder >= 1 && g.spec.stretch > 0 {
			return page[:i+1]
		}
	}
	return base
}

// splitVList splits a vertical list at the first break that keeps the height within
// vsize, returning the taken part and the remainder AS IT STANDS.
//
// It is TeX's vert_break, and the division of labour is TeX's too: vert_break chooses
// the break and touches nothing, and it is vsplit that calls prune_page_top on the
// remainder afterwards (tex.web:19059 then 19062). Keeping the pruning out of here is
// not tidiness — multicols slices through this function as well, and its slices must
// NOT be pruned. The oracle established that; balanceVList records it with the
// numbers.
//
// The running height is page_total and page_depth kept apart, capped at
// \splitmaxdepth: vert_break's cur_height and prev_dp with its d argument
// (tex.web:18959-18968), and vsplit passes split_max_depth for that d
// (tex.web:19059). Summing the two refuses a column that fills exactly, for the
// reason written on pageSoFar.
//
// ⚠ The break is still FIRST-FIT and not vert_break's least-cost choice, so a
// \penalty inside the list is not honoured. That is a second divergence with its own
// witness (a \penalty that should move a break) and it is deliberately not addressed
// here: two mechanisms in one change cannot be attributed, and this repository has
// already paid for a fix in two halves whose halves were never mutated separately.
func (e *Engine) splitVList(list []node, vsize int) ([]node, []node) {
	maxDepth := e.splitMaxDepth()
	var page pageSoFar
	for i, n := range list {
		probe := page
		probe.add(n, maxDepth)
		if probe.total > vsize && page.total > 0 {
			// ⛔⛔ THE GLUE OR KERN AT THE BREAK IS DISCARDED, and removing this line
			// is what misaligned multicols' columns. vert_break itself discards
			// nothing — vsplit prunes afterwards — but multicols does not prune, so
			// this is the only thing that keeps the leftover glue off the head of the
			// next column. Taken out, the witness went from the oracle's ten SHARED
			// baselines to twenty offset ones, median step 2.58pt instead of 11.96.
			switch n.(type) {
			case glueNode, kernNode:
				return list[:i], list[i+1:]
			}
			return list[:i], list[i:]
		}
		page = probe
	}
	return list, nil
}

// splitMaxDepth is \splitmaxdepth, the cap vsplit passes to vert_break
// (tex.web:19059). Zero is a value, not a missing reading, exactly as for \maxdepth:
// see pageMaxDepth.
func (e *Engine) splitMaxDepth() int {
	d, _ := e.namedDimen("splitmaxdepth")
	return d
}

// doVsplit handles \vsplit<n> to <dimen>: split box register n's vbox to the
// given height, returning the top part (packed to that height) and leaving the
// remainder in register n. Returns nil if the register is void or the syntax is
// malformed.
func (e *Engine) doVsplit() *boxNode {
	n := e.scanInt()
	if !e.scanKeyword("to") {
		return nil
	}
	h := e.scanDimen()
	src := e.getBox(n)
	if src == nil {
		return nil
	}
	// vert_break chooses the break, and then vsplit prunes the remainder
	// (tex.web:19059 then 19062) — in that order and here, not inside splitVList,
	// because multicols shares the splitter and must not be pruned. The register then
	// gets the list TeX would put there: no discarded glue, a \splittopskip above its
	// first box, vpacked at its natural height (tex.web:19064).
	top, rest := e.splitVList(src.list, h)
	rest = e.prunePageTop(rest)
	if len(rest) == 0 {
		e.setBox(n, nil)
	} else {
		e.setBox(n, vpackSP(rest, packNatural, 0))
	}
	return vpackSP(top, packTo, h)
}

// RenderPages renders each page of the main vertical list to its own SVG string.
func (e *Engine) RenderPages(margin float64) []string {
	pages := e.Pages()
	vmargin := e.renderVMargin(margin)
	paperW, paperH, _ := e.paperSizePt()
	out := make([]string, len(pages))
	for i, p := range pages {
		out[i] = renderBoxSVG(p, margin+spToPt(p.pageShift), vmargin, paperW, paperH, e.renderFont(), e.pageFill())
	}
	return out
}
