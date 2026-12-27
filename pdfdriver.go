// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/go-pdfkit/pdfkit"
)

// This file is the PDF driver: it renders the paginated box tree to a real PDF
// via go-pdfkit, which embeds the font as a subset and draws glyphs as text (so
// the output is selectable/copy-pasteable). It is the counterpart of the SVG
// driver over the same sp box tree — the output format TeX exists to produce.
// PDF space is points with the origin at the lower-left and y increasing upward,
// so engine y (down from the top) maps to pageH − y. Math (a go-tex/math SVG) is
// translated to PDF vector paths by drawMathSVG (see mathpdf.go), so it appears
// in the PDF, not only the SVG driver.

// RenderPDF writes the main vertical list, split into \vsize pages, as a PDF to w.
// Each page is (content width + 2·margin) × (content height + 2·margin) points.
// A current OpenType font (with embeddable bytes) is required to draw text.
func (e *Engine) RenderPDF(w io.Writer, margin float64) error {
	ef, ok := e.renderFont().(embeddableFont)
	if !ok {
		return fmt.Errorf("texengine: RenderPDF needs an embeddable font (set via \\font)")
	}
	face, err := pdfkit.LoadFont(ef.fontBytes())
	if err != nil {
		return fmt.Errorf("texengine: PDF font load: %w", err)
	}
	size := float64(ef.sizePt())
	// One embedded subset per font PROGRAM, shared by every page and every size.
	// A glyph names the face it was measured with (charNode.face), and the driver
	// embeds that face on first sight; the render font is seeded here so a document
	// that never switches produces exactly the PDF it produced before.
	loaded := map[any]*pdfkit.Font{programOf(ef): face}
	// \hypersetup{pdftitle=…,pdfauthor=…,pdfsubject=…,pdfkeywords=…} populates the
	// PDF information dictionary, so a viewer's title bar and document properties —
	// and reference managers — read the paper's real metadata rather than nothing
	// (see hyperstyle.go). go-pdfkit encodes a non-ASCII value as a UTF-16BE text
	// string, so an accented title is correct.
	title, author := e.pdfTitle, e.pdfAuthor
	if e.pdfUseTitle {
		// pdfusetitle: fall back to \title/\author, cleaned of markup (pdfstring.go).
		if title == "" {
			title = e.macroPlainText("@title")
		}
		if author == "" {
			author = e.macroPlainText("@author")
		}
	}
	doc := pdfkit.New(pdfkit.Options{
		Title:    title,
		Author:   author,
		Subject:  e.pdfSubject,
		Keywords: e.pdfKeywords,
	})
	vmargin := e.renderVMargin(margin)
	paperW, paperH, _ := e.paperSizePt()
	for _, page := range e.Pages() {
		pw := spToPt(page.width) + 2*margin
		ph := spToPt(page.height+page.depth) + 2*vmargin
		if paperW > 0 && paperH > 0 {
			pw, ph = paperW, paperH
		}
		// A PDF unit is a BIG point, 1/72in; a TeX point is 1/72.27in, and every
		// coordinate this driver computes is in TeX points (spToPt). Handing them
		// over unconverted made the whole page 0.375% too large — a plain article
		// came out 614.295 x 794.97 where the reference writes 612 x 792, which is
		// 8.5in and 11in read as big points. The page is stated in big points and
		// the content matrix carries the conversion, so every coordinate downstream
		// stays in the units the layout computed.
		p := doc.AddPage(pdfkit.NewPageSize(pw*bigPointsPerTeXPoint, ph*bigPointsPerTeXPoint))
		p.Transform(bigPointsPerTeXPoint, 0, 0, bigPointsPerTeXPoint, 0, 0)
		if page.pageRotate != 0 {
			// pdflscape's \pdfpageattr{/Rotate 90}. pdfkit has no page /Rotate yet
			// (go-pdfkit/pdfkit, filed with this change); the setter is taken when
			// it exists so the engine needs no change then.
			if r, ok := any(p).(interface{ SetRotate(int) }); ok {
				r.SetRotate(page.pageRotate)
			}
		}
		p.SetFont(face, size)
		d := &pdfDraw{p: p, face: face, base: face, size: size, cur: size, pageH: ph, loaded: loaded}
		if e.hasPageColor { // \pagecolor: fill the whole page behind the content
			d.setColor(e.pageColor)
			d.rect(0, 0, pw, ph)
			d.setColor(0)
		}
		for _, o := range page.overlays { // eso-pic, behind the body (shippic.go)
			if !o.fg {
				d.box(o.box, 0, ph)
			}
		}
		d.box(page, margin+spToPt(page.pageShift), vmargin+spToPt(page.height))
		for _, o := range page.overlays { // eso-pic, over the body
			if o.fg {
				d.box(o.box, 0, ph)
			}
		}
		d.drawSpecials()
	}
	// Section headings become the PDF's outline (the viewer's bookmark sidebar):
	// every \@tocentry of kind "toc" (a sectioning entry, not a caption) is an item
	// at its level, jumping to the page its anchor fell on. AddOutlineItem ignores an
	// out-of-range page.
	for _, te := range e.tocEntries {
		if te.kind != "toc" {
			continue
		}
		if pg := e.pageOfIndex(te.marker); pg >= 1 {
			// plainTitle has markup and accents resolved, so a heading like
			// \section{R\'esum\'e} reads "Résumé" in the sidebar, not "R\'esum\'e".
			doc.AddOutlineItem(te.bookmarkTitle(), te.level, pg-1)
		}
	}
	err = doc.Write(w)
	if err != nil && len(e.Pages()) == 0 {
		// An error raised while looking for pages is why there are none.
		if aerr := e.assemblyErr(); aerr != nil {
			return aerr
		}
		return ErrNoPages
	}
	return err
}

