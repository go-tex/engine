// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

// The body's state, for the page assembly.
//
// TeX runs the output routine WHILE THE DOCUMENT IS BEING READ: \@outputpage
// typesets \@oddhead and \@oddfoot inside the document environment's group, with
// every local assignment the body has made still in force. This engine assembles
// its pages after the run, when that group has closed and the save stack has
// undone those assignments. A running head that reads one of them therefore reads
// the PREAMBLE's value.
//
// beamer is built on exactly such assignments. \beamer@lastminutepatches runs at
// \begin{document}, inside the group, and sets \beamer@sectionmax,
// \beamer@subsectionmax (beamerbasemisc.sty:96-99) and, through
// \beamer@calculateheadfoot, \sidebarheight, \footheight and \textheight
// (beamerbaseframecomponents.sty:163-184) — all local. The split outer theme's
// headline draws its section names only when \beamer@sectionmax is positive
// (beamerouterthemesplit.sty:46-51), so read back as 0 the headline kept its
// height and drew nothing (go-tex/engine#934). recordShipBands is the same defect
// met earlier for two registers (#924); this is the general form.
//
// recordBodyState runs at \end{document}, before the group closes (\gotex@shipbands,
// kernelhelpers.go). It walks the save stack and keeps, for every key an open
// group would restore, the value that key holds NOW. withBodyState reinstates
// those values around a piece of page assembly and puts the post-run values back
// afterwards, through the same restore code \endgroup uses — so every kind of
// saved quantity is covered by the one switch that already has to know them all.

// restoreSaved writes a saved value back into the table it came from. It is the
// body of \endgroup's unwinding (endGroup) and of withBodyState.
func (e *Engine) restoreSaved(s saveItem) {
	switch s.kind {
	case 0:
		if s.old == nil {
			delete(e.eq, s.name)
		} else {
			e.eq[s.name] = s.old
		}
	case 1:
		e.count[s.idx] = s.oldi
	case 2:
		if s.idx >= 256 {
			e.setHighCat(rune(s.idx), s.oldc)
		} else {
			e.catcode[rune(s.idx)] = s.oldc
		}
	case 3:
		e.dimen[s.idx] = s.oldd
	case 4:
		e.skip[s.idx] = s.oldg
	case 5:
		e.curFont = s.oldf
	case 6:
		e.leftskip = s.oldg
	case 7:
		e.rightskip = s.oldg
	case 8:
		e.curColor = uint32(s.oldi)
	case 9:
		e.everypar = s.oldtoks
	case 10:
		e.box[s.idx] = s.oldbox
	case saveSfcode:
		e.sfcode[rune(s.idx)] = s.oldi
	case saveSpaceFactor:
		e.spaceFactor = s.oldi
	case saveHsize:
		e.hsize = s.oldd
	case saveVsize:
		e.vsize = s.oldd
	case saveParindent:
		e.parindent = s.oldd
	case saveBaselineskip:
		e.baselineskip = s.oldd
	case saveBaseBaselineskip:
		e.baseBaselineskip = s.oldd
	case saveLineskiplimit:
		e.lineskiplimit = s.oldd
	case saveLineskip:
		e.lineskip = s.oldd
	case saveTextWidth:
		e.textWidth = s.oldd
	case saveColumnWidth:
		e.columnWidth = s.oldd
	case saveParShape:
		e.parShape = s.oldshp
	case saveLineWidth:
		e.lineWidth = s.oldd
	case saveColorName:
		if s.oldd == 0 {
			delete(e.colors, s.name)
		} else {
			e.colors[s.name] = uint32(s.oldi)
		}
	}
}

