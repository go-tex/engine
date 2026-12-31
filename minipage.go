// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

// This file implements LaTeX's minipage environment: \begin{minipage}[pos]{width}
// … \end{minipage}. It is the environment form of \parbox — the body is the tokens
// between \begin{minipage} and the matching \end{minipage} rather than a braced
// group. The body is typeset (paragraphs, lists, nested environments — the normal
// LaTeX treatment) to the requested width and packed into a vbox placed inline, so
// several minipages sit side by side. The optional [pos] sets the box's vertical
// reference point — t (top line's baseline), b (bottom line's baseline) or c (the
// default, vertically centred), exactly as for \parbox.

// doMinipage implements \begin{minipage}[pos]{width} … \end{minipage}. It reads the
// optional [pos] and mandatory {width}, collects the environment body up to the
// matching \end{minipage}, typesets it at \hsize == width (saved/restored around the
// build), fixes the resulting vbox to that width, re-anchors it per [pos] and places
// it inline.
func (e *Engine) doMinipage() {
	// latex.ltx:11854 opens \@iiiminipage with \leavevmode, so a minipage met in
	// VERTICAL mode starts a paragraph and the next one joins it on the same line.
	// Without it each minipage became its own paragraph: two side-by-side panels
	// took two lines, and a \vbox holding two 40pt panels measured 61pt where
	// tectonic gives 22.5pt (#398). 12 of the corpus papers set their figures this
	// way, 54 times.
	e.leaveVMode()
	pos := e.scanOptBracketVPos() // t / c / b (default c)
	width := e.readBraceDimen()
	body := e.collectEnvBody("minipage")

	// A minipage is the one place where \textwidth legitimately stops being the page
	// measure. latex.ltx:11858-11862, \@iiiminipage:
	//
	//	\setbox\@tempboxa\vbox\bgroup
	//	  \color@begingroup
	//	    \hsize\@tempdima
	//	    \textwidth\hsize \columnwidth\hsize
	//	    \@parboxrestore
	//
	// All three on consecutive lines. \parbox does NOT do this — \@iiiparbox sets
	// \hsize and nothing else — and tectonic agrees: inside a 0.33\textwidth
	// minipage \the\textwidth reads 113.85063pt, inside the same-width \parbox it
	// still reads 345.0pt.
	//
	// Setting only the measure left \textwidth reporting the OUTER block, so
	// \includegraphics[width=\textwidth] in a 0.32\textwidth panel scaled to the
	// full measure — three times too wide, and its proportional height three times
	// too tall (#406). oneColHsize goes with it: inside the box there is no
	// two-column split for \textwidth to span.
	vbox := e.typesetMinipageVbox(body, width)

	vbox.width = width
	e.place(alignParbox(vbox, pos, e.axisHeight()))
}

// typesetMinipageVbox typesets body as the body of a minipage of the given width:
// \hsize, \textwidth and \columnwidth all become width, the two-column split is off, and
// all three are restored afterwards, except where the body assigned them \global. The
// subfigure environment is a minipage too (subcaption.sty and subfig build it on
// \minipage) and shares this one definition.
func (e *Engine) typesetMinipageVbox(body []tok, width int) (vbox *boxNode) {
	// The body runs in a group of its own, its last paragraph ended inside it:
	// latex.ltx:11858 opens the box with \vbox\bgroup, so \centering, \raggedright,
	// \parindent, \parskip, \leftskip... set inside the minipage end with it.
	//
	// \@parboxrestore (l.11862) zeroes \parindent, so no \noindent is needed, and
	// one would start a paragraph before the body: \@setminipage (l.11867) must
	// meet the body's own first paragraph or list. \endminipage is
	// \par\unskip ... \@minipagefalse (ltboxes.dtx:1357-1366; latex.ltx:11869-11878,
	// \unskip on l.11871), so glue ending the body does not lengthen the box.
	content := append([]tok{csTok("begingroup"), csTok("gotex@parboxreset"), csTok("gotex@setminipage")}, body...)
	content = append(content, csTok("par"), csTok("unskip"), csTok("@minipagefalse"), csTok("endgroup"))

	savedOne := e.oneColHsize // no TeX name, so nothing can assign it \global
	e.inMeasureGroup(func() {
		e.setEngineDimen(saveHsize, &e.hsize, width, false)
		e.setEngineDimen(saveTextWidth, &e.textWidth, width, false)
		e.setEngineDimen(saveColumnWidth, &e.columnWidth, width, false)
		e.oneColHsize = 0
		// \linewidth is stated by \gotex@parboxreset in the body's group (see doParbox).
		vbox = e.typesetGroupToVbox(content) // breaks the paragraphs to e.hsize == width
	})
	e.oneColHsize = savedOne
	return vbox
}

