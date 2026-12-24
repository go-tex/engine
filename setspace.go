// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

// This file implements the setspace package (line spacing): \singlespacing,
// \onehalfspacing and \doublespacing, plus \setstretch{factor} and LaTeX's
// \linespread{factor}, and the spacing environment \begin{spacing}{factor}. Each
// multiplies the single-spaced baseline skip (captured at start-up as
// baseBaselineskip) by the factor and sets \baselineskip accordingly, so subsequent
// paragraphs are set with wider (or tighter) leading. The named commands use
// factors 1 / 1.5 / 2, a documented approximation of setspace's exact values.

import "strconv"

// setLineStretch sets \baselineskip to the single-spaced reference times f. It also
// records that an explicit spacing command has run, so applyBaselineStretch does not
// re-apply the \baselinestretch macro over a setspace-chosen (size-adjusted) skip.
func (e *Engine) setLineStretch(f float64) {
	e.setLineStretchDec(strconv.FormatFloat(f, 'f', -1, 64))
}

// setLineStretchDec is setLineStretch for a factor written as the document wrote
// it. The product is TeX's: the decimal becomes a scaled point fraction first
// (texMulDecimal), so 14.5pt x 1.241 is 17.99446pt as in pdfTeX, not the 17.9945pt
// a float multiplication rounds to.
func (e *Engine) setLineStretchDec(s string) {
	s = trimSpaces(s)
	if _, ok := texMulDecimal(65536, s); !ok {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			f = 1
		}
		s = strconv.FormatFloat(f, 'f', -1, 64)
	}
	if v, _ := texMulDecimal(65536, s); v <= 0 {
		s = "1"
	}
	e.prevBaselineskip = e.baselineskip
	e.baselineskip, _ = texMulDecimal(e.baseBaselineskip, s)
	e.explicitStretch = true
	e.syncNormalBaselineskip()
	e.refreshStrutBox()
}

// refreshStrutBox re-runs the substrate's \gotex@setstrutbox, which rebuilds
// \strutbox from the leading now in force. The reference does the same thing from
// the same place: latex.ltx keeps the \setbox inside size@update (l.8544) and runs
// it from \selectfont, so \linespread — which goes through \set@fontsize — resets
// the strut too, and \ht\strutbox is .7 x 18 = 12.59995pt under \linespread{1.5}.
//
// The rule lives in ONE place, the substrate macro, and this pushes a call to it
// rather than rebuilding the box in Go: a second copy of the .7/.3 arithmetic here
// would be a copy to keep in step, and \@setfontsize already calls the same macro.
//
// Every caller is a primitive handler (\linespread, \setstretch, \singlespacing,
// \onehalfspacing, \doublespacing), so the token is read by the main loop as if
// the command had expanded to it.
func (e *Engine) refreshStrutBox() {
	e.push([]tok{csTok("gotex@setstrutbox")})
}

// syncNormalBaselineskip keeps \normalbaselineskip equal to \baselineskip, which
// is what \selectfont does at every size selection (latex.ltx set@fontsize,
// l.8543: "\normalbaselineskip\baselineskip"). It is not decoration:
// \@arrayparboxrestore sets \baselineskip FROM it inside every array cell and
// parbox, and classes measure struts with it.
func (e *Engine) syncNormalBaselineskip() {
	// Local, like \baselineskip beside it: set@fontsize assigns it inside the
	// \selectfont that a group's size or spacing change runs, so it comes back at
	// the closing brace with the skip it was copied from.
	if m := e.eq["normalbaselineskip"]; m != nil && m.kind == mSkipRef && m.code >= 0 && m.code < registerPoolSize {
		e.setSkip(m.code, glueSpec{width: e.baselineskip}, false)
	}
}

// applyBaselineStretch honors LaTeX's NATIVE line-spacing mechanism at
// \begin{document}: a document that sets its spacing with a plain
// \renewcommand{\baselinestretch}{f} (rather than setspace's \onehalfspacing /
// \setstretch / \linespread, which set the baseline skip themselves) had that
// setting ignored — real LaTeX applies \baselinestretch inside \@setfontsize, which
// the engine stubs to a no-op. 2683 corpus papers set it this way (most a stretch >1,
// so the engine was under-spacing them). Skipped when an explicit spacing command
// already ran, so setspace's size-adjusted value is not clobbered, and a value of 1
// (the default, or an explicit single-spacing) changes nothing.
func (e *Engine) applyBaselineStretch() {
	if e.explicitStretch {
		return
	}
	m := e.eq["baselinestretch"]
	if m == nil || m.kind != mMacro {
		return
	}
	f, ok := parseFloatArg(e.toksToString(m.body))
	if !ok || f <= 0 || f == 1 {
		return
	}
	e.setLineStretch(f)
}

