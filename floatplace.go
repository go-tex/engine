// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"os"
	"sort"
	"strconv"
	"strings"
)

// This file implements real single-column float placement (figure/table), correcting the
// engine's long-standing simplification of typesetting floats INLINE where they appear.
// Real LaTeX collects a float into a box and places it at the TOP (or bottom, or on a
// float page) of a page, deferring it to a later page when it does not fit with at least
// \textfraction of text; a float-heavy document therefore paginates to MORE pages than
// the inline packing gives (measured: 2606.18084, figure-heavy, gotex 48pp inline vs
// tectonic 56). This attacks that under-pagination while rendering figures where TeXLive
// puts them (page top/bottom, float pages) rather than inline where written.
//
// It is ON by default; GOTEX_FLOATS=0 restores the inline path, where the float macros
// keep their untouched classic inline definitions (LaTeX2eClassLead), the
// FloatPlacementSubstrate is never loaded and Pages() never dispatches here. Measured
// over the 157 arXiv papers with a tectonic reference, placing floats and letting a
// figure state its own size (see figureDeclaredSize) beats setting them inline: Σ page
// error 616 → 586, papers within TWO pages 83 → 93, the median document 2 pages out
// either way. The yardstick is RENDERING and page count against tectonic, not the
// word-position mean: a float moved to the top of its page displaces every word below
// it, which that mean reads as divergence even when the page is now right.
//
// Reference parameters, read from latex.ltx \@xfloat / \@addtocurcol via tectonic
// \meaning: default placement `tbp`; \topfraction .7, \bottomfraction .3, \textfraction
// .2, \floatpagefraction .5; \topnumber 2, \bottomnumber 1, \totalnumber 3; \floatsep
// 12pt, \textfloatsep 20pt, \intextsep 12pt. This increment covers the standard figure/
// table environments (single column); figure*/table* keep the two-column band path
// (twocolumn.go). An [h] float is tried at its anchor first and, when the page being
// built has no room left, deferred as `ht` to the top of the next page (ltoutput.dtx
// \@addtocurcol 4125-4232, \@resethfps 5900-5914; a float is never split); only
// float.sty's [H] stays truly inline.

// floatsEnabled reports whether the real float placer (this file) is active. It is the
// default; GOTEX_FLOATS=0 opts back out to the inline path.
func floatsEnabled() bool { return os.Getenv("GOTEX_FLOATS") != "0" }

// FloatPlacementSubstrate routes the figure/table environments through the placer. It is
// loaded by LoadLaTeX ONLY when floatsEnabled(), so with the flag off the environments
// keep their untouched LaTeX2eClassLead definitions and the default output is unchanged.
// It redefines only \@float (not \@dblfloat, which keeps its two-column band path, nor
// \end@float, whose group would leak): \@float is the class float mechanism every
// figure/table funnels through and the point that SURVIVES \documentclass — a class
// redefines \figure to \@float{figure} at \documentclass time but leaves \@float itself
// the base one. \gotex@inlinefloat reproduces the classic inline begin-code for the
// two-column / [h] fall-back path (@ a letter, so \@captype / \@ifnextchar are real
// control sequences).
//
// @ is already a letter here (this loads after AMSClassSubstrate, which — like this
// substrate — defines @-names with no \makeatletter), and LoadFormat does NOT save and
// restore catcodes, so this must NOT emit a \makeatother: doing so would flip @ to
// catother for everything loaded afterwards and for a bare New()+LoadLaTeX() document,
// breaking later \@-name control sequences. It leaves @ a letter, exactly as the default
// (substrate-free) end of LoadLaTeX does.
const FloatPlacementSubstrate = `
% \intextsep goes BOTH above and below a float the output routine sets in the running
% column — latex.ltx:15675-15678, \@addtocurcol:
%
%	\vskip \intextsep  \box\@currbox  \penalty\interlinepenalty  \vskip\intextsep
%
% The closing half is put on \end@float HERE, inside this group, so it applies to the
% INLINE path only: \end@float is shared with the captured-float path, where the
% output routine supplies the space instead, and giving it \intextsep there cost 15892
% glyphs when it was tried. The \endgroup restores the shared definition.
%
% Measured against tectonic, ink to ink from a figure[h]'s caption to the next line of
% text: reference 17.28pt, ours 9.60 with the \medskip \end@float carried.
\def\gotex@setminipage{\@minipagetrue\everypar{\@minipagefalse\everypar{}}}
\long\def\gotex@inlinefloat#1{\par\addvspace\intextsep\begingroup\gotex@singlespace\def\end@float{\par\endgroup\addvspace\intextsep}\centering\def\@captype{#1}\@ifnextchar[\@gobbleopt\relax}
\def\@float#1{\gotex@floatbegin{#1}}
`

// floatNode marks a captured float in the main vertical list: its rendered box, the
// placement bits from the optional [tbp!h] argument (default "tbp"), and its anchor
// position (filled by pagesWithFloats). The page builder relocates it to a page top or
// bottom, or defers it to a float page.
type floatNode struct {
	box   *boxNode
	place string // placement bits (h/t/b/p), lower-cased; "" means default "tbp"
	kind  string // caption type: "figure" or "table" — floats of one type keep their order
}

func (*floatNode) isNode() {}

// doFloatBegin implements the redefined \@float (kind = the caption type, "figure" or
// "table"). It runs only when the placer is enabled. The placer is single-column, so
// inside a two-column region, for an [h]/[H] (here) float, or a non-standard \@float box,
// it hands the type to the inline helper — exactly the classic behaviour. Otherwise it
// captures the float environment's body (delimited by \end{\@currenvir}) into a box and
// contributes a floatNode for pagesWithFloats to place.
func (e *Engine) doFloatBegin() {
	kind := e.readBraceNameX() // caption type: "figure" or "table"
	place := "tbp"
	// The lookahead must NOT expand: \@ifnextchar uses \futurelet. Expanding it
	// runs a \begin{subfigure} that follows immediately, which reassigns
	// \@currenvir and sends this float down the inline path with no \@captype —
	// see scanOptBracketToksNoExpand for the whole shape.
	forceHere := false // [H] (float.sty): truly inline, never floated
	if toks, ok := e.scanOptBracketToksNoExpand(); ok {
		for _, t := range toks {
			if !t.cs_ && t.ch == 'H' {
				forceHere = true
			}
		}
		if s := placementBits(toks); s != "" {
			place = floatSpecifier(s)
		}
	}
	// Capture is only safe when \@float is the body of a STANDARD float environment
	// (\@currenvir is figure/table/figure*/table*): then \end{\@currenvir} bounds the
	// body. A class that calls \@float itself for a non-standard box (neurips's
	// \@float{noticebox}) leaves \@currenvir as the enclosing environment, so capturing
	// would collect to the wrong \end and swallow the document. Such calls, [H] floats
	// and everything in a two-column region stay INLINE. An h float is captured like
	// any other: the placer sets it at its anchor when it fits and defers it otherwise.
	// A float type declared by \newfloat (algorithm, program, …) is its own environment,
	// so env == kind bounds its body just as figure/table do.
	env := e.currentEnvName()
	if e.inTwoColumnRegion() || forceHere || !(isStandardFloatEnv(env) || env == kind) {
		// The [placement] was consumed above, so the inline helper just typesets the body.
		e.push(append([]tok{csTok("gotex@inlinefloat")}, braceNameToks(kind)...))
		return
	}
	e.define("@captype", &meaning{kind: mMacro, body: stringToToks(kind)}, true)
	body := e.collectEnvBody(env)
	// The body is a BOX being built, so what it assigns must stay inside it: \@xfloat
	// sets the float in \vbox\bgroup…\egroup (latex.ltx:12950), and the engine's own
	// inline \@float opens a \begingroup that \end@float closes. Capturing the body
	// and running it with no group of its own let an assignment escape into the
	// document. One real paper shows the cost: a figure holding
	// \put(-0.33\textwidth,0.5\textwidth){…} — \put undefined, so \textwidth reads as
	// the start of an assignment and takes the missing number as zero — left \hsize
	// at 0pt for the remaining 230 pages, which then set ONE WORD PER LINE and ran to
	// 1439 pages against a reference of 333.
	e.beginGroup()
	e.singleSpaceUnderSetspace() // setspace.sty:425-430, \@xfloat
	// \@xfloat runs \@floatboxreset, whose \@setminipage makes the first list inside the
	// box skip its \topsep (latex.ltx \@floatboxreset); without it a `center` at the top
	// of a float body added 10pt that tectonic does not have.
	pre := []tok{csTok("gotex@setminipage")}
	if kind == "algorithm" {
		// #968: the inline path applied the class's \@floatboxreset; so must the box.
		pre = append(pre, csTok("@algfloatreset"))
	}
	box := e.typesetGroupToVbox(append(append(pre, csTok("centering")), body...))
	e.endGroup()
	box.width = e.hsize
	e.contribute(&floatNode{box: box, place: place, kind: kind})
}