// ErrNoPages reports a document that typeset nothing. pdfTeX says "No pages of
// output" for one and writes no PDF; it is not a failed compilation.
var ErrNoPages = errors.New("engine: no pages of output")

// pdfDraw carries the drawing state for one page.
type pdfDraw struct {
	p    *pdfkit.Page
	face *pdfkit.Font // the face currently selected in the content stream
	base *pdfkit.Font // the render font, used by a glyph that names none
	// loaded is the document's embedded faces, keyed by font program and SHARED
	// across pages: loading the same bytes twice embeds the same family twice.
	loaded   map[any]*pdfkit.Font
	size     float64 // base (\normalsize) size
	cur      float64 // font size currently selected in the content stream
	curColor uint32  // fill colour currently selected (0xRRGGBB; 0 = black)
	pageH    float64
	specials []string   // driver literals collected in paint order (see special)
	ctm      pictureCTM // the transformation those literals have in force
	// specialGroups is how many <g> the collected literals leave open: a stream
	// is painted early only when it is closed (paintClosedSpecials).
	specialGroups int
}

// setSize switches the PDF text size when a glyph's size differs from what's
// currently selected (same embedded face, different Tf size).
func (d *pdfDraw) setSize(sz float64) {
	if sz <= 0 {
		sz = d.size
	}
	if sz != d.cur {
		d.p.SetFont(d.face, sz)
		d.cur = sz
	}
}

// setGlyphFont selects the face and size one glyph must be drawn in, embedding
// that face on first sight. A face the driver cannot embed (a mock, nullFont)
// leaves the current one in place rather than dropping the glyph: the box tree
// already measured it, so it has a position on the page either way.
func (d *pdfDraw) setGlyphFont(c charNode) {
	want, sz := d.base, float64(c.size)
	if c.face != nil {
		if f, ok := d.embed(c.face); ok {
			want, sz = f, float64(c.face.sizePt())
		}
	}
	if sz <= 0 {
		sz = d.size
	}
	if want != d.face || sz != d.cur {
		d.face, d.cur = want, sz
		d.p.SetFont(want, sz)
	}
}

