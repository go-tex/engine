package engine

// vspaceInParagraph is \vspace met in horizontal mode. It does NOT end the
// paragraph: \@vspace and \@vspacer (ltspace.dtx) hand the space to \vadjust,
// which puts it under the line it was written on, between \@bsphack and
// \@esphack so that the spaces around the command stay one space.
//
// ⛔ It contributed to the vertical list at once, so "AAA\vspace{10pt} BBB" was
// two lines where TeX sets one, and whatever followed on that line — the second
// \raisebox of eptcs's \@maketitle (2604.06878) — started a paragraph of its own.
//
// An \item with nothing after its label is the exception: see itemNotStarted.
func (e *Engine) vspaceInParagraph(star bool, g glueSpec) {
	saved := e.lastSkip()
	list := []node{glueNode{spec: g}, glueNode{}} // \vskip\z@skip
	if star {
		// The zero-height rule and \nobreak that keep the space at a page top.
		list = append([]node{ruleNode{widthRun: true}, penaltyNode{penalty: 10000}}, list...)
	}
	if e.itemNotStarted() {
		// NOT contribute, which would end the paragraph and set the label alone.
		e.mvl = append(e.mvl, list...)
		e.ignoreSpaces()
		return
	}
	if e.endCentredLine() {
		e.mvl = append(e.mvl, list...)
		e.ignoreSpaces()
		return
	}
	e.place(adjustNode{list: list})
	if saved.width > 0 { // \@esphack
		e.place(penaltyNode{penalty: 10000})
		e.place(glueNode{})
		e.ignoreSpaces()
	}
}

// itemNotStarted reports whether an \item's paragraph holds nothing but the
// label. LaTeX is still in VERTICAL mode there — \@item puts the label into
// \@labels and \everypar sets it once text begins (ltlists.dtx) — so a \vspace
// goes above the item's first line. This engine sets some labels at once, and
// \gotex@vitem records where they end.
func (e *Engine) itemNotStarted() bool {
	if e.itemTextAt == 0 || e.itemTextAt-1 > len(e.parList) {
		return false
	}
	for _, n := range e.parList[e.itemTextAt-1:] {
		switch n.(type) {
		case glueNode, penaltyNode, specialNode, markNode, adjustNode:
		default:
			return false
		}
	}
	return true
}

// endCentredLine ends the paragraph when a \\ was the last thing in it and the
// text is centred or ragged. There \\ is \@centercr, which ENDS THE PARAGRAPH
// (ltmiscen.dtx), so a \vspace after it is met in vertical mode. This engine
// keeps \\ a forced line break under \centering, so the break is taken back
// here, where the difference shows, and the paragraph ended in its place.
func (e *Engine) endCentredLine() bool {
	if e.leftskip.stretchOrder == 0 && e.rightskip.stretchOrder == 0 {
		return false
	}
	i := len(e.parList) - 1
	for ; i >= 0; i-- { // the spaces and specials written after the \\
		if g, ok := e.parList[i].(glueNode); ok && g.spec.stretchOrder == 0 {
			continue
		}
		if _, ok := e.parList[i].(specialNode); ok {
			continue
		}
		break
	}
	if i < 2 {
		return false
	}
	// gotex@cr's own three nodes: \nobreak, \hfil, \break.
	br, ok := e.parList[i].(penaltyNode)
	fil, isFil := e.parList[i-1].(glueNode)
	nb, isNb := e.parList[i-2].(penaltyNode)
	if !ok || br.penalty != -10000 || !isFil || fil.spec.stretchOrder == 0 || !isNb || nb.penalty != 10000 {
		return false
	}
	e.parList = e.parList[:i-2]
	e.endParagraph()
	e.suppressParskip = true // \@xcentercr's \addvspace{-\parskip}
	return true
}