// floatSpecifier applies \@resethfps (ltoutput.dtx:5900-5914): a float asked for with
// `h` alone, or `!h` alone, is changed to `ht` / `!ht` ("`h' float specifier changed to
// `ht'"), so that one which does not fit where it was written goes to the top of the
// next page instead of waiting for a float page it never asked for.
func floatSpecifier(bits string) string {
	// \@fpstype is built from the letters whatever their order, so [h!] is [!h] (the
	// "!" is only a flag, ltoutput.dtx \@xfloat): strip it wherever it stands.
	if strings.ReplaceAll(bits, "!", "") == "h" {
		return bits + "t"
	}
	return bits
}

// canGoHere reports whether a float's specifier lets it be tried at its anchor first:
// \@addtocurcol (ltoutput.dtx:4218-4227) puts the float in the running column when
// `\ifodd\count\@currbox` (the `h` bit) and \@colroom > \@reqcolroom + \intextsep.
func canGoHere(place string) bool { return strings.ContainsRune(place, 'h') }

// inTwoColumnRegion reports whether the material being set right now belongs to a
// two-column region — the single-column placer must leave those to the column pager.
// A \onecolumn region counts as ONE column: merely having regions at all does not make
// the page two-column, and reading it that way sent every float of an ordinary article
// back to the inline path as soon as the column machinery was live.
func (e *Engine) inTwoColumnRegion() bool {
	if e.twoColumn {
		return true
	}
	if n := len(e.colRegions); n > 0 {
		return e.colRegions[n-1].cols > 1
	}
	return false
}

// hasTwoColumnRegion reports whether any region of the document is set in two columns.
func (e *Engine) hasTwoColumnRegion() bool {
	for _, r := range e.colRegions {
		if r.cols > 1 {
			return true
		}
	}
	return false
}

// isStandardFloatEnv reports whether name is one of the standard float environments,
// whose \end bounds a capturable body.
func isStandardFloatEnv(name string) bool {
	switch name {
	case "figure", "figure*", "table", "table*":
		return true
	}
	return false
}

// currentEnvName is the value of \@currenvir (the environment \begin opened), used to end
// the captured float body at the matching \end. Falls back to the caption type's plain
// name when \@currenvir is unset.
func (e *Engine) currentEnvName() string {
	if n, ok := e.currentEnvir(); ok {
		return n
	}
	return "figure"
}

// currentEnvir is \@currenvir — the environment \begin opened — and whether it is
// set at all. Callers that have no sensible fallback (\lrbox reached through a
// class's own environment) need the second result: currentEnvName's "figure" would
// be a wrong guess for them, not a neutral one.
func (e *Engine) currentEnvir() (string, bool) {
	m := e.eq["@currenvir"]
	if m == nil {
		return "", false
	}
	var b []rune
	for _, t := range m.body {
		if !t.cs_ {
			b = append(b, t.ch)
		}
	}
	if len(b) == 0 {
		return "", false
	}
	return string(b), true
}

// kindDeferred reports whether a float of this caption type is still waiting, which
// forbids a later one of the same type from being placed first (\@bitor\@currtype
// \@deferlist in \@addtocurcol): figure 3 must never appear before figure 2.
func kindDeferred(deferred []anchoredFloat, kind string) bool {
	for _, af := range deferred {
		if af.f.kind == kind {
			return true
		}
	}
	return false
}

// mvlHasFloats reports whether the main vertical list carries any captured floatNode.
func (e *Engine) mvlHasFloats() bool {
	for _, n := range e.mvl {
		if _, ok := n.(*floatNode); ok {
			return true
		}
	}
	return false
}

// floatClass is a float's resolved placement preference, derived once from its bits.
type floatClass struct {
	allowTop, allowBot, allowPage bool
	// urgent is the "!" of [!t]: LaTeX records the placement in \@fpstype with 16
	// ADDED when there is no "!" (latex.ltx:12990), and every fraction test is
	// guarded by \ifnum\@fpstype<\sixt@@n. \@flsettextmin (l.15929) is the plainest
	// of them:
	//
	//	\ifnum \@fpstype<\sixt@@n  \@textmin \z@  \else  \@textmin \textfraction\@colht  \fi
	//
	// So "!" means: ignore \textfraction, \topfraction, \bottomfraction and the
	// per-area counts — place it here if it fits the page at all.
	urgent bool
}

// classifyFloat resolves a float's placement bits (default "tbp") into the areas it may go.
func classifyFloat(place string) floatClass {
	if place == "" {
		place = "tbp"
	}
	return floatClass{
		allowTop:  strings.ContainsRune(place, 't'),
		allowBot:  strings.ContainsRune(place, 'b'),
		allowPage: strings.ContainsRune(place, 'p'),
		urgent:    strings.ContainsRune(place, '!'),
	}
}

// allUrgent reports whether every float in the list carries "!". An empty list is
// vacuously urgent, which is what makes a page of only-urgent tops keep no text
// minimum while a page mixing them with an ordinary float still does.
func allUrgent(fs []anchoredFloat) bool {
	for _, af := range fs {
		if !af.c.urgent {
			return false
		}
	}
	return true
}

// clearBarrierPenalty is the penalty \clearpage ends with: -\@Mi (latex.ltx
// \clearpage: \newpage \write\m@ne{} \vbox{} \penalty -\@Mi). It is a forced break
// like \newpage's -10000 and the one thing that tells the two apart.
const clearBarrierPenalty = -10001

// isClearBarrierAt reports whether list[i] is a \clearpage's closing penalty.
func isClearBarrierAt(list []node, i int) bool {
	if i < 0 || i >= len(list) {
		return false
	}
	p, ok := list[i].(penaltyNode)
	return ok && p.penalty <= clearBarrierPenalty
}

// anchoredFloat pairs a captured float with the text position it was written at.
type anchoredFloat struct {
	f  *floatNode
	c  floatClass
	at int // index into the text stream where the float appeared
	// seq is the order of appearance, which breaks ties between floats met at the
	// same place in the stream (\@deferlist order).
	seq int
}