// ptsizeCode returns the class base-size code \@ptsize — 0/1/2 for 10/11/12pt,
// defaulting to 0 — read from the macro setPtsize defines. setspace's named
// spacing commands tune their stretch to this size.
func (e *Engine) ptsizeCode() int {
	m := e.eq["@ptsize"]
	if m == nil || m.kind != mMacro {
		return 0
	}
	switch trimSpaces(e.toksToString(m.body)) {
	case "1":
		return 1
	case "2":
		return 2
	}
	return 0
}

// onehalfStretch / doubleStretch give the \baselinestretch setspace.sty selects
// for \onehalfspacing and \doublespacing. The factor is size-dependent — setspace
// tunes it per \@ptsize so the visual leading, not the raw multiple, is one-and-a-
// half / double the single-spaced body. A flat 1.5 / 2.0 overstated the leading (at
// 12pt real \onehalfspacing is 1.241, not 1.5), which inflated the page count of
// every setspace document by roughly a fifth.
func onehalfStretch(ptsize int) float64 {
	switch ptsize {
	case 1:
		return 1.213
	case 2:
		return 1.241
	}
	return 1.25
}

func doubleStretch(ptsize int) float64 {
	switch ptsize {
	case 1:
		return 1.618
	case 2:
		return 1.655
	}
	return 1.667
}

// doSetstretch implements \setstretch{f} and \linespread{f}: read the factor and
// apply it. A malformed factor leaves the spacing unchanged.
func (e *Engine) doSetstretch() {
	if arg := e.readBraceName(); parseOK(arg) {
		e.setLineStretchDec(arg)
		// \setstretch / \linespread are the two setspace commands a document uses
		// INSIDE a group to space one piece of the page — a title block, a quotation
		// — and real LaTeX restores \baselinestretch at the closing brace. Record the
		// old skip so the group does too. The named commands are group-local too
		// (setLocalLineStretch); the spacing environment restores its own.
		e.markBaselineskipGroupLocal()
	}
}

// setLocalLineStretch is setLineStretch for the named setspace commands.
// setspace.sty defines \singlespacing, \onehalfspacing and \doublespacing as
// \renewcommand{\baselinestretch}{...}, a group-local redefinition, so a use
// inside a group (a titlepage environment, \begingroup) ends with the group.
func (e *Engine) setLocalLineStretch(f float64) {
	e.setLineStretch(f)
	e.markBaselineskipGroupLocal()
}

// markBaselineskipGroupLocal records the value \baselineskip had before the
// caller changed it, so the enclosing group restores it. The write itself has
// already happened, so the saved value is reconstructed from the reference and
// the stretch in force when the group opened — which is what \baselinestretch
// being a macro gives real LaTeX for free.
func (e *Engine) markBaselineskipGroupLocal() {
	if len(e.groups) == 0 {
		return
	}
	e.save = append(e.save, saveItem{kind: saveBaselineskip, oldd: e.prevBaselineskip})
}

// parseOK reports whether s is a decimal factor parseFloatArg accepts.
func parseOK(s string) bool {
	_, ok := parseFloatArg(s)
	return ok
}

// doSpacing implements \spacing{f}, the begin code of the spacing environment.
// setspace.sty:525-531 puts the group inside the environment's own code —
// \par\begingroup\setstretch{#1} — and \restore@spacing (516-523) closes it with
// \endgroup, so the restore does not depend on the \begin that called it: a bare
// \spacing{2}...\endspacing, as a class or a \let alias writes it, restores too.
// The factor is applied group-locally, exactly like \setstretch, so one mechanism
// restores it and a named command used inside composes with it, LIFO, as the
// package does.
func (e *Engine) doSpacing() {
	e.doPar() // the \par of \spacing (setspace.sty:526)
	e.beginGroupKind(semiSimpleGroup)
	if arg := e.readBraceName(); parseOK(arg) {
		e.setLineStretchDec(arg)
		e.markBaselineskipGroupLocal()
	}
}

// endSpacing is \endspacing, \restore@spacing (setspace.sty:516-523):
//
//	\par \vskip\parskip \vskip\baselineskip \endgroup \vskip-\parskip \vskip-\baselineskip
//
// The first two skips are read inside the group, with the stretched \baselineskip,
// and the last two after it, with the outer one; what stays on the list is the
// difference, which pdfTeX measures as 28.89pt where the engine left 14.45pt.
func (e *Engine) endSpacing() {
	e.doPar()
	e.contribute(glueNode{spec: e.namedSkip("parskip")})
	e.contribute(glueNode{spec: glueSpec{width: e.baselineskip}})
	e.closeSemiSimple()
	// \vskip-\parskip is read after \endgroup (setspace.sty:521): the OUTER \parskip.
	e.contribute(glueNode{spec: negGlue(e.namedSkip("parskip"))})
	e.contribute(glueNode{spec: glueSpec{width: -e.baselineskip}})
}

