// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

// This file is the beginning of TeX's stomach: the part that consumes scanned
// quantities (dimensions and glue) to build node lists and pack them into boxes.
// It implements explicit boxes (\hbox/\vbox with `to`/`spread`), the material
// nodes that go inside them (\kern, \hskip/\vskip and the fil glues, \hrule/
// \vrule, \penalty, nested boxes), box registers (\setbox/\box/\copy) and the
// box-dimension parameters (\wd/\ht/\dp). All arithmetic is in scaled points, so
// packed dimensions match TeX exactly. Glue-setting for rendering comes later;
// this milestone is about faithful box *dimensions*.

const defaultRule = 26214 // 0.4pt in sp, TeX's default_rule thickness

// node is one item of horizontal or vertical material inside a box.
type node interface{ isNode() }

// kernNode is \kern: an explicit space with no stretch. space marks the ones that
// stand for a SPACE THE AUTHOR TYPED — verbatim sets its spaces this way, since a
// verbatim space must not stretch — so the text layer can write one. Left to the
// geometric guess, a verbatim space fell just under the quarter-em threshold and
// vanished from the text layer: a reader copying a code listing out of the output
// got "//Findthedatapointsinthesamebucket".
//
// font is TeX's subtype normal: a kern the font's kern program put between two
// characters. Every other kern (\kern, \/, a spacing command, the engine's own
// padding) is TeX's explicit one and is the zero value. Only a font kern is part
// of a word to the hyphenation pass.
type kernNode struct {
	width int
	space bool
	font  bool
}
type glueNode struct { // \hskip/\vskip and the fil glues
	spec   glueSpec
	leader glueLeader // if set, the glue's set width is painted as a leader
	// cell is the width of one leader tile in sp. Zero means the tile plain TeX's
	// \dotfill uses (\hbox to .44em); LaTeX's TOC leader is wider (see tocDotCell),
	// and it has to be measured where the font is known, not at render time.
	cell int
	// tile is the box or rule of a real \leaders/\cleaders/\xleaders (leaders.go);
	// nil for ordinary glue and for the two built-in fills above. lmode says how the
	// tiles are laid out in the glue's width.
	tile  node
	lmode leaderMode
}

// glueLeader marks a glue node that should be rendered as \leaders-like fill:
// a horizontal rule (\hrulefill) or a row of dots (\dotfill) spanning its set
// width. leaderNone (the zero value) is ordinary glue that paints nothing.
type glueLeader uint8

const (
	leaderNone glueLeader = iota
	leaderRule
	leaderDots
)

// fillGlue returns 0pt plus 1fill (order-2 infinite stretch), the glue LaTeX's
// \fill uses; \hfill, \hrulefill and \dotfill are all built on it.
func fillGlue() glueSpec { return glueSpec{stretch: unity, stretchOrder: 2} }

// adjustNode is \vadjust: vertical material carried inside a HORIZONTAL list, to be
// moved out into the enclosing vertical list after the line it rode in.
//
// tex.web §2994-3001 — "an adjust_node, which occurs only in horizontal lists … is
// used to implement TeX's \vadjust operation. The adjust_ptr field points to the vlist
// containing this material". §12900-12903: when `adjust_tail` is non-null, hpack
// REMOVES every adjust node and appends its material to that list, so the node
// contributes no width to the line. §17435 arms `adjust_tail` just before packaging a
// line and §17413-17418 appends the line box FIRST, then the adjustment — which is the
// order the line loop follows.
//
// ⛔ It carries the LIST, not a box: §21217-21227 vpacks the material only to settle
// \prevdepth and then takes `list_ptr(p)` back out, so the material is spliced into
// the vertical list raw and the page builder sees it as if it had been written there.
type adjustNode struct{ list []node }