// pagesWithFloats paginates a main vertical list carrying floatNodes: each page opens
// with the top floats reached so far (subject to \topnumber and \topfraction) and closes
// with any bottom floats (\bottomnumber, \bottomfraction); the text fills the height left
// between them, and floats that do not fit — or ask for [p] — defer to a float page. It
// is the float-aware counterpart of paginateSingleList, built on the same findPageBreak
// cost breaker so text is never over-packed or lost.
func (e *Engine) pagesWithFloats() []*boxNode {
	vsize := e.effectiveVsize()
	// Read from the class, never restated here: see floatFraction below.
	// TeX multiplies a dimension by a decimal factor in scaled arithmetic: the decimal
	// becomes round(x*65536)/65536 (round_decimals) and xn_over_d truncates the product,
	// so \textfraction 0.2 of a 400pt column is 79.99878pt, not 80pt. A test such as
	// \@colroom > \@reqcolroom (ltoutput.dtx:6016) is decided by that last scaled point:
	// pdfTeX (TeX Live 2025) sets a 300pt [t] float on page 2 here, where 400 > 300+80+20
	// would refuse it (go-tex/engine#1032).
	frac := func(name string, def float64) int {
		f := int64(e.floatFraction(name, def)*65536 + 0.5)
		return int(int64(vsize) * f / 65536)
	}
	topCap := frac("topfraction", 0.7)
	botCap := frac("bottomfraction", 0.3)
	textMin := frac("textfraction", 0.2)           // a page mixing floats and text keeps this much text
	floatPageMin := frac("floatpagefraction", 0.5) // a float page must be this full
	topMax := e.floatCount("topnumber", 2)
	botMax := e.floatCount("bottomnumber", 1)
	totalMax := e.floatCount("totalnumber", 3)
	flTrace("colht = %s, topfraction room = %s, bottomfraction room = %s, textmin = %s",
		spToStr(vsize), spToStr(topCap), spToStr(botCap), spToStr(textMin))
	flTrace("topnumber = %d, bottomnumber = %d, totalnumber = %d, floatsep = %s, textfloatsep = %s",
		topMax, botMax, totalMax, spToStr(e.floatSep()), spToStr(e.textFloatSep()))

	// Split the floats out of the text stream, remembering each float's anchor.
	var text []node
	var floats []anchoredFloat
	for _, n := range e.mvl {
		if fn, ok := n.(*floatNode); ok {
			floats = append(floats, anchoredFloat{f: fn, c: classifyFloat(fn.place), at: len(text), seq: len(floats)})
		} else {
			text = append(text, n)
		}
	}

	flTrace("%d flottant(s) extraits du flux, %d nœud(s) de texte", len(floats), len(text))

	var pages []*boxNode
	var deferred []anchoredFloat // floats reached but not yet placed (FIFO)
	// ⛔ PAGE ONE STARTS AT ITS FIRST BOX HERE TOO. While page_contents is empty,
	// build_page DISCARDS a glue, kern or penalty outright (tex.web:19495-19502); the
	// page proper begins when a box arrives. #698 gave paginateSingleList that start
	// (pagebuilder.go:240) and this pager kept `start := 0`, so a float document was
	// charging page one for the interline glue in front of its very first line — 5.76pt
	// on the witness below, where the reference has none.
	start, fi := skipDiscardable(text, 0), 0
	savedVsize := e.vsize

	fh := func(af anchoredFloat) int { return af.f.box.height + af.f.box.depth }

	emitFloatPage := func(items []anchoredFloat) {
		var vlist []node
		for i, af := range items {
			if i > 0 {
				vlist = append(vlist, glueNode{spec: glueSpec{width: e.floatSep()}})
			}
			vlist = append(vlist, af.f.box)
		}
		pages = append(pages, e.assemblePage(vlist, len(pages)+1))
	}

	// flushDeferred puts the deferred floats on float pages at a \clearpage, as
	// \@doclearpage's \@dofloats loop does before any later text (ltoutput.dtx): packed
	// as many as fit a page (bounded by the column height), the same packing the end-of-document
	// flush uses below. It reports that the page limit was hit.
	flushDeferred := func() (stop bool) {
		for len(deferred) > 0 && len(pages) < maxPages {
			var pageFloats []anchoredFloat
			h := 0
			for len(deferred) > 0 { // float pages are bounded by the column height, never \totalnumber (ltoutput.dtx:3792-3971)
				need := fh(deferred[0])
				if len(pageFloats) > 0 {
					need += e.floatSep()
				}
				if len(pageFloats) > 0 && h+need > vsize {
					break
				}
				h += need
				pageFloats = append(pageFloats, deferred[0])
				deferred = deferred[1:]
			}
			emitFloatPage(pageFloats)
		}
		// The page cap is part of the loop condition, so no page past it is built.
		stop = len(pages) >= maxPages
		if stop {
			e.notePageLimit()
		}
		return stop
	}

	for start < len(text) || len(deferred) > 0 || fi < len(floats) {
		// Absorb every float whose anchor has been reached into the deferred queue.
		//
		// ⛔ AN `h` FLOAT ANCHORED EXACTLY AT THE PAGE START IS NOT YET LATE: it is the
		// first thing on the page, \@addtocurcol tests it against the running column
		// (ltoutput.dtx:4150-4182) and sets it here when it fits. Absorbing it queued
		// it for the TOP of the page without that test (#985 review: 2308.07586). It
		// stays for the here-test below, and the floats behind it wait for it, so the
		// order of the queue holds.
		for fi < len(floats) && floats[fi].at <= start &&
			!(floats[fi].at == start && start < len(text) && canGoHere(floats[fi].f.place)) {
			flTrace("absorbé: flottant %d, ancre %d <= start %d, haut %s, place %q",
				fi, floats[fi].at, start, spToStr(fh(floats[fi])), floats[fi].f.place)
			deferred = append(deferred, floats[fi])
			fi++
		}
		flTrace("tour: start=%d/%d, fi=%d/%d, en attente=%d, pages=%d",
			start, len(text), fi, len(floats), len(deferred), len(pages))

		// A float taller than any top/bottom area gets its own float page immediately —
		// unless it was asked for with "!", which suppresses those fractions.
		if len(deferred) > 0 && !deferred[0].c.urgent &&
			fh(deferred[0]) > topCap && fh(deferred[0]) > botCap {
			emitFloatPage(deferred[:1])
			deferred = deferred[1:]
			if len(pages) >= maxPages {
				e.notePageLimit()
				break
			}
			continue
		}

		// If the text is exhausted, flush the remaining floats onto float pages: pack as
		// many as fit a page (bounded by the column height), which keeps a trailing run of figures
		// from each taking a near-empty page.
		if start >= len(text) {
			if len(deferred) == 0 {
				break
			}
			var pageFloats []anchoredFloat
			h := 0
			for len(deferred) > 0 { // float pages are bounded by the column height, never \totalnumber (ltoutput.dtx:3792-3971)
				need := fh(deferred[0])
				if len(pageFloats) > 0 {
					need += e.floatSep()
				}
				if len(pageFloats) > 0 && h+need > vsize {
					break
				}
				h += need
				pageFloats = append(pageFloats, deferred[0])
				deferred = deferred[1:]
			}
			emitFloatPage(pageFloats)
			if len(pages) >= maxPages {
				e.notePageLimit()
				break
			}
			continue
		}

		// Choose top floats: reached floats that allow top, within \topfraction and
		// \topnumber (2), each taken from the FRONT of the queue so document order holds.
		//
		// ⛔⛔ THE GATE IS LaTeX'S \@toproom, AND THE SEPARATION IS CHARGED TO IT.
		//
		// ltoutput.dtx:6016-6018 refuses the float unless the room left STRICTLY exceeds
		// its height:
		//
		//	\ifdim \@colroom>\@reqcolroom
		//	  \ifdim #1>\ht\@currbox  \@tempswatrue
		//
		// with #1 = \@toproom, which starts at \topfraction\@colht and is decremented by
		// the float's height PLUS \textfloatsep for the first one and \floatsep for each
		// one after it (ltoutput.dtx:6009, \ifx#2\@empty \textfloatsep \else \floatsep).
		//
		// This charged \floatsep between floats and NOTHING for the first, so the top
		// budget was 20pt more generous than LaTeX's — \textfloatsep's whole width. The
		// reference's own fltrace output on a three-figure witness, which is what
		// located it:
		//
		//	Space OK: \@toproom = 384.99832pt > 144.05998pt      ← figure 1 accepted
		//	Fail---no room: \@toproom = 220.93834pt. Ht float: 224.05998pt   ← figure 2
		//
		// 384.998 − 220.938 = 164.06 = 144.06 + 20pt. We had 385 − 144.06 = 240.94,
		// which admits a 224.06pt float; LaTeX, at 220.94, defers it to the next page.
		//
		// topUsed is kept apart from topH on purpose: topH is the float stack's own
		// height, which assembleMixedPage and the \textfraction reserve below both need,
		// and folding the separation into it would charge \textfloatsep twice.
		var top, bottom []anchoredFloat
		topH, topUsed := 0, 0
		flTrace("***Start page %d: %d flottant(s) en attente", len(pages)+1, len(deferred))
		i := 0
		topBlocked := map[string]bool{}
		for i < len(deferred) {
			af := deferred[i]
			// \@flsetnum raises a zero \@topnum or \@colnum to 1 for a "!" float
			// (ltoutput.dtx:5947-5953), so only a float without "!" meets the counts.
			// A bottom-only float ahead of this one in \@deferlist has already spent its
			// \@colnum slot (ltoutput.dtx:6118) before this float is tried.
			//
			// Only a bottom float that \@addtobot ADMITS spends the slot: a refused float
			// stays on \@deferlist and never decrements \@colnum (go-tex/engine#1032).
			// The bottom loop below is replayed on the floats ahead, with its \@botroom
			// test (ltoutput.dtx:6016-6017) and its \bottomnumber.
			botAhead, simH := 0, 0
			simBlocked := map[string]bool{}
			for _, d := range deferred[:i] {
				if !d.c.allowBot || d.c.allowTop || simBlocked[d.f.kind] {
					continue
				}
				if !d.c.urgent && botAhead >= botMax {
					simBlocked[d.f.kind] = true
					continue
				}
				room := botCap - (simH + e.bottomSeps(botAhead))
				if d.c.urgent {
					room = vsize - (simH + e.bottomSeps(botAhead))
				}
				if room <= fh(d) {
					simBlocked[d.f.kind] = true
					continue
				}
				simH += fh(d)
				botAhead++
			}
			if !af.c.urgent && (len(top) >= topMax || len(top)+botAhead >= totalMax) {
				topBlocked[af.f.kind] = true
				i++
				continue
			}
			// Same in-order rule as the bottom loop below: a float skipped here stays
			// on \@deferlist, so a later float of its type must not take the top
			// (\@bitor\@currtype\@deferlist, ltoutput.dtx:4185; \@xtryfc's
			// \@failedlist for float pages, ltoutput.dtx:3871-3892). Types count
			// separately: a table may pass a deferred figure.
			if topBlocked[af.f.kind] {
				i++
				continue
			}
			if !af.c.allowTop {
				topBlocked[af.f.kind] = true
				i++
				continue
			}
			sep := e.textFloatSep() // \textfloatsep for the first, \floatsep after it
			if len(top) > 0 {
				sep = e.floatSep()
			}
			cap := topCap
			if af.c.urgent {
				cap = vsize // "!" drops \topfraction; it must still fit the page
			}
			// \ifdim \@toproom > \ht\@currbox — strictly greater, so a float that
			// exactly fills the remaining room is deferred, as LaTeX defers it.
			if cap-topUsed <= fh(af) {
				flTrace("Fail---no room: toproom = %s. Ht float: %s (top)",
					spToStr(cap-topUsed), spToStr(fh(af)))
				break
			}
			flTrace("Space OK: toproom = %s > %s (top, sep %s)",
				spToStr(cap-topUsed), spToStr(fh(af)), spToStr(sep))
			topUsed += fh(af) + sep
			if len(top) > 0 {
				topH += e.floatSep()
			}
			topH += fh(af)
			top = append(top, af)
			deferred = append(deferred[:i], deferred[i+1:]...)
		}

		// Choose bottom floats from what is left: allow bottom, within \bottomfraction and
		// \bottomnumber (1).
		botH := 0
		i = 0
		blockedKind := map[string]bool{}
		for i < len(deferred) {
			af := deferred[i]
			// "!" floats are exempt from the counts (\@flsetnum, ltoutput.dtx:5947-5953).
			// \@colnum is spent in \@deferlist order (ltoutput.dtx:6118), so only the top
			// floats ahead of this one in that order have used a \totalnumber slot.
			topAhead := 0
			for _, t := range top {
				if t.seq < af.seq {
					topAhead++
				}
			}
			if !af.c.urgent && (len(bottom) >= botMax || topAhead+len(bottom) >= totalMax) {
				blockedKind[af.f.kind] = true
				i++
				continue
			}
			// ⛔ A float never overtakes an earlier one of its own type that stays
			// deferred: \@addtocurcol tests \@bitor\@currtype\@deferlist
			// (ltoutput.dtx:4185, 4204) and defers the float when its type is already
			// on \@deferlist. The top loop above leaves its skipped floats in the queue,
			// so they are met again here and block their type just the same.
			if blockedKind[af.f.kind] {
				i++
				continue
			}
			if !af.c.allowBot {
				blockedKind[af.f.kind] = true
				i++
				continue
			}
			// \@flcheckspace\@botroom\@botlist (ltoutput.dtx:6000-6051): \@botroom,
			// already lowered by \@flupdates (6116-6125) with the height plus
			// \textfloatsep (first) or \floatsep (later) of every float placed, must
			// STRICTLY exceed the float (6016-6017); "!" ignores that half
			// (6028-6035), as the in-page branch does.
			usedB := botH + e.bottomSeps(len(bottom))
			roomB := botCap - usedB
			if af.c.urgent {
				roomB = vsize - usedB
			}
			// The first half of \@flcheckspace (6007-6016): \@colroom, lowered by the top
			// floats AND their separations (\@flupdates, 6116-6125) and by the bottom
			// ones, must exceed the float plus \@textmin plus \textfloatsep (\floatsep
			// once the bottom list is not empty). "!" does not skip this half (6028-6035
			// only skips the \@botroom one) and sets \@textmin to zero.
			sepB := e.textFloatSep()
			if len(bottom) > 0 {
				sepB = e.floatSep()
			}
			tmB := 0 // \@textmin of a "!" float
			//
			// Only "!" floats take this test here: an ordinary float is bounded by
			// \bottomfraction, and the \textfraction eviction below stands in for this
			// test with its own order of eviction (TestEvictedFloatsRejoinTheQueueByAnchor
			// pins it); moving that to the LaTeX test is a separate change, filed as
			// go-tex/engine#1029.
			//
			// \@deferlist order (ltoutput.dtx:3712-3731): the top loop above ran over the
			// whole queue first, but LaTeX tests this float before any LATER one, so only
			// the top floats that precede it on the list lower its \@colroom
			// (go-tex/engine#1030). A later top float is then judged by the \textfraction
			// eviction below, whose replay follows the same order.
			topBefore, nBefore := 0, 0
			for _, t := range top {
				if t.seq < af.seq {
					if nBefore == 0 {
						topBefore += fh(t) + e.textFloatSep()
					} else {
						topBefore += fh(t) + e.floatSep()
					}
					nBefore++
				}
			}
			if af.c.urgent && vsize-topBefore-usedB <= fh(af)+tmB+sepB {
				flTrace("Fail---no room: colroom %s <= reqcolroom %s (addtobot)",
					spToStr(vsize-topBefore-usedB), spToStr(fh(af)+tmB+sepB))
				blockedKind[af.f.kind] = true
				i++
				continue
			}
			if roomB <= fh(af) {
				flTrace("Fail---no room: botroom = %s. Ht float: %s; later %s floats wait",
					spToStr(roomB), spToStr(fh(af)), af.f.kind)
				blockedKind[af.f.kind] = true
				i++
				continue
			}
			botH += fh(af)
			bottom = append(bottom, af)
			deferred = append(deferred[:i], deferred[i+1:]...)
		}

		reserve := topH + botH
		if topH > 0 {
			reserve += e.textFloatSep()
		}
		reserve += e.bottomSeps(len(bottom))

		// Keep at least \textfraction of the page for text: if the floats leave too little
		// room, push the last-added top float (then bottom) back to the queue for a later
		// page rather than starving the text or forcing an overfull page. A float asked
		// for with "!" sets \@textmin to zero (latex.ltx:15929), so a page carrying only
		// urgent floats keeps no text minimum.
		keep := textMin
		if allUrgent(top) && allUrgent(bottom) {
			keep = 0
		}
		//
		// LaTeX has no such eviction: \@textmin is tested once, per float, when it is
		// admitted (\@flsettextmin, ltoutput.dtx:5963-5983), and a "!" float is admitted
		// with \@textmin zero against the \@colroom the earlier floats left (the test
		// above). Shortage that the "!" floats alone cause was therefore accepted by
		// LaTeX; the eviction only applies when the ordinary floats already break the
		// minimum without them, else it would take the earlier [t] float off a page
		// LaTeX gives both.
		//
		// So the eviction is skipped only when LaTeX would admit every float of the
		// page: the floats are replayed in \@deferlist (anchor) order, each against the
		// \@colroom ALL the earlier ones left, "!" ones included, with its own \@textmin
		// and the strict test of \@flcheckspace (6016). A page of ordinary floats only
		// keeps the eviction as it was (go-tex/engine#1029).
		urgentCaused := false
		hasUrgent := false
		for _, af := range top {
			hasUrgent = hasUrgent || af.c.urgent
		}
		for _, af := range bottom {
			hasUrgent = hasUrgent || af.c.urgent
		}
		if hasUrgent {
			order := make([]anchoredFloat, 0, len(top)+len(bottom))
			isTop := map[*floatNode]bool{}
			for _, af := range top {
				order = append(order, af)
				isTop[af.f] = true
			}
			order = append(order, bottom...)
			sort.SliceStable(order, func(a, b int) bool { return order[a].seq < order[b].seq })
			room, nT, nB := vsize, 0, 0
			urgentCaused = true
			for _, af := range order {
				n := &nB
				if isTop[af.f] {
					n = &nT
				}
				sep := e.textFloatSep()
				if *n > 0 {
					sep = e.floatSep()
				}
				tm := textMin
				if af.c.urgent {
					tm = 0
				}
				if room <= fh(af)+tm+sep {
					urgentCaused = false
					break
				}
				room -= fh(af) + sep
				*n++
			}
		}
		// \@addtonextcol keeps a float only while \@toplist/\@botlist leave MORE than
		// \textfraction of the column (\ifdim ... >, ltoutput.dtx:6016): a reserve that
		// leaves exactly \textfraction is refused, so equality evicts too.
		for !urgentCaused && reserve >= vsize-keep && (len(top) > 0 || len(bottom) > 0) {
			if len(top) > 0 {
				af := top[len(top)-1]
				top = top[:len(top)-1]
				deferred = append([]anchoredFloat{af}, deferred...)
				topH -= fh(af)
				if len(top) > 0 {
					topH -= e.floatSep()
				}
				// An evicted float is deferred again, so a later float of its type
				// must not stay on this page's bottom ahead of it
				// (\@bitor\@currtype\@deferlist, ltoutput.dtx:4185). Bottom floats
				// were taken after every top float, so they follow it in the queue,
				// each at the place its anchor gives (below), not ahead of the
				// floats of other types queued between them.
				kept := bottom[:0]
				var back []anchoredFloat
				for _, b := range bottom {
					if b.f.kind == af.f.kind {
						botH -= fh(b)
						back = append(back, b)
					} else {
						kept = append(kept, b)
					}
				}
				bottom = kept
				for _, b := range back {
					j := 1
					for j < len(deferred) && deferred[j].at <= b.at {
						j++
					}
					deferred = append(deferred, anchoredFloat{})
					copy(deferred[j+1:], deferred[j:])
					deferred[j] = b
				}
			} else {
				af := bottom[len(bottom)-1]
				bottom = bottom[:len(bottom)-1]
				deferred = append([]anchoredFloat{af}, deferred...)
				botH -= fh(af)
			}
			reserve = topH + botH
			if topH > 0 {
				reserve += e.textFloatSep()
			}
			reserve += e.bottomSeps(len(bottom))
			if allUrgent(top) && allUrgent(bottom) {
				keep = 0
			} else {
				keep = textMin
			}
		}

		// If the deferred backlog is large enough to fill a float page on its own and none
		// of it could ride this page's top, emit a float page to drain it — this is what
		// stops a burst of figures from trailing far past their anchors.
		if len(top) == 0 && len(bottom) == 0 && len(deferred) > 0 {
			h := 0
			for _, af := range deferred {
				h += fh(af)
				if h >= floatPageMin {
					break
				}
			}
			if h >= floatPageMin && deferred[0].c.allowPage {
				var pageFloats []anchoredFloat
				ph := 0
				for len(deferred) > 0 { // float pages are bounded by the column height, never \totalnumber (ltoutput.dtx:3792-3971)
					need := fh(deferred[0])
					if len(pageFloats) > 0 {
						need += e.floatSep()
					}
					if len(pageFloats) > 0 && ph+need > vsize {
						break
					}
					ph += need
					pageFloats = append(pageFloats, deferred[0])
					deferred = deferred[1:]
				}
				emitFloatPage(pageFloats)
				if len(pages) >= maxPages {
					e.notePageLimit()
					break
				}
				continue
			}
		}

		// Break the text at the height left between the floats, using the real page breaker
		// (temporarily narrowing e.vsize so findPageBreak targets that height).
		pageVsize := vsize - reserve
		if pageVsize < textMin {
			pageVsize = textMin
		}
		e.vsize = pageVsize
		end := e.findPageBreak(text, start)
		e.vsize = savedVsize

		// A float written INSIDE this page is a candidate for this page's own top.
		// LaTeX contributes a float at its anchor — \@xfloat fires the output routine
		// there with \@floatpenalty — and \@addtocurcol (latex.ltx:15636) then tests it
		// against the room LEFT in the column: it goes to the top of the page being
		// built whenever \@colroom exceeds the height already set plus \textfraction
		// plus the float. That is why a figure declared halfway down a page comes out
		// at the top of THAT page. Taking only the floats anchored before the page
		// began pushed every one of them a page later, and at the end of the document
		// onto float pages of their own.
		hereN, hereTfh := 0, 0         // floats set in this column and their \@textfloatsheight
		hereKinds := map[string]bool{} // types on \@midlist
		// A float written just before a \clearpage belongs to the page the \clearpage
		// ends (its anchor is the barrier's own index), so it is tried here too.
		for fi < len(floats) && (floats[fi].at < end || (floats[fi].at == end && isClearBarrierAt(text, end))) {
			af := floats[fi]
			fi++
			// \@bitor\@currtype\@deferlist: a float may not overtake an earlier one
			// of its own type that is still waiting.
			// `h`: \@addtocurcol tries the running column FIRST (ltoutput.dtx:4218-4227,
			// \ifodd\count\@currbox) and sets the float there, between two \intextsep,
			// only when the page being built still has the room. The float is spliced
			// into the text at its anchor and the real page breaker asked where the
			// page now ends: if the break falls AFTER the float's box it fits; if not,
			// the float is not set here (a float is never split) and falls through to
			// the top-of-page test below, `h` having become `ht` (floatSpecifier).
			//
			// ⛔⛔ THE FIRST TEST OF \@addtocurcol IS FOR EVERY FLOAT, NOT ONLY `h` ONES:
			//
			//	\@flsettextmin \advance\@textmin\@textfloatsheight
			//	\@reqcolroom\@pageht \ifdim\@textmin>\@reqcolroom \@reqcolroom\@textmin\fi
			//	\advance\@reqcolroom\ht\@currbox
			//	\ifdim\@colroom>\@reqcolroom \@flsetnum\@colnum \ifnum\@colnum>\z@ …
			//
			// (latex.ltx, `\show\@addtocurcol` under tectonic). \@pageht is what the
			// page already holds up to the float's anchor — the [h] floats set earlier in
			// the column included. A float that fails goes to the deferred list; it never
			// takes the top of THIS page. Without this, a top float anchored below an [h]
			// float took the top of the page, the reserve shrank the text area, and the
			// page breaker pushed the [h] float's box (already spliced in) onto the next
			// page: the pages around it packed differently and a page was lost (#966).
			baseOK, reqBase := false, 0
			if af.at >= start && af.at <= len(text) &&
				(af.c.urgent || totalMax-len(top)-len(bottom)-hereN > 0) { // \@flsetnum\@colnum, ltoutput.dtx:5947-5953
				pg := pageSoFar{total: e.topskipHeightAt(text, start)}
				for k := start; k < af.at && k < len(text); k++ {
					pg.add(text[k], e.pageMaxDepth())
				}
				tm := int(int64(textMin) * int64(pageVsize) / int64(vsize))
				if af.c.urgent {
					tm = 0 // \@flsettextmin: "!" sets \@textmin to zero (latex.ltx:15929)
				}
				tm += hereTfh
				reqBase = pg.total
				if tm > reqBase {
					reqBase = tm
				}
				reqBase += fh(af)
				baseOK = pageVsize > reqBase
				flTrace("addtocurcol: pageht = %s, textmin+tfh = %s, reqcolroom = %s, colroom = %s, ok = %v",
					spToStr(pg.total), spToStr(tm), spToStr(reqBase), spToStr(pageVsize), baseOK)
			}
			// \@addtocurcol sends a float whose type is already on \@botlist to
			// \@addtobot before it tries the running column (ltoutput.dtx:4204-4212);
			// \@addtotoporbot then refuses the top to a type on \@midlist or
			// \@botlist (ltoutput.dtx:4072-4079); \@midlist holds the [h] floats set
			// on this page.
			onBot := kindDeferred(bottom, af.f.kind)
			if canGoHere(af.f.place) && !kindDeferred(deferred, af.f.kind) && !onBot && af.at >= start && af.at <= len(text) {
				sep := glueNode{spec: glueSpec{width: e.namedSkip("intextsep").width}}
				at := af.at
				// ⛔⛔ \@addtocurcol's OWN ARITHMETIC COMES FIRST, in NATURAL sizes
				// (latex.ltx, `\show\@addtocurcol` under tectonic):
				//
				//	\@flsettextmin \advance\@textmin\@textfloatsheight
				//	\@reqcolroom\@pageht \ifdim\@textmin>\@reqcolroom \@reqcolroom\@textmin\fi
				//	\advance\@reqcolroom\ht\@currbox
				//	\ifdim\@colroom>\@reqcolroom \@flsetnum\@colnum \ifnum\@colnum>\z@ …
				//	  \ifodd\count\@currbox \advance\@reqcolroom\intextsep
				//	  \ifdim\@colroom>\@reqcolroom   % then \@textfloatsheight += ht + 2\intextsep
				//
				// The page breaker below is TeX's and lets a page overflow by its glue's
				// SHRINK, and it has no \textfraction floor: a float near the top of a
				// column fit it although LaTeX, which keeps \textfraction of the column
				// for text (and the height of the floats already set in it), refused. So
				// every [h] float that LaTeX defers was set here and the paper lost the
				// page that float's deferral costs (#966: 9 papers one page short).
				roomOK := baseOK && pageVsize > reqBase+e.namedSkip("intextsep").width
				flTrace("here (h): reqcolroom = %s + intextsep, colroom = %s, ok = %v",
					spToStr(reqBase), spToStr(pageVsize), roomOK)
				trialEnd := -1
				var trial []node
				if roomOK {
					trial = make([]node, 0, len(text)+3)
					trial = append(trial, text[:at]...)
					trial = append(trial, sep, af.f.box, sep)
					trial = append(trial, text[at:]...)
					e.vsize = pageVsize
					trialEnd = e.findPageBreak(trial, start)
					e.vsize = savedVsize
				}
				if roomOK && trialEnd > at+1 {
					hereN++
					hereKinds[af.f.kind] = true
					hereTfh += fh(af) + 2*e.namedSkip("intextsep").width
					flTrace("Success: here (h) at %d, page now ends at %d", at, trialEnd)
					text, end = trial, trialEnd
					for k := fi; k < len(floats); k++ {
						floats[k].at += 3
					}
					continue
				}
				flTrace("Fail---no room here (h) at %d, break %d", at, trialEnd)
			}
			if canGoHere(af.f.place) && !baseOK {
				// The first room test failed (ltoutput.dtx:4182, \@colroom >
				// \@reqcolroom), so the float is deferred (ltoutput.dtx:4334). When it
				// passed, a failed `h` trial is not the end: the float goes on to
				// \@addtotoporbot (ltoutput.dtx:4296-4300, the top then the bottom),
				// which the code below does.
				deferred = append(deferred, af)
				continue
			}
			if !baseOK && af.at >= start && af.at <= len(text) {
				flTrace("Fail---no room: \\@reqcolroom %s >= \\@colroom %s (dans la page)", spToStr(reqBase), spToStr(pageVsize))
				deferred = append(deferred, af)
				continue
			}
			// \@addtotoporbot: \@topnum (\topnumber less the floats already on
			// \@toplist) must stay above zero (ltoutput.dtx:4066-4068), \@flsetnum
			// takes \totalnumber into \@colnum (4765-4766), and a type already on
			// \@midlist or \@botlist is sent to \@addtobot (4072-4079).
			// \@colnum (\totalnumber) is already tested by baseOK above.
			if (af.c.urgent || len(top) < topMax) && af.c.allowTop &&
				!kindDeferred(deferred, af.f.kind) && !onBot && !hereKinds[af.f.kind] {
				need := fh(af)
				if len(top) > 0 {
					need += e.floatSep()
				}
				want := topH + need
				wantReserve := want + botH + e.textFloatSep() + e.bottomSeps(len(bottom))
				// ⛔⛔ \@toproom, AND THE SEPARATION IS CHARGED TO IT.
				//
				// ltoutput.dtx:6016-6018 refuses the float unless the room LEFT strictly
				// exceeds its height — \ifdim \@toproom>\ht\@currbox — and \@toproom is
				// decremented by the height PLUS \textfloatsep for the first float of the
				// column and \floatsep for each one after it (ltoutput.dtx:6009,
				// \ifx#2\@empty \textfloatsep \else \floatsep).
				//
				// `want` charges \floatsep BETWEEN floats and nothing for the first, so
				// the budget was 8pt more generous than LaTeX's, every time. The
				// reference's own fltrace on a three-figure witness is what located it:
				//
				//	Space OK: \@toproom = 384.99832pt > 144.05998pt
				//	Fail---no room: \@toproom = 220.93834pt. Ht float: 224.05998pt
				//
				// 384.998 − 220.938 = 164.06 = 144.06 + 20pt of \textfloatsep. Ours put
				// the second figure at 144.06 + 12 + 224.06 = 380.12 against a 385pt cap
				// and accepted it with 4.88pt to spare; LaTeX, charging 20pt instead of
				// 12, reaches 388.12 and defers it to the next page.
				used := topUsed + fh(af)
				if len(top) > 0 {
					used += e.floatSep()
				} else {
					used += e.textFloatSep()
				}
				room := topCap - topUsed
				if af.c.urgent {
					room = vsize - topUsed // "!" drops \topfraction
				}
				// \@flcheckspace\@toproom\@toplist also needs \@colroom to exceed the page
				// so far plus the float plus \textfloatsep (\floatsep once the top list is
				// not empty), ltoutput.dtx:6007-6016, as the bottom branch below does.
				sepT := e.textFloatSep()
				if len(top) > 0 {
					sepT = e.floatSep()
				}
				colroomOK := pageVsize > reqBase+sepT
				if !colroomOK {
					flTrace("Fail---no room: colroom %s <= reqcolroom %s + sep (addtotop)",
						spToStr(pageVsize), spToStr(reqBase))
				} else if room <= fh(af) {
					// \@flcheckspace failed: \@addtotoporbot sends the float to
					// \@addtobot (ltoutput.dtx:4102-4108), tried below.
					flTrace("Fail---no room: toproom = %s. Ht float: %s (dans la page)",
						spToStr(room), spToStr(fh(af)))
				} else {
					flTrace("Space OK: toproom = %s > %s (dans la page)",
						spToStr(room), spToStr(fh(af)))
				}
				if colroomOK && room > fh(af) && wantReserve <= vsize-textMin {
					top = append(top, af)
					topH, topUsed, reserve = want, used, wantReserve
					pageVsize = vsize - reserve
					if pageVsize < textMin {
						pageVsize = textMin
					}
					e.vsize = pageVsize
					end = e.findPageBreak(text, start) // less room now: the text stops earlier
					e.vsize = savedVsize
					continue
				}
			}
			// \@addtobot (ltoutput.dtx:4009-4048), reached from \@addtotoporbot when the
			// top fails or is not allowed (4102-4108) and from \@addtocurcol for a type
			// already on \@botlist (4204-4212): the bottom of THIS page, unless an
			// earlier float of the type still waits (\@deferlist, 4185). The test is
			// \@flsetnum\@botnum (5947-5953: "!" floats are exempt), \@botnum>0
			// (\bottomnumber less the floats on \@botlist, 4019-4020), then
			// \@flcheckspace\@botroom\@botlist (6000-6018): \@colroom must exceed the
			// page so far plus the float plus \textfloatsep (\floatsep once the bottom
			// list is not empty), and \@botroom must STRICTLY exceed the float height;
			// "!" ignores the \@botroom half (6028-6035).
			if (af.c.urgent || len(bottom) < botMax) && af.c.allowBot &&
				!kindDeferred(deferred, af.f.kind) {
				sepB := e.textFloatSep()
				usedB := botH
				if len(bottom) > 0 {
					sepB = e.floatSep()
					usedB += e.bottomSeps(len(bottom))
				}
				roomB := botCap - usedB
				if af.c.urgent {
					roomB = vsize - usedB // "!" drops \bottomfraction (6028-6035)
				}
				if pageVsize <= reqBase+sepB {
					flTrace("Fail---no room: colroom %s <= reqcolroom %s + sep (addtobot)",
						spToStr(pageVsize), spToStr(reqBase))
				} else if roomB <= fh(af) {
					flTrace("Fail---no room: botroom = %s. Ht float: %s (addtobot)",
						spToStr(roomB), spToStr(fh(af)))
				} else {
					newBotH := botH + fh(af) // botH sums heights only, as the page-start pass does
					wantReserve := topH + newBotH + e.bottomSeps(len(bottom)+1)
					if topH > 0 {
						wantReserve += e.textFloatSep()
					}
					if wantReserve <= vsize-textMin {
						flTrace("***Success: bot (dans la page)")
						bottom = append(bottom, af)
						botH, reserve = newBotH, wantReserve
						pageVsize = vsize - reserve
						if pageVsize < textMin {
							pageVsize = textMin
						}
						e.vsize = pageVsize
						end = e.findPageBreak(text, start)
						e.vsize = savedVsize
						continue
					}
				}
			}
			deferred = append(deferred, af)
		}
		pageText := trimPageEnd(text[start:end])

		// Emit only a non-empty page (as paginateSingleList does): an empty text break with
		// no floats to show would otherwise leave a blank leading/interior page.
		if len(top) > 0 || len(bottom) > 0 || len(pageText) > 0 {
			pages = append(pages, e.assembleMixedPage(top, pageText, bottom, len(pages)+1))
			if len(pages) >= maxPages {
				e.notePageLimit()
				break
			}
		}
		if isClearBarrierAt(text, end) {
			// ⛔ \clearpage IS A FLOAT BARRIER: \@doclearpage runs \@dofloats until
			// \@deferlist is empty, so every float waiting goes onto float pages
			// BEFORE any text that follows (ltoutput.dtx, \clearpage ... \@doclearpage).
			// The text after it then starts a new page and is not allowed to swallow
			// the barriers still ahead: each later \clearpage must end its own page, with
			// the [h] float written between them set on it (#985 review, 2308.07586).
			if flushDeferred() {
				break
			}
			lim := end + 1
			for lim < len(text) && !isClearBarrierAt(text, lim) {
				lim++
			}
			start = skipDiscardable(text[:lim], end+1)
			continue
		}
		next := skipDiscardable(text, end)
		if next <= start {
			next = start + 1
		}
		start = next
	}
	return pages
}