// doStretchSpace implements the begin code of the onehalfspace and doublespace
// environments (setspace.sty:534-546): \begingroup \onehalfspacing, with no \par.
// Their end code is \restore@spacing, endSpacing's.
func (e *Engine) doStretchSpace(f float64) {
	e.beginGroupKind(semiSimpleGroup)
	e.setLocalLineStretch(f)
}

// doSinglespace implements the begin code of the singlespace environment
// (setspace.sty:489-493): \vskip\baselineskip \setstretch{1} \vskip-\baselineskip.
// A \vskip in horizontal mode ends the paragraph first, which is doPar here. The
// two skips differ by what the stretch does to \baselineskip between them.
func (e *Engine) doSinglespace() {
	e.doPar()
	e.contribute(glueNode{spec: glueSpec{width: e.baselineskip}})
	e.setLocalLineStretch(1)
	e.contribute(glueNode{spec: glueSpec{width: -e.baselineskip}})
}

// endSinglespace is the end code of singlespace (setspace.sty:494): \par.
func (e *Engine) endSinglespace() { e.doPar() }

// doSinglespaceStar implements the begin code of singlespace* (setspace.sty:
// 499-503): \setstretch{1} \vskip-\baselineskip, with no \par before it.
func (e *Engine) doSinglespaceStar() {
	e.setLocalLineStretch(1)
	e.doPar()
	e.contribute(glueNode{spec: glueSpec{width: -e.baselineskip}})
}

// endSinglespaceStar is the end code of singlespace* (setspace.sty:503):
// \vskip-0.5\baselineskip, read with the single-spaced \baselineskip before the
// environment's own group closes.
func (e *Engine) endSinglespaceStar() {
	e.doPar()
	e.contribute(glueNode{spec: glueSpec{width: -e.baselineskip / 2}})
}

// negGlue is \vskip-<glue>: every component changes sign, the orders stay.
func negGlue(g glueSpec) glueSpec {
	g.width, g.stretch, g.shrink = -g.width, -g.stretch, -g.shrink
	return g
}

// singleSpaceUnderSetspace gives a float or a footnote the single spacing setspace.sty
// gives it, and only when the document loaded setspace. setspace.sty:425-430 wraps
// \@xfloat, and 449-453 and 469-473 wrap \@footnotetext and \@mpfootnotetext, each with
//
//	\def\baselinestretch{\setspace@singlespace}   % normally 1
//
// so a \baselinestretch or \setstretch chosen for the BODY does not reach the leading
// inside a table or a note. Without the package nothing resets it: a float re-selects
// \normalsize and the stretch applies, so this is a no-op then.
//
// Called inside the float's or note's own group, which the closing brace undoes — the
// same group-local write as \setstretch. Witness s1: with \baselinestretch 1.25 at 12pt,
// table rows 14.45pt apart and footnote lines 11.95pt in tectonic, 18.05pt in both here
// before this.
func (e *Engine) singleSpaceUnderSetspace() {
	if !e.pkgRequested["setspace"] {
		return
	}
	e.setLineStretch(1)
	e.markBaselineskipGroupLocal()
}

// parseFloatArg parses a decimal factor (e.g. "1.5"); ok is false when malformed.
func parseFloatArg(s string) (float64, bool) {
	f, err := strconv.ParseFloat(trimSpaces(s), 64)
	if err != nil {
		return 0, false
	}
	return f, true
}