type penaltyNode struct{ penalty int } // \penalty
type ruleNode struct {                 // \hrule/\vrule
	width, height, depth          int
	widthRun, heightRun, depthRun bool   // a "running" dimension follows the box
	color                         uint32 // 0xRRGGBB fill, like charNode's (0 = black)
}
type charNode struct { // a set character from the current font (metrics in sp)
	ch                   rune
	width, height, depth int
	srcLine              int     // 1-based source line this glyph came from (0 = unknown)
	size                 float64 // font size in points this glyph was set at (0 = base)
	color                uint32  // 0xRRGGBB fill colour (0 = default black)
	// face is the font this glyph was MEASURED with, which is also the one it must
	// be DRAWN with. tex.web §134 gives a char_node exactly these two fields —
	// "@d font == type {the font code in a char_node}" — and this one had only the
	// character: the drivers each carried a single face for the whole document and
	// redrew every glyph in it. Metrics were right and shapes were wrong, so
	// \textbf, \textit, \texttt and \verb came back set in the roman (#590).
	//
	// nil means the driver's own face, which is what a synthetic glyph with no
	// font to name (a test fixture) gets. The face already carries its SIZE, so a
	// node that names one needs no separate size: see charFace.
	face fontFace
	// covered marks material beamer is hiding on THIS overlay: it keeps its
	// metrics — the line and the page must look the same whether or not the step
	// has arrived — and draws no ink. See doBeginInvisible.
	covered bool
}

// discNode is a break OPPORTUNITY. pre is what TeX's \discretionary calls the
// pre-break text — what appears at the end of the line when the break is taken.
// Liang hyphenation sets it to "-"; \discretionary{}{}{}, which is what a .bbl
// writes to let a long DOI break, sets it EMPTY and must not grow a hyphen.
type discNode struct {
	penalty int
	pre     string
	// preWidth is the width of pre in sp (tex.web's disc_width, §840-842): the
	// breaker charges it to the line that breaks here (try_break, §869-870).
	// Liang's own hyphenation points leave it 0.
	preWidth int
}

func (kernNode) isNode()    {}
func (glueNode) isNode()    {}
func (penaltyNode) isNode() {}
func (ruleNode) isNode()    {}
func (charNode) isNode()    {}
func (discNode) isNode()    {}
func (adjustNode) isNode()  {}
func (*boxNode) isNode()    {}

type boxKind uint8

const (
	hbox boxKind = iota
	vbox
)

// boxNode is a packed hbox or vbox with its reference-point dimensions (sp) and
// the glue-set that renders its glue to the target size.
type boxNode struct {
	kind                 boxKind
	width, height, depth int
	shift                int     // shift amount (\raise/\lower/\moveleft — future)
	list                 []node  // contents
	glueSet              float64 // set ratio applied to matching-order glue
	glueOrder            int     // order (0..3) the set applies to
	glueSign             int     // 0 normal, 1 stretching, 2 shrinking
	srcLine              int     // 1-based source line (first stamped child; 0 = unknown)
	// textBlock marks \@outputbox: the page's text block, packed to \@colht and
	// shipped INSIDE a taller page box that also carries the running foot (see
	// withFootAtFootskip, footnote.go). Anything that wants the page's text —
	// a renderer, a measurement, a test walking the page — wants this box and
	// not the page, and inferring it from the page's shape is how a walker ends
	// up measuring the folio.
	textBlock bool
	// pageRotate is the page's /Rotate in degrees, set on a page box shipped inside
	// \begin{landscape} when pdflscape (or lscape[pdftex]) is loaded (landscape.go).
	pageRotate int
	// pageShift is, on a PAGE box, how far right its content sits from where an odd
	// page's does: \evensidemargin - \oddsidemargin on an even page of a twoside
	// document, 0 everywhere else (see pageMarginShift).
	pageShift int
	// overlays are, on a PAGE box, the eso-pic pictures drawn at the paper's
	// lower-left corner behind or over the body (see shippic.go).
	overlays []pageOverlay
}

type packMode uint8

const (
	packNatural packMode = iota
	packTo
	packSpread
)

// ── packing ─────────────────────────────────────────────────────────────────