// embed returns the embedded PDF font for a face, loading it once per program.
func (d *pdfDraw) embed(f fontFace) (*pdfkit.Font, bool) {
	key := programOf(f)
	if got, ok := d.loaded[key]; ok {
		return got, got != nil
	}
	ef, ok := f.(embeddableFont)
	if !ok {
		d.loaded[key] = nil // remembered as unembeddable, so it is tried once
		return nil, false
	}
	pf, err := pdfkit.LoadFont(ef.fontBytes())
	if err != nil {
		d.loaded[key] = nil
		return nil, false
	}
	d.loaded[key] = pf
	return pf, true
}

// setColor switches the PDF fill colour (used by both text and rectangles) when it
// differs from what's selected. Colour 0 means black.
func (d *pdfDraw) setColor(c uint32) {
	if c == d.curColor {
		return
	}
	d.curColor = c
	d.p.SetFillColor(pdfkit.RGB8(uint8(c>>16), uint8(c>>8), uint8(c)))
}

// bigPointsPerTeXPoint converts a TeX point (1/72.27in, what the layout computes
// in) to a PDF big point (1/72in, what a PDF is measured in).
const bigPointsPerTeXPoint = 72.0 / 72.27

// y flips an engine (top-down) y coordinate into PDF (bottom-up) space.
func (d *pdfDraw) y(engineY float64) float64 { return d.pageH - engineY }

// ligatureText maps an f-ligature codepoint to its component ASCII letters. The
// paragraph builder folds "fi"→U+FB01 etc. for shaping; drawing the ligature glyph
// through TextShaped with those component letters as the source makes the PDF's
// /ToUnicode CMap map the glyph back to plain ASCII, so a copy or full-text search
// of a ligated word ("first") recovers "first", not the raw ligature codepoint.
var ligatureText = map[rune]string{
	'ﬀ': "ff", 'ﬁ': "fi", 'ﬂ': "fl", 'ﬃ': "ffi", 'ﬄ': "ffl",
}

// drawChar draws one character at (x, y) in PDF space. An f-ligature is drawn via
// TextShaped from its component letters (so the ligature glyph is produced by the
// font's liga feature while the text layer stays ASCII); any other character goes
// through the plain cmap Text path.
func (d *pdfDraw) drawChar(x, y float64, ch rune) {
	if s, ok := ligatureText[ch]; ok {
		if err := d.p.TextShaped(x, y, s, "liga"); err == nil {
			return
		}
	}
	d.p.Text(x, y, string(ch))
}

// inPicture runs one drawing operation through the transformation the open
// picture scopes impose. Outside a picture there is none and the mark is drawn
// straight, exactly as before.
//
// ⛔ It wraps a LEAF, never a container. A box, a frame or a transform node
// recurses into this walk, and every mark inside it is wrapped on its own way
// past — wrapping the container as well would apply the picture's map twice to
// everything under it.
func (d *pdfDraw) inPicture(draw func()) {
	if !d.ctm.active() {
		draw()
		return
	}
	m := pdfMap(d.ctm.cur(), d.pageH)
	d.p.Save()
	d.p.Transform(m.a, m.b, m.c, m.d, m.e, m.f)
	draw()
	d.p.Restore()
}

// drawCharMapped draws a character at the engine position (x, baseline), through
// the transformation the open picture scopes impose.
func (d *pdfDraw) drawCharMapped(x, baseline float64, ch rune) {
	d.inPicture(func() { d.drawChar(x, d.y(baseline), ch) })
}

// box paints a box with left edge x and the given baseline (engine coordinates).
func (d *pdfDraw) box(b *boxNode, x, baseline float64) {
	if b.kind == hbox {
		d.hlist(b, x, baseline)
	} else {
		d.vlist(b, x, baseline-spToPt(b.height))
	}
}