// assembleMixedPage stacks the page's top floats (separated by \floatsep, and from the
// text by \textfloatsep) above the text, and the bottom floats (separated from the text
// by \textfloatsep, from each other by \floatsep) below it, then hands the result to
// assemblePage for headers/footers/margins.
func (e *Engine) assembleMixedPage(top []anchoredFloat, text []node, bottom []anchoredFloat, pageNum int) *boxNode {
	var vlist []node
	for i, af := range top {
		if i > 0 {
			vlist = append(vlist, glueNode{spec: glueSpec{width: e.floatSep()}})
		}
		vlist = append(vlist, af.f.box)
	}
	if len(top) > 0 && (len(text) > 0 || len(bottom) > 0) {
		vlist = append(vlist, glueNode{spec: glueSpec{width: e.textFloatSep()}})
	}
	// ⛔ THE TEXT STARTS A PAGE HERE, under the float block — which is what \@cflt's
	// \unvbox\@outputbox splices in (ltoutput.dtx:3597-3604). So it gets what the top
	// of a page gets: its leading discardables dropped (tex.web:19495-19502) and
	// \topskip above its first box (:19509-19516), reduced by THAT box's height and
	// not by the float's. assemblePageTopskip's header has the measurement.
	topskipDone := false
	if len(top) > 0 && len(text) > 0 {
		text = e.withTopskip(text[skipDiscardable(text, 0):])
		topskipDone = true
	}
	vlist = append(vlist, text...)
	if len(bottom) > 0 {
		if len(text) > 0 || len(top) > 0 {
			vlist = append(vlist, glueNode{spec: glueSpec{width: e.textFloatSep()}})
		}
		for i, af := range bottom {
			if i > 0 {
				vlist = append(vlist, glueNode{spec: glueSpec{width: e.floatSep()}})
			}
			vlist = append(vlist, af.f.box)
		}
	}
	traceVlistHead(pageNum, vlist)
	return e.assemblePageTopskip(vlist, pageNum, !topskipDone)
}