// hpackSP packs a horizontal list into an hbox, setting the width per mode and the
// height/depth to the extremes of the contents (TeX §649). Glue-set computation
// for rendering is deferred; dimensions are exact.
func hpackSP(list []node, mode packMode, target int) *boxNode {
	natural, h, d := 0, 0, 0
	for _, n := range list {
		switch c := n.(type) {
		case kernNode:
			natural += c.width
		case charNode:
			natural += c.width
			if c.height > h {
				h = c.height
			}
			if c.depth > d {
				d = c.depth
			}
		case mathNode:
			natural += c.width
			if c.height > h {
				h = c.height
			}
			if c.depth > d {
				d = c.depth
			}
		case imageNode:
			natural += c.width
			if c.height > h {
				h = c.height
			}
			if c.depth > d {
				d = c.depth
			}
		case glueNode:
			natural += c.spec.width
		case ruleNode:
			if !c.widthRun {
				natural += c.width
			}
			if !c.heightRun && c.height > h {
				h = c.height
			}
			if !c.depthRun && c.depth > d {
				d = c.depth
			}
		case *boxNode:
			natural += c.width
			if hh := c.height - c.shift; hh > h {
				h = hh
			}
			if dd := c.depth + c.shift; dd > d {
				d = dd
			}
		case frameNode:
			natural += c.width()
			if c.height() > h {
				h = c.height()
			}
			if c.depth() > d {
				d = c.depth()
			}
		case decoNode:
			natural += c.width()
			if c.height() > h {
				h = c.height()
			}
			if c.depth() > d {
				d = c.depth()
			}
		case transformNode:
			natural += c.width()
			if c.height() > h {
				h = c.height()
			}
			if c.depth() > d {
				d = c.depth()
			}
		case linkNode:
			natural += c.width()
			if c.height() > h {
				h = c.height()
			}
			if c.depth() > d {
				d = c.depth()
			}
		case internalLinkNode:
			natural += c.width()
			if c.height() > h {
				h = c.height()
			}
			if c.depth() > d {
				d = c.depth()
			}
		}
	}
	b := &boxNode{kind: hbox, width: packWidth(natural, mode, target), height: h, depth: d, list: list, srcLine: firstSrcLine(list)}
	setGlue(b, b.width-natural, list)
	return b
}

// vpackSP packs a vertical list into a vbox: the width is the widest item, and the
// height accumulates each item's size carrying the running depth (TeX §668). The
// height is set per mode; the depth is the last box/rule's depth.
func vpackSP(list []node, mode packMode, target int) *boxNode {
	w, x, d := 0, 0, 0
	for _, n := range list {
		switch c := n.(type) {
		case kernNode:
			x += d + c.width
			d = 0
		case charNode: // unusual in a vlist; treat like a small box
			if c.width > w {
				w = c.width
			}
			x += d + c.height
			d = c.depth
		case mathNode: // display math on the vertical list
			if c.width > w {
				w = c.width
			}
			x += d + c.height
			d = c.depth
		case glueNode:
			x += d + c.spec.width
			d = 0
		case ruleNode:
			if !c.widthRun && c.width > w {
				w = c.width
			}
			x += d + c.height
			d = c.depth
		case *boxNode:
			if c.width+c.shift > w {
				w = c.width + c.shift
			}
			x += d + c.height
			d = c.depth
		case spanNode: // a stray full-width band (normally lifted out by the two-column pager)
			if c.box != nil {
				if c.box.width > w {
					w = c.box.width
				}
				x += d + c.box.height
				d = c.box.depth
			}
		case frameNode:
			if c.width() > w {
				w = c.width()
			}
			x += d + c.height()
			d = c.depth()
		case decoNode:
			if c.width() > w {
				w = c.width()
			}
			x += d + c.height()
			d = c.depth()
		case transformNode:
			if c.width() > w {
				w = c.width()
			}
			x += d + c.height()
			d = c.depth()
		case linkNode:
			if c.width() > w {
				w = c.width()
			}
			x += d + c.height()
			d = c.depth()
		case internalLinkNode:
			if c.width() > w {
				w = c.width()
			}
			x += d + c.height()
			d = c.depth()
		}
	}
	b := &boxNode{kind: vbox, width: w, height: packWidth(x, mode, target), depth: d, list: list, srcLine: firstSrcLine(list)}
	setGlue(b, b.height-x, list)
	return b
}

// packWidth resolves a natural size against the packing mode (to/spread/natural).
func packWidth(natural int, mode packMode, target int) int {
	switch mode {
	case packTo:
		return target
	case packSpread:
		return natural + target
	default:
		return natural
	}
}

