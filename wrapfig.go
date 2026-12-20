// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

// wrapfigure and wraptable (wrapfig.sty). The real package floats a \vtop beside the
// paragraph and narrows that paragraph; this engine cannot reshape one, so the box is
// set as an ordinary centred float in the sequence. What it does keep is the box itself,
// built the way wrapfig.sty:56-61 builds it:
//
//	\def\WF@rapt[#1]#2{%
//	  \global\setbox\WF@box\vtop\bgroup \setlength\hsize{#2}%
//	  \ifdim\hsize>\z@ \@parboxrestore \else
//	  \setbox\z@\hbox\bgroup \let\wf@@caption\caption \let\caption\wf@caption
//	  \ignorespaces \fi}
//	\def\wf@caption{\relax
//	  \ifdim\hsize>\z@ \let\caption\wf@@caption \else
//	  \unskip \egroup \hsize\wd\z@ \@parboxrestore \box\z@ \fi \caption}
//
// So the box sets \hsize and nothing else: \textwidth, \columnwidth stay the page's, and
// \includegraphics[width=0.38\textwidth] keeps its full-page meaning. (A minipage resets
// all three — latex.ltx:11855-11861 — which is why wrapfigure is NOT a minipage.) And a
// width of 0pt means the NATURAL width: what precedes the \caption is set in an \hbox,
// and the caption is then broken to that box's width.

// wrapBody is a wrapfigure/wraptable body waiting to be set inside its float.
type wrapBody struct {
	body  []tok
	width int
}

// doWrapfloat implements \begin{wrapfigure}[lines]{place}[overhang]{width} … and the
// wraptable twin. It reads the arguments and the body, then runs
// \@float{captype} \gotex@wrapput \end@float: the float opens first, so \@captype and
// the centring group are in place when the body is set.
func (e *Engine) doWrapfloat(env, captype string) {
	e.scanOptBracketToks() // [lines]: the engine does not wrap text
	e.grabUndelimited()    // {place}
	e.scanOptBracketToks() // [overhang]
	width := e.readBraceDimen()
	body := e.collectEnvBody(env)
	e.wrapPending = append(e.wrapPending, wrapBody{body: body, width: width})
	toks := []tok{csTok("@float"), {cat: catBegin, ch: '{'}}
	for _, r := range captype {
		toks = append(toks, tok{cat: catLetter, ch: r})
	}
	toks = append(toks, tok{cat: catEnd, ch: '}'}, csTok("gotex@wrapput"), csTok("end@float"))
	e.push(toks)
}

// doWrapput sets the pending body and places the box.
func (e *Engine) doWrapput() {
	if len(e.wrapPending) == 0 {
		return
	}
	w := e.wrapPending[len(e.wrapPending)-1]
	e.wrapPending = e.wrapPending[:len(e.wrapPending)-1]

	width := w.width
	if width <= 0 {
		width = e.wrapNaturalWidth(w.body)
	}
	content := append([]tok{csTok("noindent"), csTok("begingroup"), csTok("gotex@parboxreset")}, w.body...)
	content = append(content, csTok("par"), csTok("endgroup"))

	savedHsize := e.hsize
	e.hsize = width
	vbox := e.typesetGroupToVbox(content)
	e.hsize = savedHsize

	vbox.width = width
	e.place(alignParbox(vbox, 'c', e.axisHeight()))
}

// wrapNaturalWidth is the width of what precedes the first top-level \caption of body,
// set on one line (wrapfig.sty's \hbox): the widest line of that part measured without
// its glue. Neither capped nor floored, as in wrapfig.sty (\hsize\wd0): an empty part
// is a zero-width box and a part wider than the page overflows it.
func (e *Engine) wrapNaturalWidth(body []tok) int {
	pre := body
	depth := 0
	for i, t := range body {
		if t.cs_ && t.cs == "caption" && depth == 0 {
			pre = body[:i]
			break
		}
		if !t.cs_ && t.cat == catBegin {
			depth++
		} else if !t.cs_ && t.cat == catEnd {
			depth--
		}
	}
	content := append([]tok{csTok("noindent"), csTok("begingroup"), csTok("gotex@parboxreset")}, pre...)
	content = append(content, csTok("par"), csTok("endgroup"))
	vbox := e.typesetGroupToVbox(content)
	widest := 0
	for _, n := range vbox.list {
		lb, ok := n.(*boxNode)
		if !ok {
			continue
		}
		sum := 0
		for _, c := range lb.list {
			switch c := c.(type) {
			case *boxNode:
				sum += c.width
			case kernNode:
				sum += c.width
			case ruleNode:
				sum += c.width
			}
		}
		if sum > widest {
			widest = sum
		}
	}
	return widest
}
