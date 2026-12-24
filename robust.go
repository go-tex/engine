// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import "strings"

// expandMoving expands the tokens of a moving argument (a heading or caption
// title on its way to the contents list and the bookmarks) the way LaTeX writes
// one: with \protect set to \@unexpandable@protect (latex.ltx:1322, :1355-1366, as
// \protected@write does). A robust command is \protect\cs<space>, so it does not
// expand to its body here; a fragile one without \protect still expands. The
// \protect itself is then dropped (below), so the entry holds \cs<space>, which
// runs in its context when the entry is typeset.
//
// Without this a robust macro was expanded where it was written, and whatever its
// body expands to leaked into the list: natbib's \cite left its \NAT@ctype and \z@
// there as text (2402.04711).
//
// The engine records an entry itself instead of writing it to a file, and splits
// the number off the title at the marker \numberline leaves (toc.go). So a
// \protect right before \numberline or \addvspace, which a class writes into the
// entry it hands over (book.cls:360), is dropped first: both must run here.
func (e *Engine) expandMoving(toks []tok) []tok {
	kept := make([]tok, 0, len(toks))
	for i, t := range toks {
		if t.cs_ && t.cs == "protect" && i+1 < len(toks) && toks[i+1].cs_ &&
			(toks[i+1].cs == "numberline" || toks[i+1].cs == "addvspace") {
			continue
		}
		kept = append(kept, t)
	}
	out := e.expandUnderProtect(kept, "@unexpandable@protect")
	// No \protect reaches the file. \protected@write (latex.ltx:9110-9119) leaves
	// \protect\cs in its \edef and hands that to a \write, which expands again when
	// the page is shipped out, with \protect let to \noexpand: \protect\cs is then
	// \cs. That holds for the \protect of a robust command's wrapper and for one
	// written by hand, and \protect\protect leaves one \protect (pdfTeX
	// 3.141592653-2.6-1.40.26, TeX Live 2025: the .toc of \section{A\protect\fragile
	// B} holds "A\fragile B"). So drop each \protect and keep the token after it,
	// which is why \one<space> then reads \name<space> as its argument when the
	// entry of \section{\one\name} is typeset.
	res := out[:0:0]
	for i := 0; i < len(out); i++ {
		if out[i].cs_ && out[i].cs == "protect" {
			// At the end of the text there is no token to keep.
			if i++; i == len(out) {
				break
			}
		}
		res = append(res, out[i])
	}
	return res
}

// expandForBookmark expands what a moving title still holds, for the PDF
// bookmark. It does only part of what hyperref's \pdfstringdef does
// (hyperref.sty:372-656).
//
// Same: \protect has no effect (\pdfstringdef leaves it at \relax, and its
// \HyPsd@CheckCatcodes skips the token, :1399-1400), so a robust command's own
// \cs<space> runs and its text is what the outline shows.
//
// Not done here: \pdfstringdef replaces \@ifnextchar and \@protected@testopt
// (:531-535) by \HyPsd@ifnextchar and \HyPsd@protected@testopt (:1311-1318),
// which drop the command with a "Token not allowed in a PDF string" warning. The
// engine runs them, so \@ifstar commands and commands with an optional argument
// show their text where pdflatex with hyperref shows nothing for the command.
// Its other redefinitions (:394-530), \pdfstringdefDisableCommands and the
// removal of leftover unexpandable tokens are not run at this step either; the
// plain-text rendering that follows (pdfstring.go) handles markup by name.
func (e *Engine) expandForBookmark(toks []tok) []tok {
	return e.expandUnderProtect(toks, "@typeset@protect")
}

// expandUnderProtect expands toks with \protect let to the named meaning.
func (e *Engine) expandUnderProtect(toks []tok, as string) []tok {
	saved, had := e.eq["protect"]
	if m := e.eq[as]; m != nil {
		e.eq["protect"] = m
	}
	savedLook := e.lookaheadExpands
	e.lookaheadExpands = as == "@typeset@protect"
	out := e.expandList(toks)
	e.lookaheadExpands = savedLook
	if had {
		e.eq["protect"] = saved
	} else {
		delete(e.eq, "protect")
	}
	return out
}

// robustInnerName reports whether m is the wrapper \DeclareRobustCommand leaves in
// \cs, a parameterless macro whose whole body is \protect\cs<space>, and returns the
// name of \cs<space>, where the real definition is.
func robustInnerName(m *meaning) (string, bool) {
	if m == nil || m.kind != mMacro || len(m.params) != 0 {
		return "", false
	}
	body := m.body
	// a control symbol (\' \\ ...) carries \x@protect\cs in front
	if len(body) == 4 && body[0].cs_ && body[0].cs == "x@protect" && body[1].cs_ {
		body = body[2:]
	}
	if len(body) != 2 {
		return "", false
	}
	p, c := body[0], body[1]
	if !p.cs_ || p.cs != "protect" || !c.cs_ || !strings.HasSuffix(c.cs, " ") {
		return "", false
	}
	return c.cs, true
}
