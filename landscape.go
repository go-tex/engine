package engine

// The landscape environment of lscape.sty and pdflscape.sty.
//
// Bibliography: lscape.dtx v3.02 (2020/05/28) and pdflscape.dtx v0.14 (2025-06-23).
//
//	\def\landscape{\clearpage\begingroup \vsize=\textwidth \hsize=\textheight
//	               \linewidth=\columnwidth=\hsize \@colroom=\@colht=\textheight=\vsize
//	               \let\@makecol … \LS@rot …}
//	\def\endlandscape{\ifGin@pdftex\pdfpageattr{/Rotate 90}\fi \clearpage\endgroup …}
//	\def\LS@rot{\setbox\@outputbox\vbox{\hbox{\rotatebox{90}{\box\@outputbox}}}}
//
// So inside the environment the page is typeset SIDEWAYS: the measure is the portrait
// \textheight and the page height the portrait \textwidth. Each page is closed by
// \clearpage on both sides, and only the text block (\@outputbox) is rotated — the
// head and the foot stay where the portrait page keeps them. pdflscape adds
// /Rotate 90 to every page shipped inside the environment; plain lscape does so
// only under its pdftex option.
//
// The engine paginates after the document has run, so the environment records the
// range of the main list it covers (landscapeSpan) and Pages() paginates the
// portrait and landscape ranges one after the other, each with its own page height.

// landscapeSpan is the range [from, to) of the main vertical list typeset inside one
// \begin{landscape}, with the page height (\vsize) in force there.
type landscapeSpan struct {
	from, to int
	vsize    int
	pdf      bool // pages carry /Rotate 90
}

const landscapeFormat = `
\def\landscape{\clearpage\begingroup\gotex@lsbegin}
\def\endlandscape{\clearpage\gotex@lsend\endgroup}
`

// registerLandscape defines the environment for lscape or pdflscape. pdftex is
// lscape's option; pdflscape implies it.
func (e *Engine) registerLandscape(name string, opts []string) {
	if name == "pdflscape" || hasOption(opts, "pdftex") {
		e.landscapePDF = true
	}
	// LoadFormat parks the caller's pending lists and input levels itself.
	_ = e.LoadFormat(landscapeFormat)
}

func (e *Engine) registerLandscapePrims() {
	e.prim("gotex@lsbegin", func(e *Engine) {
		// A landscape inside a landscape. DELIBERATE, DOCUMENTED DIVERGENCE: real
		// LaTeX does not typeset this. Inside the outer environment \@makecol is
		// already \LS@makecol\LS@rot (lscape.dtx v3.02:117), so the inner
		// \let\LS@makecol=\@makecol (:103) makes \LS@makecol recursive, and LaTeX
		// stops with "TeX capacity exceeded" at the next \@makecol; the inner
		// geometry is never re-swapped. We do not reproduce the overflow: the text
		// of the inner span is part of the outer one, as ONE run of sideways text,
		// which the outermost \end closes (:124-132). Opening a second span laid
		// the inner range out twice.
		e.landscapeDepth++
		if e.landscapeDepth > 1 {
			return
		}
		tw, v := e.fullWidth(), e.vsize
		// \textwidth keeps its portrait value inside the environment: lscape.dtx
		// assigns \hsize, \linewidth, \columnwidth, \vsize, \@colroom, \textheight
		// and \@colht (:107-113), never \textwidth.
		e.landscapeTextWidth = tw
		e.setEngineDimen(saveHsize, &e.hsize, v, false)
		e.setLineWidth(v, false)
		e.setColumnWidth(v, false)
		e.setEngineDimen(saveVsize, &e.vsize, tw, false)
		e.landscapeSpans = append(e.landscapeSpans, landscapeSpan{
			from: len(e.mvl), to: -1, vsize: tw, pdf: e.landscapePDF,
		})
	})
	e.prim("gotex@lsend", func(e *Engine) {
		if e.landscapeDepth > 0 {
			e.landscapeDepth--
		}
		if e.landscapeDepth > 0 {
			return // an inner \end: the outer span stays open
		}
		e.landscapeTextWidth = 0
		if n := len(e.landscapeSpans); n > 0 && e.landscapeSpans[n-1].to < 0 {
			e.landscapeSpans[n-1].to = len(e.mvl)
		}
	})
}

// rotateTextBlock turns the text block of a landscape page a quarter turn
// counter-clockwise, as \LS@rot does with \@outputbox, and leaves any other page alone.
func (e *Engine) rotateTextBlock(b *boxNode) *boxNode {
	if !e.landscapeRot || b == nil {
		return b
	}
	r := vpackSP([]node{hpackSP([]node{newTransform(b, 0, 1, -1, 0, 90)}, packNatural, 0)}, packNatural, 0)
	r.textBlock = b.textBlock
	return r
}

// pagesByLandscape paginates the main list as alternating portrait and landscape
// ranges, numbering the pages continuously.
func (e *Engine) pagesByLandscape() []*boxNode {
	full := e.mvl
	fullRegs := e.colRegions
	fullBars := e.barriers
	savedV := e.vsize
	var pages []*boxNode
	run := func(from, to int, span *landscapeSpan) {
		if from >= to {
			return
		}
		e.mvl = full[from:to]
		e.colRegions = rebaseRegions(fullRegs, from, to)
		e.barriers = rebaseBarriers(fullBars, from, to)
		e.pageBase = len(pages)
		if span != nil {
			e.vsize, e.landscapeRot, e.landscapeOn = span.vsize, true, span.pdf
		}
		pages = append(pages, e.pagesPlain()...)
		e.vsize, e.landscapeRot, e.landscapeOn = savedV, false, false
	}
	at := 0
	for i := range e.landscapeSpans {
		s := e.landscapeSpans[i]
		if s.to < 0 { // \end{landscape} never came: the rest of the document is sideways
			s.to = len(full)
		}
		run(at, s.from, nil)
		run(s.from, s.to, &s)
		at = s.to
	}
	run(at, len(full), nil)
	e.mvl, e.colRegions, e.barriers, e.pageBase = full, fullRegs, fullBars, 0
	return pages
}

// rebaseBarriers keeps the \FloatBarrier marks of the range [from, to) and moves them to
// its start. A mark sits BEFORE the node at its index, so one on the boundary closes the
// range that ends there; one at the head of the document belongs to the first range.
func rebaseBarriers(bars []barrierAt, from, to int) []barrierAt {
	var out []barrierAt
	for _, b := range bars {
		if (b.at > from || from == 0) && b.at <= to {
			b.at -= from
			out = append(out, b)
		}
	}
	return out
}

// rebaseRegions keeps the column regions that start inside [from, to) and moves them to
// the start of that range. A range that begins inside a region inherits its column mode.
func rebaseRegions(regs []colRegion, from, to int) []colRegion {
	if len(regs) == 0 {
		return nil
	}
	var out []colRegion
	var prev *colRegion
	for i := range regs {
		r := regs[i]
		switch {
		case r.at < from:
			prev = &regs[i]
		case r.at < to:
			r.at -= from
			out = append(out, r)
		}
	}
	if prev != nil && (len(out) == 0 || out[0].at > 0) {
		seed := *prev
		seed.at = 0
		out = append([]colRegion{seed}, out...)
	}
	return out
}