// setGlue computes the glue-set that stretches or shrinks the list's glue to
// absorb `excess` sp (target − natural), storing it on the box (TeX §657/§664).
// The highest glue order present dominates; a positive excess stretches, a
// negative one shrinks (finite shrink is capped at its total, glueSet ≤ 1).
func setGlue(b *boxNode, excess int, list []node) {
	if excess == 0 {
		return
	}
	var stretch, shrink [4]int
	for _, n := range list {
		if g, ok := n.(glueNode); ok {
			stretch[g.spec.stretchOrder] += g.spec.stretch
			shrink[g.spec.shrinkOrder] += g.spec.shrink
		}
	}
	if excess > 0 {
		order := highestOrder(stretch)
		if total := stretch[order]; total > 0 {
			b.glueSign, b.glueOrder, b.glueSet = 1, order, float64(excess)/float64(total)
		}
		return
	}
	order := highestOrder(shrink)
	if total := shrink[order]; total > 0 {
		set := float64(-excess) / float64(total)
		if order == 0 && set > 1 {
			set = 1 // finite shrink cannot exceed its total
		}
		b.glueSign, b.glueOrder, b.glueSet = 2, order, set
	}
}

// highestOrder returns the largest index with a non-zero total (0 if all zero).
func highestOrder(totals [4]int) int {
	for o := 3; o > 0; o-- {
		if totals[o] != 0 {
			return o
		}
	}
	return 0
}

// setWidth returns a glue node's rendered width under a box's glue-set: its
// natural width adjusted by the matching-order stretch or shrink (TeX §625).
func (b *boxNode) setWidth(g glueSpec) int {
	w := g.width
	switch b.glueSign {
	case 1:
		if g.stretchOrder == b.glueOrder {
			w += int(b.glueSet * float64(g.stretch))
		}
	case 2:
		if g.shrinkOrder == b.glueOrder {
			w -= int(b.glueSet * float64(g.shrink))
		}
	}
	return w
}

// cloneBox deep-copies a box (for \copy, which leaves the register intact).
func cloneBox(b *boxNode) *boxNode {
	if b == nil {
		return nil
	}
	cp := *b
	cp.list = make([]node, len(b.list))
	for i, n := range b.list {
		if sub, ok := n.(*boxNode); ok {
			cp.list[i] = cloneBox(sub)
		} else {
			cp.list[i] = n
		}
	}
	return &cp
}

// ── box construction ─────────────────────────────────────────────────────────

// scanBox reads a <box>: \hbox…/\vbox…, or \box<n>/\copy<n>. Returns nil if the
// next token is not a box producer (backed out).
func (e *Engine) scanBox() *boxNode {
	e.skipOptSpace()
	t, ok := e.getXToken()
	if !ok {
		return nil
	}
	if t.cs_ {
		if m := e.eq[t.cs]; m != nil && m.kind == mPrim {
			switch m.name {
			case "hbox":
				return e.makeBox(hbox)
			case "vbox":
				return e.makeBox(vbox)
			case "vtop":
				return e.makeVtop()
			case "vsplit":
				return e.doVsplit()
			case "box":
				n := e.scanInt()
				b := e.getBox(n)
				e.setBox(n, nil) // \box empties the register
				return b
			case "copy":
				return cloneBox(e.getBox(e.scanInt()))
			case "lastbox":
				return e.takeLastBox()
			}
		}
	}
	e.back(t)
	return nil
}

// makeBox reads an optional `to <dimen>` / `spread <dimen>` spec, then the braced
// contents, builds the material list in a group, and packs it.
func (e *Engine) makeBox(kind boxKind) *boxNode {
	mode, target := packNatural, 0
	switch {
	case e.scanKeyword("to"):
		mode, target = packTo, e.scanDimen()
	case e.scanKeyword("spread"):
		mode, target = packSpread, e.scanDimen()
	}
	e.skipOptSpace()
	t, ok := e.getXToken()
	if !ok {
		return &boxNode{kind: kind} // malformed: empty box
	}
	rt := t
	if c, isChar := e.implicitChar(t); isChar {
		rt = c // accept \bgroup as the box's opening brace
	}
	if !(rt.cat == catBegin && !rt.cs_) {
		e.back(t)
		return &boxNode{kind: kind} // malformed: empty box
	}
	e.beginGroupKind(boxGroup)
	if kind == vbox {
		// A \vbox is INTERNAL VERTICAL mode: its text is a paragraph, broken to
		// \hsize, and the resulting LINES are what the box stacks.
		list := e.buildVBoxList()
		e.endGroup()
		return vpackSP(list, mode, target)
	}
	list := e.buildBoxList()
	e.endGroup()
	return hpackSP(list, mode, target)
}