// traceVlistHead reports the head of a float page's vertical list under
// GOTEX_FLTRACE, because that head is where the page's first baseline is decided
// and a PDF shows only where the baseline LANDED (see fltrace.go).
func traceVlistHead(pageNum int, vlist []node) {
	if !flTracing() {
		return
	}
	for i, n := range vlist {
		if i >= 8 {
			break
		}
		switch c := n.(type) {
		case *boxNode:
			flTrace("page %d tête %d: boîte h=%s p=%s", pageNum, i, spToStr(c.height), spToStr(c.depth))
		case glueNode:
			flTrace("page %d tête %d: glue %s", pageNum, i, spToStr(c.spec.width))
		case ruleNode:
			flTrace("page %d tête %d: filet h=%s p=%s", pageNum, i, spToStr(c.height), spToStr(c.depth))
		default:
			flTrace("page %d tête %d: %T", pageNum, i, n)
		}
	}
}

// floatSep / textFloatSep are the \floatsep (between stacked floats) and
// \textfloatsep (between the float block and the text) skips.
//
// ⛔⛔ THEY READ THE REGISTER AND NOTHING ELSE. Both used to fall back to LaTeX's
// 12pt / 20pt behind `if s.width > 0`, which is a test for "did anyone set this"
// written as a test for "is this non-zero" — and the two differ on exactly the
// value a document is most likely to write deliberately.
//
// ⚠ MEASURED. article at 11pt, a [t] float, the gap from the caption's baseline
// to the first text baseline below it:
//
//	\textfloatsep default   reference 33.13pt   ours 35.72pt
//	\textfloatsep=0pt       reference 13.21pt   ours 35.72pt   ← unchanged
//
// The reference dropped the 19.92pt it was told to drop; we did not move, because
// \textfloatsep=0pt made s.width zero and the guard handed back 20pt.
//
// The defaults now live where a real class states them (classkernel.go, from
// classes.dtx:1440-1442), so there is nothing left for this to fall back to: no
// class gives LaTeX's values, a class overwrites them, and a document that writes
// zero gets zero.
func (e *Engine) floatSep() int { return e.namedSkip("floatsep").width }

