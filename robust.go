// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

// expandMoving expands the tokens of a moving argument (a heading or caption
// title on its way to the contents list and the bookmarks) the way LaTeX writes
// one: with \protect set to \@unexpandable@protect (latex.ltx:1322, :1355-1366, as
// \protected@write does). A robust command is \protect\cs<space>, so it stays
// \protect\cs<space> instead of expanding to its body; a fragile one without
// \protect still expands. When the entry is typeset, \protect is empty again and
// \cs<space> runs in its context.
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
	return e.expandUnderProtect(kept, "@unexpandable@protect")
}

// expandForBookmark expands the \protect\cs<space> a moving title still holds, as
// hyperref's \pdfstringdef does: \protect does nothing in a PDF string, so the
// robust command's own \cs<space> runs and its text is what the outline shows.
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