// currentSaved is the inverse of restoreSaved: an item for the same key as s that
// holds the value the key has now, so that restoreSaved(currentSaved(s)) changes
// nothing. ok is false for a key whose present state the item cannot express —
// an \sfcode the table has never stored, which restoreSaved could only write as
// an explicit value.
func (e *Engine) currentSaved(s saveItem) (saveItem, bool) {
	c := saveItem{kind: s.kind, name: s.name, idx: s.idx}
	switch s.kind {
	case 0:
		c.old = e.eq[s.name]
	case 1:
		c.oldi = e.count[s.idx]
	case 2:
		c.oldc = e.catOf(rune(s.idx))
	case 3:
		c.oldd = e.dimen[s.idx]
	case 4:
		c.oldg = e.skip[s.idx]
	case 5:
		c.oldf = e.curFont
	case 6:
		c.oldg = e.leftskip
	case 7:
		c.oldg = e.rightskip
	case 8:
		c.oldi = int(e.curColor)
	case 9:
		c.oldtoks = e.everypar
	case 10:
		c.oldbox = e.box[s.idx]
	case saveSfcode:
		v, ok := e.sfcode[rune(s.idx)]
		if !ok {
			return c, false
		}
		c.oldi = v
	case saveSpaceFactor:
		c.oldi = e.spaceFactor
	case saveHsize:
		c.oldd = e.hsize
	case saveVsize:
		c.oldd = e.vsize
	case saveParindent:
		c.oldd = e.parindent
	case saveBaselineskip:
		c.oldd = e.baselineskip
	case saveBaseBaselineskip:
		c.oldd = e.baseBaselineskip
	case saveLineskiplimit:
		c.oldd = e.lineskiplimit
	case saveLineskip:
		c.oldd = e.lineskip
	case saveTextWidth:
		c.oldd = e.textWidth
	case saveColumnWidth:
		c.oldd = e.columnWidth
	case saveParShape:
		c.oldshp = e.parShape
	case saveLineWidth:
		c.oldd = e.lineWidth
	case saveColorName:
		if v, ok := e.colors[s.name]; ok {
			c.oldd, c.oldi = 1, int(v)
		}
	default:
		return c, false
	}
	return c, true
}

// saveKey identifies what a save item restores: two items with the same key
// write the same place.
type saveKey struct {
	kind int
	name string
	idx  int
}

// resetByOutput reports the save kinds LaTeX's \@outputpage resets before it
// typesets the head and foot (ltoutput.dtx): \@parboxrestore (\everypar,
// \leftskip, \rightskip, \parshape, the space factor), \reset@font,
// \normalsfcodes and \normalcolor. The body's value of one of these never
// reaches a running head; carried there, a body left in \sffamily set the page
// number in sans.
func resetByOutput(kind int) bool {
	switch kind {
	case 5, 6, 7, 8, 9, saveParShape, saveSpaceFactor, saveSfcode:
		return true
	}
	return false
}

// recordBodyState keeps the present value of every key the open groups would
// restore. See the file comment.
func (e *Engine) recordBodyState() {
	e.bodyState = nil
	seen := map[saveKey]bool{}
	for i := len(e.save) - 1; i >= 0; i-- {
		s := e.save[i]
		k := saveKey{s.kind, s.name, s.idx}
		if seen[k] || resetByOutput(s.kind) {
			continue
		}
		seen[k] = true
		if c, ok := e.currentSaved(s); ok {
			e.bodyState = append(e.bodyState, c)
		}
	}
}

// useBodyVsize sets \vsize to the body's value for the pagination and returns
// what puts the post-run value back.
//
// TeX's page builder reads \vsize as the page fills, while the body runs
// (tex.web §19321, page_goal := vsize), so a \vsize the body assigned locally is
// the page goal of every page after it. beamer assigns it so at
// \begin{document}: \beamer@calculateheadfoot sets \vsize to the paper less the
// headline and footline (beamerbaseframecomponents.sty:178-183). Paginated with
// the preamble's \vsize, a Berlin slide's text block was packed to 244.69pt
// instead of 228.68pt, and its footline fell 16pt below the paper
// (go-tex/engine#934). Only \vsize is reinstated here: the rest of the body's
// state is for the heads and feet (withBodyState).
func (e *Engine) useBodyVsize() (restore func()) {
	for _, s := range e.bodyState {
		if s.kind == saveVsize {
			post := e.vsize
			e.vsize = s.oldd
			return func() { e.vsize = post }
		}
	}
	return func() {}
}

// withBodyState runs f with the body's state reinstated, then puts back what was
// there before. A document that never reached \end{document}, or that assigned
// nothing locally, has no body state and f runs as it is.
func (e *Engine) withBodyState(f func()) {
	if len(e.bodyState) == 0 {
		f()
		return
	}
	// A value is reinstated only when the present one can be put back: otherwise
	// it would outlive the page assembly it was reinstated for.
	undo := make([]saveItem, 0, len(e.bodyState))
	for _, s := range e.bodyState {
		if c, ok := e.currentSaved(s); ok {
			undo = append(undo, c)
			e.restoreSaved(s)
		}
	}
	defer func() {
		for _, s := range undo {
			e.restoreSaved(s)
		}
	}()
	f()
}