func (e *Engine) textFloatSep() int { return e.namedSkip("textfloatsep").width }

// bottomSeps is the separation the bottom list takes out of \@colroom beyond the
// float heights: \@flupdates (ltoutput.dtx:6116-6125) subtracts \textfloatsep with
// the first bottom float and \floatsep with each one after it (6121-6123), so n
// floats cost \textfloatsep + (n-1)\floatsep, and nothing when there are none.
func (e *Engine) bottomSeps(n int) int {
	if n <= 0 {
		return 0
	}
	return e.textFloatSep() + (n-1)*e.floatSep()
}

// notePageLimit records that pagination hit the maxPages backstop.
func (e *Engine) notePageLimit() {
	if e.skippedCS == nil {
		e.skippedCS = map[string]int{}
	}
	e.skippedCS["gotex@pagelimit"]++
}

// ── the class states these; we used to restate them ──────────────────────────
//
// ⛔ Every float-placement parameter is a thing the CLASS says, and all seven
// were hardcoded here — with article's values, whatever class was loaded.
// article.cls:121-126 and amsart.cls:1317-1324 say:
//
//	                 article   amsart   here, before
//	topnumber              2        4              2
//	bottomnumber           1        4              1
//	totalnumber            3        4              3
//	topfraction           .7      .97            0.7
//	bottomfraction        .3      .97            0.3
//	textfraction          .2      .03            0.2
//	floatpagefraction     .5       .9            0.5
//
// Measured on a witness of forty identical figures in amsart prose: the
// reference puts FOUR floats on a page and we put three, 11 pages against 14.
// This is the same defect as the contents ladder and the list indent, one more
// layer down: a number the class states, restated in our own code.
//
// The fractions are MACROS (\renewcommand\topfraction{.7}), not registers, so
// the value is the macro's replacement text. The counts are LaTeX counters, and
// \setcounter is a no-op on a counter nobody declared — which is why amsart's
// \setcounter{topnumber}{4} did nothing at all until the class kernel declared
// them.
func (e *Engine) floatFraction(name string, def float64) float64 {
	m := e.eq[name]
	if m == nil || m.kind != mMacro {
		return def
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(e.toksToString(m.body)), 64)
	// A fraction outside (0,1] is not one; fall back rather than paginate on it.
	if err != nil || v <= 0 || v > 1 {
		return def
	}
	return v
}

// floatCount reads a float-placement counter, or the default when the counter
// does not exist. A counter that EXISTS is honoured as set, zero included: every
// test of it in ltoutput.dtx is `\ifnum \@topnum>\z@` (4068; \@botnum 4020,
// \@colnum 4184 and 4766, \@dbltopnum 5026), so 0 -- and a negative value --
// refuses that area outright. Only a "!" float is lifted, \@flsetnum raising a
// zero to one (5947-5953), and the placer exempts urgent floats from these
// counts where it consults them. A count below zero is clamped to zero, since
// nothing in LaTeX distinguishes the two.
func (e *Engine) floatCount(name string, def int) int {
	m := e.eq["c@"+name]
	if m == nil || m.kind != mCountRef || m.code < 0 || m.code >= registerPoolSize {
		return def
	}
	return max(e.getCount(m.code), 0)
}