// hlist lays an hbox's material along the baseline.
func (d *pdfDraw) hlist(b *boxNode, x, baseline float64) {
	cx := x
	var lastFace fontFace // the face the leader's dot is set in: the text's, as \leaders sees it
	for _, n := range b.list {
		switch c := n.(type) {
		case kernNode:
			cx += spToPt(c.width)
		case glueNode:
			w := spToPt(b.setWidth(c.spec))
			dotW := 0.0
			if lastFace != nil {
				dw, _, _ := lastFace.charDimsSP('.')
				dotW = spToPt(dw)
			}
			switch t := c.tile.(type) {
			case ruleNode:
				d.setColor(t.color)
				h, dp := spToPt(ruleHeight(t, b)), spToPt(ruleDepth(t, b))
				d.inPicture(func() { d.rect(cx, baseline-h, w, h+dp) })
			case *boxNode:
				for _, o := range leaderTileOrigins(c.lmode, x, cx, w, spToPt(t.width)) {
					d.box(t, o, baseline+spToPt(t.shift))
				}
			}
			d.leader(c.leader, x, cx, baseline, w, spToPt(c.cell), dotW)
			cx += w
		case charNode:
			lastFace = c.face
			if !c.covered { // covered: it holds its place and draws nothing
				d.paintClosedSpecials()
				d.setGlyphFont(c)
				d.setColor(c.color)
				d.drawCharMapped(cx, baseline, c.ch)
			}
			cx += spToPt(c.width)
		case ruleNode:
			d.paintClosedSpecials()
			d.setColor(c.color)
			h := spToPt(ruleHeight(c, b))
			dp := spToPt(ruleDepth(c, b))
			w := spToPt(c.width)
			d.inPicture(func() { d.rect(cx, baseline-h, w, h+dp) })
			cx += w
		case *boxNode:
			d.box(c, cx, baseline+spToPt(c.shift))
			cx += spToPt(c.width)
		case frameNode:
			d.frame(c, cx, baseline)
			cx += spToPt(c.width())
		case linkNode:
			d.link(c, cx, baseline)
			cx += spToPt(c.width())
		case internalLinkNode:
			d.internalLink(c, cx, baseline)
			cx += spToPt(c.width())
		case decoNode:
			d.deco(c, cx, baseline)
			cx += spToPt(c.width())
		case transformNode:
			d.transform(c, cx, baseline)
			cx += spToPt(c.width())
		case mathNode:
			// A FORMULA is a mark like any other: pgfplots writes every tick label
			// through \pgfutilensuremath, so an axis's numbers are maths, and left
			// unmapped they all landed on the picture's origin in one smudge while
			// the plain-text nodes beside them were right (#337).
			d.inPicture(func() {
				drawMathSVG(d.p, c.svg, cx, d.y(baseline-spToPt(c.height)))
				d.mathText(c, cx, baseline)
			})
			cx += spToPt(c.width)
		case imageNode:
			// The image's lower-left corner sits on the baseline; PDF user space is
			// y-up, so the rect origin is (cx, pageH-baseline) with height upward.
			r := pdfkit.Rect{X: cx, Y: d.y(baseline), Width: spToPt(c.width), Height: spToPt(c.height)}
			d.inPicture(func() { d.drawImage(c, r) })
			cx += spToPt(c.width)
		case specialNode:
			d.special(c, cx, baseline)
		}
	}
}

// special records a driver literal with the reference point it reached, in the
// order the page paints it. The literals are drawn together once the page's box
// tree has been walked (see drawSpecials): a pgf picture's operators arrive as
// many specials that open and close shared graphics scopes, so they are
// interpreted as one stream, not one by one.
func (d *pdfDraw) special(s specialNode, x, baseline float64) {
	lit, ok := specialLiteral(s.text, x, baseline)
	if !ok {
		return
	}
	// Finish the literal here rather than over the whole page: the scopes it
	// opens have to be known now, since a character drawn after it is drawn
	// through them (see pdfpicture.go).
	lit = d.ctm.org.next(lit)
	lit = d.ctm.feed(lit)
	d.specialGroups += strings.Count(lit, "<g") - strings.Count(lit, "</g>")
	d.specials = append(d.specials, lit)
}

// paintClosedSpecials paints the literals collected so far BEFORE a glyph or a
// rule that follows them, when they form a closed stream: no picture scope open
// (the transformation is the identity) and every <g> they opened closed again.
// A special is painted where TeX meets it, so a mark set after a drawing is drawn
// over it. Collected to the end of the page, every drawing covered the text set
// after it: beamer's ball item draws its sphere and then sets the item number on
// it, and the numbers were painted first and hidden (go-tex/engine#884). An open
// stream, a pgf scope still running across several specials, waits as before.
func (d *pdfDraw) paintClosedSpecials() {
	if len(d.specials) == 0 || d.ctm.active() || d.specialGroups != 0 {
		return
	}
	d.drawSpecials()
}