// inMeasureGroup runs fn inside a \begingroup of its own, for an environment that
// states a measure around its body: the outer values come back from the save stack,
// so a \global assignment in the body survives. Groups the body left open are
// closed with it.
func (e *Engine) inMeasureGroup(fn func()) {
	depth := len(e.groups)
	e.beginGroupKind(semiSimpleGroup)
	fn()
	for len(e.groups) > depth {
		e.endGroup()
	}
}

// inBoxGroup runs fn inside a group that stands for a box's braces: what fn leaves
// open ends with it, and a stray } or \endgroup read in it closes nothing outside.
func (e *Engine) inBoxGroup(fn func()) {
	saved := e.groupFence
	e.inMeasureGroup(func() {
		e.groupFence = len(e.groups)
		fn()
		e.groupFence = saved
	})
}

// honourColClose takes the \end{minipage} off the front of \beamer@colclose and
// leaves the REST of it in place. The closer beamer builds is
//
//	\def\beamer@colclose{\end{minipage}\hfill\end{actionenv}\ignorespaces}
//
// (beamerbaseframecomponents.sty:283), and a body scanner that meets the next
// \column has honoured only its FIRST half — the \end{minipage}. Emptying the whole
// macro, as this did, dropped the \end{actionenv} that pairs with the
// \begin{actionenv} the column opened: two columns then left one environment group
// open, and the \end{frame} that followed closed THAT instead of the frame, so the
// next frame never started its own page. A talk with two columns lost a page break
// and could emit its pages out of order (issue #205).
func (e *Engine) honourColClose() {
	m := e.eq["beamer@colclose"]
	rest := []tok(nil)
	if m != nil && m.kind == mMacro {
		rest = colCloseAfterEndMinipage(m.body)
	}
	e.define("beamer@colclose", &meaning{kind: mMacro, body: rest}, true)
}

// colCloseAfterEndMinipage returns what follows a leading \end{minipage} in a
// \beamer@colclose body, or nil when the body does not begin with one (nothing was
// honoured, so nothing is dropped).
func colCloseAfterEndMinipage(body []tok) []tok {
	if len(body) == 0 || !body[0].cs_ || body[0].cs != "end" {
		return nil
	}
	i, name := 1, ""
	if i < len(body) && !body[i].cs_ && body[i].cat == catBegin {
		i++
		for i < len(body) && !body[i].cs_ && body[i].cat != catEnd {
			name += string(body[i].ch)
			i++
		}
		if i < len(body) {
			i++ // the closing brace
		}
	}
	if name != "minipage" {
		return nil
	}
	return append([]tok(nil), body[i:]...)
}