// buildVBoxList builds a \vbox's vertical list, up to the box's matching '}'
// (left for the caller's endGroup, as buildBoxList does).
//
// It runs the material in INTERNAL VERTICAL mode: text starts a paragraph, the
// paragraph is broken to \hsize, and its lines are appended to the box. That is
// what TeX does, and it is what the engine does for the page already — the
// vertical list, the paragraph list and the mode flag are simply swapped out so
// the same machinery fills this box instead of the page.
//
// Treating a \vbox as restricted horizontal mode, as the hbox path does, dropped
// its text: \vbox{\hbox{X}} rendered because X was already boxed, while \vbox{X}
// stacked the letters as if each were a line and painted none of them. Every
// \vbox{ text } in the fleet lost its text that way — including the body of a
// beamer frame, which the class builds as \vbox\bgroup … \egroup and then
// contributes with \box.
func (e *Engine) buildVBoxList() []node {
	savedMvl, savedPar, savedIn, savedPD := e.mvl, e.parList, e.inPar, e.prevDepth
	e.mvl, e.parList, e.inPar, e.prevDepth = nil, nil, false, ignoreDepth
	// ⛔ e.mvl IS THE VBOX'S LIST WHILE THIS RUNS, not the page's — the swap above
	// is what makes the page machinery fill this box. So "the current list is
	// e.mvl" does NOT mean "outer vertical mode", and anything that must tell the
	// two apart counts this instead (takeLastBox, lastbox.go: TeX refuses to
	// reach onto the current page, and a \vbox is not the page).
	e.internalVertical++
	// A \vbox inside an \hbox is vertical mode again, and a \par in it ends its own
	// paragraph.
	savedRestricted := e.restrictedH
	e.restrictedH = false
	// The \hbox around it is not the current list either: \lastskip, \lastpenalty
	// and \unskip inside this box read this box's own list.
	savedBoxLists := e.boxLists
	e.boxLists = nil
	defer func() {
		e.internalVertical--
		e.restrictedH, e.boxLists = savedRestricted, savedBoxLists
	}()

	depth := 0
	for e.err == nil {
		t, ok := e.getXToken()
		if !ok {
			break
		}
		if c, isChar := e.implicitChar(t); isChar {
			t = c // \egroup closes the box, \bgroup opens a nested group
		}
		if !t.cs_ && t.cat == catEnd && depth == 0 {
			break // the box's own closing brace
		}
		if !t.cs_ {
			switch t.cat {
			case catBegin:
				depth++
			case catEnd:
				depth--
			}
		}
		if !e.stepToken(t) {
			break
		}
	}
	e.endParagraph() // break the last paragraph into the box

	list := e.mvl
	e.mvl, e.parList, e.inPar, e.prevDepth = savedMvl, savedPar, savedIn, savedPD
	return list
}

// makeVtop builds a \vtop: the same contents as a \vbox, but the reference point
// is at the top, so the box height is the height of its first box/rule and the
// depth is everything below (TeX §1087).
func (e *Engine) makeVtop() *boxNode {
	b := e.makeBox(vbox)
	total := b.height + b.depth
	firstH := 0
	for _, n := range b.list {
		switch c := n.(type) {
		case *boxNode:
			firstH = c.height
		case ruleNode:
			if !c.heightRun {
				firstH = c.height
			}
		default:
			continue // skip leading glue/kern
		}
		break
	}
	b.height = firstH
	b.depth = total - firstH
	return b
}