// drawSpecials interprets the page's collected driver literals as vector marks.
// It runs after the text and boxes so a picture's paths sit over the page, and
// resets the tracked fill colour afterwards, since drawing selects its own.
func (d *pdfDraw) drawSpecials() {
	if len(d.specials) == 0 {
		return
	}
	drawSVGStream(d.p, strings.Join(d.specials, ""), d.pageH)
	d.specials = nil
	d.specialGroups = 0
	d.curColor = 0
	d.p.SetFillColor(pdfkit.RGB8(0, 0, 0))
}

// frame draws a framed box: four filled rules of thickness fr.rule border the
// content, which is then painted on the same baseline, inset by rule+sep from the
// left edge. x is the frame's left edge; baseline is the content baseline.
func (d *pdfDraw) frame(fr frameNode, x, baseline float64) {
	w := spToPt(fr.width())
	top := baseline - spToPt(fr.height())
	total := spToPt(fr.height() + fr.depth())
	if fr.bg != 0 { // \colorbox/\fcolorbox background
		d.setColor(fr.bg)
		d.rect(x, top, w, total)
	}
	if fr.rule > 0 { // border (black for \fbox, coloured for \fcolorbox)
		d.setColor(fr.ruleColor)
		ru := spToPt(fr.rule)
		d.rect(x, top, w, ru)          // top edge
		d.rect(x, top+total-ru, w, ru) // bottom edge
		d.rect(x, top, ru, total)      // left edge
		d.rect(x+w-ru, top, ru, total) // right edge
	}
	d.box(fr.inner, x+spToPt(fr.rule+fr.sep), baseline)
}

// link paints a hyperlink's inner box and adds a clickable /Link annotation over
// it, so \href/\url is navigable in the PDF just as the SVG driver's <a href> makes
// it in SVG (see paintLinkSP). The annotation rectangle is the inner box —
// engine-top-down (x, baseline-height) .. (x+width, baseline+depth) — flipped into
// PDF's y-up default user space, which is where an annotation /Rect lives.
func (d *pdfDraw) link(ln linkNode, x, baseline float64) {
	d.box(ln.inner, x, baseline)
	if ln.url == "" {
		return
	}
	// ⚠ An annotation rectangle is in PAGE space and the content matrix does NOT
	// apply to it, so this one carries the TeX-point-to-big-point conversion itself.
	// Without it a link's clickable area would sit 0.375% off the words it covers,
	// which is a couple of points down a full page.
	k := bigPointsPerTeXPoint
	d.p.AddLink(pdfkit.Rect{
		X:      x * k,
		Y:      d.y(baseline+spToPt(ln.inner.depth)) * k,
		Width:  spToPt(ln.inner.width) * k,
		Height: spToPt(ln.inner.height+ln.inner.depth) * k,
	}, ln.url)
}

// deco draws a text decoration: the inner box on the baseline, then a rule of
// thickness decoRule at the decoration's y position, in its colour.
func (d *pdfDraw) deco(dn decoNode, x, baseline float64) {
	d.box(dn.inner, x, baseline)
	d.setColor(dn.color)
	d.rect(x, baseline+spToPt(dn.decoRuleTop()), spToPt(dn.width()), spToPt(decoRule))
	d.setColor(0)
}

