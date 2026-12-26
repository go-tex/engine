// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

// afterDisplay reports that a display has just ended and no \par or new text has
// followed. TeX is then still in the paragraph the display interrupted, with an
// empty list: a second display makes no line and takes the short skips. The
// engine ends the paragraph at a display, and suppressParskip records that state.
func (e *Engine) afterDisplay() bool {
	return !e.inPar && e.suppressParskip && len(e.mvl) > 0
}

// openDisplayInVMode does what TeX and LaTeX do when \[ …, displaymath or an
// equation opens a display in VERTICAL mode. It is a no-op inside a paragraph.
//
// The display starts a paragraph first (tex.web §1138), so init_math finds a
// non-empty list and breaks it into a line: \parindent alone makes one empty line
// that takes its \baselineskip, as doMath already does for $$.
//
// LaTeX's own \[ (and \displaymath, which is \[) does more when amsmath is not
// loaded (ltmath.dtx):
//
//	\ifvmode\nointerlineskip\makebox[.6\linewidth]{}\fi $$
//
// The line is then .6\linewidth wider and takes no interline glue, and its width
// is what \predisplaysize is computed from: a short formula now overlaps it and
// gets \abovedisplayskip, not the short pair. amsmath's \[ is equation*, a plain
// $$, so box is ignored once it is loaded.
//
// Nothing is done right after a display, see afterDisplay.
func (e *Engine) openDisplayInVMode(box bool) {
	if e.inPar || e.afterDisplay() {
		return
	}
	if !box || e.pkgRequested["amsmath"] || e.pkgRequested["mathtools"] {
		e.leaveVMode()
		return
	}
	e.prevDepth = ignoreDepth // \nointerlineskip
	e.leaveVMode()
	e.parList = append(e.parList, hpackSP(nil, packTo, e.lineWidthValue()*6/10))
}