// buildBoxList builds a material list until the box's matching '}' (consumed),
// turning node-producing primitives into nodes and executing everything else via
// the shared execCS dispatch. Nested { … } groups are handled with a depth count
// so an inner '}' does not end the box (its own group is begun/ended locally).
func (e *Engine) buildBoxList() []node {
	// Inside a box we are in restricted horizontal mode: keep inPar set so a
	// character-emitting command (an accent, \char, …) appends to the current
	// list rather than opening a fresh paragraph with a \parindent box.
	//
	// ⛔ inPar stays true, but parList is still the ENCLOSING paragraph's list, so
	// restrictedH is what tells \par apart: in an \hbox it does nothing (tex.web
	// :21178-21185, end_graf acts only "if mode=hmode", and a box's mode is
	// -hmode). Without it, \hbox{\par} broke the enclosing paragraph into lines
	// there and then — beamer's \color@endgroup is \endgraf\endgroup, so the two
	// half-width colour boxes of a split headline were set on two lines
	// (go-tex/engine#926).
	savedInPar, savedRestricted := e.inPar, e.restrictedH
	e.inPar, e.restrictedH = true, true
	var list []node
	// The box's list is local, so \lastskip would otherwise read the list of
	// whatever encloses the box — the wrong one, and silently. Publish it while it
	// is being built; see Engine.lastSkip.
	e.boxLists = append(e.boxLists, &list)
	defer func() {
		e.inPar, e.restrictedH = savedInPar, savedRestricted
		e.boxLists = e.boxLists[:len(e.boxLists)-1]
	}()
	depth := 0
	for e.err == nil {
		t, ok := e.getXToken()
		if !ok {
			return list
		}
		if t.cs_ && t.cs == endTemplateCS && e.align != nil {
			return list // the v part of an \halign entry is over (liveCell)
		}
		if c, isChar := e.implicitChar(t); isChar {
			t = c // \egroup closes the box, \bgroup opens a nested group
		}
		if !t.cs_ {
			switch t.cat {
			case catEnd:
				if k, open := e.curGroupKind(); open && k == semiSimpleGroup {
					// A \begingroup inside the box is still open, so this brace is not
					// the box's closer. Report it and close the group anyway — see
					// closeBrace for why the engine does not yet delete the brace the
					// way TeX does.
					e.groupError("Extra }, or forgotten \\endgroup.")
				}
				if depth == 0 {
					return list // the box's own closing brace (caller ends its group)
				}
				depth--
				e.endGroup()
			case catBegin:
				depth++
				e.beginGroup()
			case catLetter, catOther, catParam:
				// catParam here is a stray literal '#' (a ## reduced by scanBody that
				// was not consumed as a parameter char by a nested \def); typeset it.
				if e.curFont != nil {
					list = e.appendChar(list, t.ch)
				}
			case catSpace:
				if e.curFont != nil {
					list = append(list, glueNode{spec: e.spaceGlueForFactor(e.curFont)})
				}
			case catMath:
				// The line the `$` opened on, read BEFORE scanning past the
				// formula: a display spanning several lines belongs to the one
				// the author would go looking for it at, not to its last.
				// ⚠ A PROBE NEVER FIRED HERE. Both `$…$` and `\[…\]` reach the
				// maths layer through doMath / doDelimitedMath, which the
				// primitive dispatch calls; this branch was not on either path
				// in any document measured. It is stamped through the same
				// helper as those two rather than with its own copy, so if some
				// input does reach it the formula is stamped the same way — but
				// nothing here is exercised, and a second implementation of the
				// contract would be a second thing to get wrong. See
				// stampSrcRange in math.go for what #750 got wrong by stamping
				// only this one.
				open := e.srcMark()
				src, display := e.scanMathSource()
				list = append(list, e.stampSrcRange(e.makeMath(src, display), open))
			}
			continue
		}
		if n, isNode := e.boxNodeFor(t); isNode {
			if n != nil {
				list = append(list, n)
			}
			continue
		}
		// A command executed here (e.g. an accent like \'e) emits horizontal
		// material by appending to e.parList. Capture anything it added so the
		// glyph joins this box's list instead of leaking to the outer paragraph.
		mark := len(e.parList)
		if !e.execCS(t) {
			return list
		}
		if len(e.parList) > mark {
			list = append(list, e.parList[mark:]...)
			e.parList = e.parList[:mark]
		}
	}
	return list
}