// collectEnvBody reads raw tokens (no expansion) up to the matching \end{name} and
// returns the body tokens. It tracks nesting: a \begin{name} deeper in the body
// increments the depth and a \end{name} decrements it, so only the \end{name} at
// depth 0 terminates collection. \begin/\end of any other environment (a nested
// list, say) are copied verbatim into the body so they are processed normally when
// the body is later typeset. The pattern mirrors collectTabularBody.
func (e *Engine) collectEnvBody(name string) []tok {
	// Where the input stood before the scan, so nothing is lost if the \end never
	// comes. A body collected up front assumes the environment's \end is IN the input;
	// it need not be. beamer's rounded block opens \begin{minipage} inside
	// \beamerboxesrounded and only produces the matching \end later, from
	// \endbeamerboxesrounded — so the scanner drains what is pending, carries on into
	// the document text and swallows the rest of it. Measured, a talk with one rounded
	// block rendered ZERO pages (issue #115).
	mark, level := e.markInput(), len(e.levels)
	var body []tok
	depth := 0
	// Where the last \end{other} was stored, and for which environment. A scan that is
	// about to leave the file it began in gets ONE chance to reconsider it: see the
	// rewind below.
	lastEnd, lastEndName, rewound := -1, "", false
	for {
		t, ok := e.getNext()
		if ok && rewound == false && len(e.levels) < level && lastEnd < 0 {
			// The scan has left the file it began in without finding \end{name}, and
			// there is no stored \end{other} to reconsider (the rewind below). Stop
			// HERE rather than read on into the enclosing document.
			//
			// The \end is not coming from this input: the environment was opened by a
			// class or package whose closer arrives another way, and every token past
			// the file boundary belongs to the document, not to the body. Read on, they
			// were captured into a box nobody places — arXiv 2304.12934 loses its whole
			// reference list that way, 445 words, the worst text deficit in the corpus:
			// iucr.cls opens \begin{minipage}{\linewidth} inside a conditional while the
			// figure is being read from an \input file, and the raw scan took the \else
			// branch, the rest of the file, and everything after it.
			//
			// What is pushed back was GATHERED, never run — the same property that makes
			// the rewind above sound — so nothing is executed twice. The body flows on as
			// ordinary text: a locally wrong box, not a lost document.
			e.back(t)
			if len(body) > 0 {
				e.push(append([]tok(nil), body...))
			}
			e.endEnvGroup()
			return nil
		}
		if ok && !rewound && len(e.levels) < level && lastEnd >= 0 && e.endMacroLeadsToEnd(lastEndName) {
			// The scan has run off the end of the file it began in, and the last
			// \end{other} it stored leads to an \end after all — through one more macro,
			// which the narrow rule cannot see (endMacroLeadsToEnd). beamer's \column
			// opens \begin{minipage} and stores its \end{minipage} in \beamer@colclose,
			// run at \end{columns}: read raw, that \end{columns} was stored and the scan
			// went on into the document behind the file.
			//
			// Rewind to it and put the stored tail back. Nothing is re-EXECUTED: what is
			// pushed back was gathered, never run — which is what makes this sound where
			// re-running the whole scan is not.
			rewound = true
			tail := append([]tok(nil), body[lastEnd:]...)
			body = body[:lastEnd]
			hdr := 1 + len(braceNameToks(lastEndName))
			e.back(t)
			if len(tail) > hdr {
				e.push(append([]tok(nil), tail[hdr:]...))
			}
			e.push(append([]tok(nil), e.eq["end"+lastEndName].body...))
			lastEnd = -1
			continue
		}
		if ok && len(e.levels) < level && lastEnd >= 0 {
			// The scan has left the file it began in, it stored an \end{other} there,
			// and the rewind above cannot follow that \end to ours. Stop at the
			// boundary all the same: nothing past it belongs to this body.
			//
			// This is #115's shape read from a file. beamer's rounded block opens
			// \begin{minipage} in beamerboxesrounded and closes it from
			// \endbeamerboxesrounded, so the \end{block} stored here IS what will
			// produce our \end{minipage}, too many macros deep for the rewind to see.
			// A [fragile] frame reads its body back from a file, and the scan used to
			// carry on past that file's end into the document, to EOF: the next frames
			// were gathered raw and handed back with three groups unbalanced, the next
			// frame's body collection never found its \end{frame}, and it was lost with
			// everything after it (go-tex/engine#866).
			//
			// The gathered tokens go back, never having run. The environment's group
			// stays OPEN, unlike the exit above with no stored \end: here an \end is
			// still coming, and #816 measured what closing its group early costs.
			e.back(t)
			if len(body) > 0 {
				e.push(append([]tok(nil), body...))
			}
			return nil
		}
		if !ok {
			// The \end never came. Put back everything the scan read, so the material
			// flows as ordinary text — a locally wrong box, not a lost document.
			//
			// Only when the scan stayed on ONE input level: a mark records where the
			// mouth stood in the buffer it was reading, and a file opened or finished
			// mid-scan makes that position meaningless. Restoring across one cost two
			// arXiv papers, one of them everything it had.
			if len(e.levels) == level {
				e.restoreInput(mark)
				return nil
			}
			// ⛔ AND ACROSS A FILE BOUNDARY, THE BODY IS NOT THE BODY. Returning it
			// here handed the caller everything the scan had reached — which, when the
			// environment was opened inside an \input'ed file whose \end never comes,
			// is the rest of the DOCUMENT. Measured (go-tex/engine#786), a tikz node
			// with `text width` in an \input'ed figure file opens a minipage that pgf
			// never closes through this path, and this exit surrendered 134 tokens:
			// the node's text, \end{tikzpicture}, the document's remaining text and
			// \end{document} itself. doMinipage then typeset all of it into a 5cm vbox,
			// so the page lost everything after the \input — and SILENTLY, because the
			// \end{document} that would have ended the run went into the box too.
			//
			// restoreInput cannot be used (the mark is meaningless once a level has
			// come or gone, which is what the branch above is about), but the gathered
			// tokens can still go back the way the mid-scan guard sends them: they were
			// GATHERED, never run, so nothing is executed twice. The minipage comes out
			// empty — a locally wrong box, not a lost document, which is the rule the
			// other two exits of this scan already follow.
			//
			// ⛔ AND THE ENVIRONMENT'S GROUP STAYS OPEN (go-tex/engine#816). pgf's
			// node does not close its minipage with an \end{minipage} in the text: it
			// queues it with \aftergroup, to run when the node's own group ends —
			// which is inside the tokens just handed back. Closing the group HERE
			// left that \end{minipage} with nothing of its own to close, and the node's
			// text, read after it, ran outside its box: the node rendered empty.
			// Left open, the handed-back text is read inside the environment, and the
			// queued \end closes it where pgf meant it to. Measured on both corpora,
			// this exit is reached by 1 of 154 arXiv papers and 1 of 200 beamer talks,
			// and both gain their node text, without losing a page.
			if len(body) > 0 {
				e.push(append([]tok(nil), body...))
			}
			return nil
		}
		switch {
		case e.runsCsname(t):
			// \csname builds a control sequence that may be the \end this scanner hunts
			// (see runsCsname): run it so the sequence surfaces on the next iteration.
			e.runCsname(t)
		case depth == 0 && name == "minipage" && t.cs_ && t.cs == "column" && e.expandsToEnd(csTok("beamer@colclose")):
			// beamer's \column begins by running \beamer@colclose, which holds the
			// PREVIOUS column's closer (beamerbaseframecomponents.sty:281-283):
			//
			//	\newcommand<>\beamer@columncom[2][\beamer@colmode]{%
			//	  \beamer@colclose
			//	  \def\beamer@colclose{\end{minipage}\hfill\end{actionenv}\ignorespaces}%
			//
			// so a \column met while collecting a minipage's body IS that minipage's
			// deferred \end — and a raw scan never sees it, \column taking arguments
			// where the narrow expandsToEnd rule only reaches parameterless macros.
			// Read raw, the first column swallowed its sibling and everything after the
			// frame: a talk with two columns in a [fragile] frame rendered one page.
			//
			// The body ends here and \column goes back to open the next column;
			// \beamer@colclose is emptied because its \end{minipage} has just been
			// honoured, which is what beamer itself does after running it (:269).
			e.back(t)
			e.honourColClose()
			e.endEnvGroup()
			return body
		case t.cs_ && t.cs != "end" && t.cs != "begin" && e.expandsToEnd(t):
			// A user macro standing in for \end{...} (e.g. \newcommand\emp{\end{minipage}}):
			// read raw here it hides the \end, so the body scanner would run to EOF and
			// swallow the rest of the document. Expand it in place so the real \end token
			// surfaces next iteration (where the depth bookkeeping then handles it).
			// Narrow: only a parameterless macro whose body begins with \end (see
			// expandsToEnd), so ordinary body macros pass through into the body verbatim.
			e.expandMacro(e.meaningOf(t))
		case depth == 0 && t.cs_ && t.cs == "end"+name:
			// ⛔ \end{X} IS \endX. LaTeX2e pairs an environment by running \X and then
			// \endX, so a class that composes one out of another writes the bare
			// control sequences — sagej.cls:238-242 is
			//
			//	\def\abstract{\lrbox\absbox\minipage{\textwidth}…}
			//	\def\endabstract{\endminipage\endlrbox}
			//
			// and the minipage that gives that abstract its WIDTH is closed by
			// \endminipage, never by \end{minipage}. Hunting only the braced spelling,
			// this scan ran past it and the minipage constrained nothing: the whole
			// abstract came out as one horizontal list at its natural width, ending at
			// x=6619pt on a 612pt sheet with most of it drawn off the paper
			// (go-tex/engine#629 — the two widest lines in the corpus).
			//
			// Isolated: the same minipage inside \sbox, written \begin{minipage}{200pt}
			// … \end{minipage}, breaks into three lines 325pt wide; written
			// \minipage{200pt} … \endminipage it is one line 887pt wide.
			//
			// ⛔ And NO endEnvGroup here, unlike the \end{name} case below. That call
			// exists because \end{name} would have run an \endgroup matching the one
			// \begin{name} opened; a bare \X opened none, so closing one swallows the
			// surrounding group instead. Measured: with the call, the overfull line
			// went away and so did the whole abstract.
			return body
		case t.cs_ && t.cs == "end"+name:
			depth-- // a nested instance closes; re-emit for the nested typeset
			body = append(body, t)
		case t.cs_ && t.cs == name:
			depth++ // a nested instance opens in the same bare spelling
			body = append(body, t)
		case t.cs_ && t.cs == "end":
			n := e.readBraceName()
			switch {
			case n == name && depth == 0:
				e.endEnvGroup() // this \end was read here, so \end's \endgroup will not run
				return body     // the matching \end{name}: consume it and stop
			case n == name:
				depth-- // a nested instance closes; re-emit for the nested typeset
				body = append(body, csTok("end"))
				body = append(body, braceNameToks(n)...)
			case name == "minipage" && depth == 0 && e.endMacroLeadsToEnd(n) &&
				e.expandsToEnd(csTok("beamer@colclose")):
				// \end{columns} closes the open column the same way \column does: its
				// \endcolumns begins with \beamer@colclose (beamerbaseframecomponents
				// .sty:237), which holds this minipage's \end. Stored raw, the scan ran
				// past the whole columns block and shredded the frame — 17 pages to 1.
				// Push \end<n>'s body so \beamer@colclose, and then its \end{minipage},
				// surface for the depth bookkeeping — and then \gotex@endenv{n}, the
				// \endgroup \end{columns} owes its \begin (see the case below): without
				// it a frame of bare \column's ended one group deeper than it began.
				e.push(append(append(append([]tok(nil), e.eq["end"+n].body...),
					csTok("gotex@endenv")), braceNameToks(n)...))
			case e.endMacroExpandsToEnd(n):
				// \end{n} whose \end<n> macro produces the real terminator by
				// expansion rather than a literal token — elsarticle/ifacconf's
				// abstract is \setbox…=\vbox\bgroup…\begin{minipage}… closed by
				// \endabstract → \end{minipage}\hfill\egroup\egroup. Run \end<n> in
				// place so the generated \end{minipage} surfaces next iteration;
				// otherwise the raw scan runs past it to EOF, swallowing the body.
				//
				// ⛔ Followed by \gotex@endenv{n}: \end{n} is \end<n> THEN the \endgroup
				// that closes \begin{n}'s group (latex.go:52, ltmiscen.dtx), and the scan
				// consumed the \end. Pushing \end<n> alone left that group open. beamer's
				// column ENVIRONMENT is the shape (beamerbaseframecomponents.sty:268-279:
				// \endcolumn is {\end{minipage}\hfill\end{actionenv}\@ignoretrue}), and
				// the group it leaked was taken by \end{columns}' \egroup for the row's
				// \hbox: text after the columns was typeset on a page of its own, BEFORE
				// the frame (go-tex/engine#205).
				e.push(append(append(append([]tok(nil), e.eq["end"+n].body...),
					csTok("gotex@endenv")), braceNameToks(n)...))
			default:
				// re-emit \end{n} into the body (an ordinary non-matching \end), and
				// remember where, in case the scan later runs out of file (see above).
				if depth == 0 {
					lastEnd, lastEndName = len(body), n
				}
				body = append(body, csTok("end"))
				body = append(body, braceNameToks(n)...)
			}
		case t.cs_ && t.cs == "begin":
			n := e.readBraceName()
			if n == name {
				depth++ // a nested instance of this environment
			}
			// re-emit \begin{n} so the nested environment is opened when the body
			// is typeset (a nested minipage re-collects its own body then).
			body = append(body, csTok("begin"))
			body = append(body, braceNameToks(n)...)
		default:
			body = append(body, t)
		}
	}
}

// braceNameToks rebuilds the token sequence for a {name} group: an explicit-begin
// brace, the name's characters, and an explicit-end brace. Used to re-emit a
// \begin{other}/\end{other} that collectEnvBody read while scanning for its own
// terminator.
func braceNameToks(name string) []tok {
	toks := make([]tok, 0, len(name)+2)
	toks = append(toks, chTok('{', catBegin))
	for _, r := range name {
		toks = append(toks, chTok(r, catOther))
	}
	toks = append(toks, chTok('}', catEnd))
	return toks
}