// doSetfontsize is what \@setfontsize reports to: the command being defined and
// the baseline skip it asks for. The
// engine has no NFSS and leaves the SIZE to the font system (setPtsize rescales
// the bound faces from the class's base option), but it does take the leading
// when the command being defined is \normalsize: a conference style states its
// body leading there and nowhere else, and the arguments must be consumed in any
// case or the redefinition recurses.
//
// neurips_2024.sty is the pattern: \@setfontsize\normalsize\@xpt\@xipt — 10pt on
// an 11pt skip, where the article default is 12pt. Ignoring it set 24 of the
// corpus's 157 papers 10% loose, worth 12 pages on a 26-page paper.
func (e *Engine) doSetfontsize() {
	skip := e.grabUndelimited()
	f, ok := parsePtArg(e.toksToString(e.expandList(skip)))
	if !ok || f <= 0 {
		return
	}
	// \@setfontsize's third argument is \f@baselineskip, the UNSTRETCHED skip;
	// \selectfont then sets \baselineskip to \baselinestretch times it and
	// \normalbaselineskip to the result (latex.ltx set@fontsize, l.8540-8543). The
	// first version of this took the argument as the final skip, which silently
	// dropped a document's \linespread whenever its class stated the leading here.
	// The factor must be read BEFORE the reference it is computed from is replaced.
	stretch := e.baselineStretchFactor()
	base := ptToSP(f)
	// Scoped, like \baselineskip beside it. While this ran for \normalsize only,
	// a raw assignment was harmless — the value it wrote was the body leading
	// anyway. Called for every size it must come back at the closing brace, or
	// baselineStretchFactor (which recovers the factor as baselineskip /
	// baseBaselineskip) reads 12/9.5 after a \footnotesize group and concludes the
	// document asked for 1.26 line spacing, compounding at every later switch.
	e.setEngineDimen(saveBaseBaselineskip, &e.baseBaselineskip, base, false)
	e.setEngineDimen(saveBaselineskip, &e.baselineskip, int(float64(base)*stretch+0.5), false)
	e.syncNormalBaselineskip()
}

// setBaselineskipDirect is a plain assignment to \baselineskip (\baselineskip=,
// \setlength, \addtolength). It is not a line-spacing request, so it must leave
// the stretch factor alone: baselineStretchFactor recovers the factor as
// baselineskip / baseBaselineskip, and writing only the numerator read a direct
// 18pt on a 12pt reference as a 1.5 stretch that every later size multiplied
// (\small gave 16.9pt where pdfTeX gives 13.6pt). The reference moves with it, so
// the ratio is unchanged; both are scoped like the skip.
func (e *Engine) setBaselineskipDirect(v int, global bool) {
	if e.baseBaselineskip > 0 && e.baselineskip > 0 {
		f := float64(e.baselineskip) / float64(e.baseBaselineskip)
		if f > 0 {
			e.setEngineDimen(saveBaseBaselineskip, &e.baseBaselineskip, int(float64(v)/f+0.5), global)
		}
	}
	e.setEngineDimen(saveBaselineskip, &e.baselineskip, v, global)
}

// baselineStretchFactor is the line-spacing factor in force — what \selectfont
// multiplies the font's skip by (\baselinestretch, latex.ltx l.8542).
//
// In this engine the factor is not kept in the \baselinestretch MACRO: \linespread
// and setspace's commands are bound to setLineStretch, which writes the two skips
// directly. So it is recovered where it actually lives, as the ratio of the current
// skip to the single-spacing reference — and the macro is consulted only when no
// spacing command has run, which is the case a plain
// \renewcommand{\baselinestretch}{1.25} preamble leaves.
func (e *Engine) baselineStretchFactor() float64 {
	if e.baseBaselineskip > 0 && e.baselineskip > 0 {
		if f := float64(e.baselineskip) / float64(e.baseBaselineskip); f > 0 {
			return f
		}
	}
	m := e.eq["baselinestretch"]
	if m == nil || m.kind != mMacro {
		return 1
	}
	f, ok := parseFloatArg(e.toksToString(m.body))
	if !ok || f <= 0 {
		return 1
	}
	return f
}

// texMulDecimal multiplies the scaled value v by the decimal s the way TeX
// multiplies a dimension by a decimal factor (\baselineskip=1.241\baselineskip):
// the fraction is first rounded to a 16.16 fixed-point number by tex.web's
// round_decimals (§102), then v*int + xn_over_d(v, frac, 65536) (§453). ok is false
// when s is not a plain non-negative decimal.
func texMulDecimal(v int, s string) (int, bool) {
	var ip int64
	var dig []int64
	i, sawDigit, sawDot := 0, false, false
	for ; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9':
			sawDigit = true
			switch {
			case !sawDot:
				if ip = ip*10 + int64(c-'0'); ip > 16383 {
					return 0, false
				}
			case len(dig) < 17: // TeX keeps at most 17 fraction digits
				dig = append(dig, int64(c-'0'))
			}
		case c == '.' && !sawDot:
			sawDot = true
		default:
			return 0, false
		}
	}
	if !sawDigit {
		return 0, false
	}
	var a int64
	for k := len(dig); k > 0; k-- {
		a = (a + dig[k-1]*131072) / 10
	}
	frac := (a + 1) / 2
	return int(int64(v)*ip + int64(v)*frac/65536), true
}
