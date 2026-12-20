// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

// wrapfigure and wraptable (wrapfig.sty). The real package floats a \vtop beside the
// paragraph and narrows that paragraph; this engine cannot reshape one, so the box is
// placed as an ordinary centred float in the sequence. What it keeps is the box itself,
// built by the macros of classprims.go (\gotex@wrapfloat … \endwrapfigure), which
// follow wrapfig.sty:56-69:
//
//	\def\WF@rapt[#1]#2{%
//	  \global\setbox\WF@box\vtop\bgroup \setlength\hsize{#2}%
//	  \ifdim\hsize>\z@ \@parboxrestore \else
//	  \setbox\z@\hbox\bgroup \let\wf@@caption\caption \let\caption\wf@caption
//	  \ignorespaces \fi}
//	\def\wf@caption{\relax
//	  \ifdim\hsize>\z@ \let\caption\wf@@caption \else
//	  \unskip \egroup \hsize\wd\z@ \@parboxrestore \box\z@ \fi \caption}
//	\def\endwrapfloat{%
//	  \ifdim\hsize>\z@ \par\hrule\@width\hsize\@height\z@
//	  \else \unskip \egroup \box\z@ \fi \egroup ...
//
// So the box sets \hsize and nothing else: \textwidth, \columnwidth stay the page's, and
// \includegraphics[width=0.38\textwidth] keeps its full-page meaning. (A minipage resets
// all three — latex.ltx:11855-11861 — which is why wrapfigure is NOT a minipage.) A width
// of 0pt means the NATURAL width: what precedes the \caption is set ONCE in an \hbox
// and that very box is reused, so counters, footnotes and \linewidth are evaluated once
// and at the page's measure, and the caption is then broken to that box's width. The
// macros are real environment begin/end macros, so a \newenvironment that wraps
// \wrapfigure … \endwrapfigure works like the \begin{wrapfigure} form.

// doWrapput places the box register \gotex@wrapput names (a \newbox) as a centred
// parbox-like box and empties it. A void register places nothing.
func (e *Engine) doWrapput() {
	i := e.scanInt()
	b := e.getBox(i)
	if b == nil {
		return
	}
	e.setBox(i, nil)
	e.place(alignParbox(b, 'c', e.axisHeight()))
}