// transform draws a graphicx box transformation (\scalebox/\reflectbox/
// \resizebox/\rotatebox) using go-pdfkit's CTM: it saves the graphics state,
// concatenates the affine map about the content reference point, paints the inner
// box, then restores. go-pdfkit exposes a full matrix API (Save/Restore/Transform
// — verified with `go doc github.com/go-pdfkit/pdfkit.Page`), so the PDF driver
// realises these transforms just as faithfully as the SVG driver; unlike the
// \href link-annotation limitation, there is no shortfall here.
//
// The reference point sits at engine (x+refDX, baseline); in PDF (y-up) space
// that is Pref = (prefX, pageH-baseline). The concatenated matrix is
// translate(Pref)·L·translate(-Pref) with L the math-space linear map — which,
// because PDF and the math frame are both y-up, uses the coefficients unchanged.
// pdfkit's Transform(a,b,c,d,e,f) maps (x,y) to (a*x+c*y+e, b*x+d*y+f). The saved
// state also restores the fill colour and font size, so the tracked cur/curColor
// fields are rewound to match, keeping later state changes correct.
func (d *pdfDraw) transform(tn transformNode, x, baseline float64) {
	savedColor, savedSize := d.curColor, d.cur
	d.p.Save()
	prefX := x + spToPt(tn.refDX)
	prefY := d.y(baseline)
	e := prefX - (tn.a*prefX + tn.c*prefY)
	fY := prefY - (tn.b*prefX + tn.d*prefY)
	d.p.Transform(tn.a, tn.b, tn.c, tn.d, e, fY)
	d.box(tn.inner, prefX, baseline)
	d.p.Restore()
	d.curColor, d.cur = savedColor, savedSize
}

// drawImage embeds an image XObject: PNG/JPEG go in verbatim, an SVG is drawn as
// vector paths (drawSVGImage, see svgimage.go), anything else is decoded and
// re-encoded by go-pdfkit. drawSVGImage changes the page fill colour as it selects
// per-shape fills, so afterwards the tracked colour is re-selected to keep later
// text/rule colours correct.
func (d *pdfDraw) drawImage(n imageNode, r pdfkit.Rect) {
	switch n.format {
	case imgPNG:
		_ = d.p.DrawPNG(n.data, r)
	case imgJPEG:
		_ = d.p.DrawJPEG(n.data, r)
	case imgPDF:
		// loadImage already had pdfkit accept the page; an error here (the
		// document's own import bounds are narrower than the default) leaves the
		// reserved box empty rather than losing the document.
		if f, err := d.p.Document().ImportPDFPage(n.data, n.page); err == nil {
			_ = d.p.DrawForm(f, r)
		}
	case imgSVG:
		drawSVGImage(d.p, n.data, r)
		d.p.SetFillColor(pdfkit.RGB8(uint8(d.curColor>>16), uint8(d.curColor>>8), uint8(d.curColor)))
	}
}

// vlist stacks a vbox's material from the top edge.
func (d *pdfDraw) vlist(b *boxNode, x, top float64) {
	cy := top
	for _, n := range b.list {
		switch c := n.(type) {
		case kernNode:
			cy += spToPt(c.width)
		case glueNode:
			cy += spToPt(b.setWidth(c.spec))
		case ruleNode:
			d.setColor(c.color)
			w := spToPt(ruleWidth(c, b))
			hd := spToPt(c.height + c.depth)
			d.inPicture(func() { d.rect(x, cy, w, hd) })
			cy += hd
		case *boxNode:
			d.box(c, x+spToPt(c.shift), cy+spToPt(c.height))
			cy += spToPt(c.height + c.depth)
		case frameNode:
			d.frame(c, x, cy+spToPt(c.height()))
			cy += spToPt(c.height() + c.depth())
		case decoNode:
			d.deco(c, x, cy+spToPt(c.height()))
			cy += spToPt(c.height() + c.depth())
		case transformNode:
			d.transform(c, x, cy+spToPt(c.height()))
			cy += spToPt(c.height() + c.depth())
		case linkNode:
			d.link(c, x, cy+spToPt(c.height()))
			cy += spToPt(c.height() + c.depth())
		case internalLinkNode:
			d.internalLink(c, x, cy+spToPt(c.height()))
			cy += spToPt(c.height() + c.depth())
		case mathNode:
			d.inPicture(func() {
				drawMathSVG(d.p, c.svg, x, d.y(cy))
				d.mathText(c, x, cy+spToPt(c.height))
			})
			cy += spToPt(c.height + c.depth)
		case specialNode:
			d.special(c, x, cy)
		}
	}
}

