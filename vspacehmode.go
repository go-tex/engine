package engine

// vspaceInParagraph is \vspace met in horizontal mode. It does NOT end the
// paragraph: \@vspace and \@vspacer (ltspace.dtx) hand the space to \vadjust,
// which puts it under the line it was written on, between \@bsphack and
// \@esphack so that the spaces around the command stay one space.
//
// ⛔ It contributed to the vertical list at once, so "AAA\vspace{10pt} BBB" was
// two lines where TeX sets one, and whatever followed on that line — the second
// \raisebox of eptcs's \@maketitle (2604.06878) — started a paragraph of its own.
func (e *Engine) vspaceInParagraph(star bool, g glueSpec) {
	saved := e.lastSkip()
	list := []node{glueNode{spec: g}, glueNode{}} // \vskip\z@skip
	if star {
		// The zero-height rule and \nobreak that keep the space at a page top.
		list = append([]node{ruleNode{widthRun: true}, penaltyNode{penalty: 10000}}, list...)
	}
	e.place(adjustNode{list: list})
	if saved.width > 0 { // \@esphack
		e.place(penaltyNode{penalty: 10000})
		e.place(glueNode{})
		e.ignoreSpaces()
	}
}