// boxNodeFor turns a node-producing primitive token into a node. The second
// result is false when the token is not such a primitive (caller executes it).
func (e *Engine) boxNodeFor(t tok) (node, bool) {
	m := e.eq[t.cs]
	if m == nil || m.kind != mPrim {
		return nil, false
	}
	switch m.name {
	case "kern":
		return kernNode{width: e.scanDimen()}, true
	case "hskip", "vskip":
		return glueNode{spec: e.scanGlue()}, true
	case "hspace", "vspace":
		// A glue, as in the primitives themselves: the reference reads this argument
		// into a SKIP register (\@hspace, ltspace.dtx:1413). THIS path is the one
		// inside a box — \hbox to\hsize{a\hspace{\fill}b} and \parbox{...} go through
		// it — so leaving it on readBraceDimen would have kept the defect for every
		// \hspace{\fill} in a box while the one in a paragraph was fixed, which is
		// worse than either: the same source would stretch or not by its surroundings.
		e.scanOptStar()
		return glueNode{spec: e.readBraceGlue()}, true
	case "hrulefill":
		return glueNode{spec: fillGlue(), leader: leaderRule}, true
	case "dotfill":
		return glueNode{spec: fillGlue(), leader: leaderDots}, true
	case "hfil", "vfil":
		return glueNode{spec: glueSpec{stretch: unity, stretchOrder: 1}}, true
	case "hfill", "vfill":
		return glueNode{spec: glueSpec{stretch: unity, stretchOrder: 2}}, true
	case "hss", "vss":
		return glueNode{spec: glueSpec{stretch: unity, stretchOrder: 1, shrink: unity, shrinkOrder: 1}}, true
	case "hrule":
		return e.scanRule(true), true
	case "vrule":
		return e.scanRule(false), true
	case "rule":
		return e.doRuleNode(), true
	case "underline":
		return e.makeDeco('u'), true
	case "sout":
		return e.makeDeco('s'), true
	case "textoverline":
		return e.makeDeco('o'), true
	case "phantom":
		return e.makePhantom(phantomFull), true
	case "hphantom":
		return e.makePhantom(phantomH), true
	case "vphantom":
		return e.makePhantom(phantomV), true
	case "smash":
		return e.makeSmash(), true
	case "scalebox":
		return e.doScalebox(), true
	case "reflectbox":
		return e.doReflectbox(), true
	case "resizebox":
		return e.doResizebox(), true
	case "rotatebox":
		return e.doRotatebox(), true
	case "penalty":
		return penaltyNode{penalty: e.scanInt()}, true
	case "char":
		n := e.scanInt()
		if c, ok := e.charNodeFor(rune(n)); ok {
			return c, true
		}
		return nil, true
	case " ":
		// Control space inside a box, and NOT space-factor adjusted: tex.web
		// §20054 sends hmode+ex_space to append_normal_space, which takes the
		// font's glue as it stands — app_space, where the factor is applied, is not
		// on that path. "e.g.\ x" and "Fig.\ 3" are how a document asks for an
		// ordinary space after a period, and ~ expands to \penalty10000\ so a tie
		// inherits the same rule.
		//
		// ⛔ This was briefly changed along with the two interword sites when the
		// space factor arrived, and the test for it caught the mistake: "x.\ x"
		// came out the same width as "x. x" when it must be one extra_space
		// narrower.
		if e.curFont != nil {
			return glueNode{spec: e.spaceGlueOf(e.curFont)}, true
		}
		return nil, true
	case "hbox":
		return e.makeBox(hbox), true
	case "vbox":
		return e.makeBox(vbox), true
	case "vtop":
		return e.makeVtop(), true
	case "box":
		i := e.scanInt()
		b := e.getBox(i)
		e.setBox(i, nil)
		return boxOrNil(b)
	case "copy":
		return boxOrNil(cloneBox(e.getBox(e.scanInt())))
	case "raise":
		d := e.scanDimen()
		return boxOrNil(e.scanShiftedBox(-d))
	case "lower":
		d := e.scanDimen()
		return boxOrNil(e.scanShiftedBox(d))
	case "makebox":
		return boxOrNil(e.doMakebox())
	case "raisebox":
		return boxOrNil(e.doRaisebox())
	case "usebox":
		return boxOrNil(e.doUsebox())
	}
	return nil, false
}

// boxOrNil returns (box, true) as a node-producer result, using an untyped nil
// node when the box is void so buildBoxList appends nothing.
func boxOrNil(b *boxNode) (node, bool) {
	if b == nil {
		return nil, true
	}
	return b, true
}

// scanShiftedBox reads a box and applies a shift amount (positive = down).
func (e *Engine) scanShiftedBox(shift int) *boxNode {
	b := e.scanBox()
	if b != nil {
		b.shift = shift
	}
	return b
}