// mathText overlays a formula's source on the page as INVISIBLE text, so a PDF can
// be searched and copied across a formula.
//
// The formula itself is drawn as vector paths (mathpdf.go walks the SVG
// go-tex/math emits). Outlines are shapes, not characters, so every equation was
// missing from the PDF's text layer entirely — and so was any \mbox{…} or
// \text{…} inside one, which is how papers put words in formulas. Measured on
// "ONE $x+y$ two.\par THREE $\mbox{RRRRR}$ four.", pdftotext returned
// "ONE|two.|THREE|FIVE|four." against the reference's "ONE x + y two.|THREE RRRRR
// four.|FIVE": the formulas gone, and the words after them moved to the end of the
// page because a reader seeing a wide hole treats what follows as another block.
//
// The SVG driver has done this since the text layer was built (boxrender.go:167,
// tl.addPhrase(c.src, …)); this is the same thing in PDF's own idiom. Render mode
// 3 paints nothing (pdfkit.RenderInvisible, "useful for OCR text layers"), so not
// one pixel of the page changes — the characters are there for find, copy and a
// screen reader, and for nothing else.
//
// What it says is the formula's SOURCE, which is the choice the SVG layer already
// made and documented: it is what the author typed and what they would type to
// search for it again.
func (d *pdfDraw) mathText(c mathNode, x, baseline float64) {
	src := collapseSpace(c.src) // the same cleaning the SVG layer does, for the same reason
	w := spToPt(c.width)
	if src == "" || w <= 0 {
		return
	}
	// Fit the source to the formula's own width. Left at the body size it runs past
	// the formula — a short equation with a long source spills into whatever is to
	// its right, and a reader then reports the overflow as a separate block (the
	// source of "{RRRRR}" landing on a line of its own). Character spacing does it
	// without touching the font: the glyphs are invisible, so only the advances,
	// which are what a reader measures words by, matter.
	// ⚠ q/Q, not "set it back afterwards". Tr and Tc are graphics state and persist
	// across BT/ET, and pdfkit emits them only when they are NON-ZERO
	// (emitTextState). Setting the mode back to RenderFill therefore writes nothing
	// and the page stays in mode 3: measured, the character after the first formula
	// simply vanished, and so did everything after it that pdfkit had no reason to
	// re-emit a Tr for. Save/Restore puts the real state back.
	d.p.Save()
	defer d.p.Restore()
	if n := len([]rune(src)); n > 1 {
		if tw := d.p.TextWidth(src); tw > 0 {
			d.p.SetCharSpacing((w - tw) / float64(n-1))
			defer d.p.SetCharSpacing(0)
		}
	}
	d.p.SetRenderMode(pdfkit.RenderInvisible)
	defer d.p.SetRenderMode(pdfkit.RenderFill)
	_ = d.p.Text(x, d.y(baseline), src)
}

// leader paints a glue node's set width as a \leaders-like fill: leaderRule draws
// a thin baseline rule (\hrulefill), leaderDots tiles '.' glyphs (\dotfill).
func (d *pdfDraw) leader(kind glueLeader, edge, x, baseline, w, cell, dotW float64) {
	switch kind {
	case leaderRule:
		d.setColor(0)
		th := spToPt(defaultRule)
		d.rect(x, baseline-th, w, th)
	case leaderDots:
		_, cell = dotLeaderGeom(w, d.size, cell)
		// The dot is centred in its tile, as the tile is built (kern, dot, kern), and
		// the tiles sit on the enclosing box's grid: see dotLeaderOrigins.
		for _, o := range dotLeaderOrigins(edge, x, w, cell) {
			d.p.Text(o+(cell-dotW)/2, d.y(baseline), ".")
		}
	}
}

// rect fills a rectangle whose top-left is (x, engineTop) in engine coordinates.
func (d *pdfDraw) rect(x, engineTop, w, h float64) {
	d.p.Rectangle(pdfkit.Rect{X: x, Y: d.y(engineTop + h), Width: w, Height: h})
	d.p.Fill()
}