// scanRule reads an \hrule/\vrule with any number of width/height/depth keywords,
// each overriding the corresponding default (TeX §463). Unspecified dimensions in
// the rule's running direction stay "running" (they follow the enclosing box).
//
// A rule is painted in the current colour, as a glyph is: the driver's colour
// special is in force when the rule is shipped (color.sty sets it with
// \special, and a rule is filled with whatever fill colour the page has). beamer's
// background canvas is exactly \color{bg}\vrule width\paperwidth
// height\paperheight; painted black, every beamer page was a black page.
func (e *Engine) scanRule(horizontal bool) ruleNode {
	r := ruleNode{color: e.curColor}
	if horizontal { // \hrule: default height 0.4pt, depth 0, running width
		r.height, r.widthRun = defaultRule, true
	} else { // \vrule: default width 0.4pt, running height & depth
		r.width, r.heightRun, r.depthRun = defaultRule, true, true
	}
	for {
		switch {
		case e.scanKeyword("width"):
			r.width, r.widthRun = e.scanDimen(), false
		case e.scanKeyword("height"):
			r.height, r.heightRun = e.scanDimen(), false
		case e.scanKeyword("depth"):
			r.depth, r.depthRun = e.scanDimen(), false
		default:
			return r
		}
	}
}

// ── box registers & dimensions ───────────────────────────────────────────────

func (e *Engine) getBox(i int) *boxNode {
	if i < 0 || i >= len(e.box) {
		e.noteBadRegisterIndex(i, `\box`)
		return nil
	}
	return e.box[i]
}

// setBoxScoped is \setbox: an ordinary assignment, so a group restores the
// register when it closes. Measured against a real TeX — \setbox0 inside { }
// leaves box 0 as it was outside. tikz relies on it: a node voids \tikz@figbox
// inside the group that collects its text, and every node already accumulated
// there has to survive that.
func (e *Engine) setBoxScoped(i int, b *boxNode, global bool) {
	grown, ok := growPool(e.box, i)
	if !ok {
		e.noteBadRegisterIndex(i, `\box`)
		return
	}
	e.box = grown
	if global {
		e.forgetSaved(10, i, "")
	} else if len(e.groups) > 0 {
		e.save = append(e.save, saveItem{kind: 10, idx: i, oldbox: e.box[i]})
	}
	e.box[i] = b
}

// setBox is the unscoped assignment, used where TeX itself does not restore: a
// register read with \box or \unhbox is voided for good, not until the end of
// the group that read it. Measured the same way.
func (e *Engine) setBox(i int, b *boxNode) {
	grown, ok := growPool(e.box, i)
	if !ok {
		e.noteBadRegisterIndex(i, `\box`)
		return
	}
	e.box = grown
	e.forgetSaved(10, i, "")
	e.box[i] = b
}

// boxRegIndex reads a box-register reference: either a \newbox/\newsavebox-defined
// control sequence (mBoxRef, e.g. amsart's \abstractbox) or a bare register number
// (\setbox0). Without it \setbox\abstractbox would misparse and leak the '=' that
// follows the register.
func (e *Engine) boxRegIndex() int {
	e.skipOptSpace()
	if t, ok := e.getXToken(); ok {
		if t.cs_ {
			if m := e.eq[t.cs]; m != nil && m.kind == mBoxRef {
				return m.code
			}
		}
		e.back(t)
	}
	return e.scanInt()
}

// doSetbox handles \setbox<n>=<box>.
func (e *Engine) doSetbox(global bool) {
	i := e.boxRegIndex()
	e.scanEquals()
	e.setBoxScoped(i, e.scanBox(), global)
}

// boxDimAssign handles \wd/\ht/\dp <n>=<dimen>, overriding a box's dimension.
func (e *Engine) boxDimAssign(which byte) {
	i := e.scanInt()
	e.scanEquals()
	v := e.scanDimen()
	b := e.getBox(i)
	if b == nil {
		return
	}
	switch which {
	case 'w':
		b.width = v
	case 'h':
		b.height = v
	case 'd':
		b.depth = v
	}
}

// boxDim reads a box's dimension for \the (0 for a void register).
func (e *Engine) boxDim(which byte) int {
	b := e.getBox(e.scanInt())
	if b == nil {
		return 0
	}
	switch which {
	case 'w':
		return b.width
	case 'h':
		return b.height
	default:
		return b.depth
	}
}
