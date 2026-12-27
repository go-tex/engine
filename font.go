// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"math"
	"strings"

	"github.com/go-opentype/opentype"
	"github.com/go-tex/tfm"
)

// OpenTypeFont adapts a go-opentype face for the engine: it measures glyphs (in
// points via CharDims and in scaled points via charDimsSP), supplies the interword
// glue, and returns glyph outline paths for the SVG driver.
type OpenTypeFont struct {
	f    *opentype.Font
	fc   *opentype.Face
	upem float64
	// pt is the face's design size in POINTS, and it is fractional on purpose.
	// LaTeX's size ladder is a table of points, not a scale factor, and three of
	// its ten entries are not whole: size10.clo gives \Large 14.4, \LARGE 17.28 and
	// \huge 20.74. Holding this as an int put \Large on 14 — 2.8% narrow on every
	// section heading in every document, measured at 13.95 against tectonic's 14.35
	// (#714, which named this as its residual).
	pt   float64
	data []byte // original font bytes (for PDF embedding)
	// designFor, when positive, is the size whose optical design this face was
	// picked for, which differs from pt after tex.web §1259 replaced an improper at
	// size by 10pt (see atSizeDesignedFor). A family switch at the size in force
	// carries it (faceAtCurrentSize), as NFSS still has the size asked for.
	designFor float64
	// optical is this face's family size→file table, or nil for a font the host
	// supplied. Latin Modern draws a separate face per optical size and the
	// reference picks among them through tulmr.fd; carrying the table here is
	// what lets a size switch take the right FILE rather than this one scaled.
	// See lmoptical.go.
	optical opticalFamily
	// fileName is the file this face was opened from ("lmroman9-regular"), and
	// design the size that file was drawn for. Both exist so \fontname can
	// ANSWER — which optical size was chosen is the question #449 and #612 turn
	// on, and before #762 the only way to find out was to render to SVG and
	// subtract glyph positions. Empty for a font the host supplied, which has no
	// name we are entitled to invent.
	fileName string
	design   float64
	// ligCache memoises glyphFor's GSUB fallback, where 0 records "this face
	// cannot ligate that form" — a negative worth caching, since the paragraph
	// builder asks for every f-pair it meets and shaping is not free.
	ligCache map[rune]opentype.GlyphIndex
	// dimCache memoises CharDims per rune. Measuring a glyph's y-extent means
	// running the (CFF Type2) outline interpreter, which is expensive; a face is
	// a fixed size, so a glyph's dimensions never change and are safe to cache.
	// Without it, a document re-interprets the outline of every character it sets
	// (rawAppendChar → charDimsSP → CharDims), which dominates run time on
	// glyph-heavy math papers.
	dimCache map[rune][3]float64
	// icCache memoises italCorrSP per rune, on dimCache's argument.
	icCache map[rune]int
	// pathCache memoises the SVG outline per rune, for the same reason and with the
	// same safety argument as dimCache: the face is a fixed size, so a glyph's path
	// never changes. Without it every OCCURRENCE of a character re-ran the CFF
	// interpreter and re-formatted every coordinate of its outline — measured on a
	// 198-page thesis, 356k glyph paintings over ~100 distinct characters, so the
	// same few outlines were rebuilt thousands of times each. That single omission
	// accounted for most of the render's 4.2 GB of allocation and 25 M objects.
	pathCache map[rune]string
	// tfmS is the TFM of this face's file scaled to its size, resolved once by
	// tfmSized (tfmDone says it was tried). See tfm_face.go.
	tfmS    *tfm.Sized
	tfmDone bool
}

// maxFontPt is the bound on a font size: tex.web §1259 accepts an `at' size only
// below @'1000000000 sp = 2048pt ("Improper `at' size ... replaced by 10pt").
// Every face is built through boundFontPt, so a size converted to sp (2048pt is
// 2^27 sp) cannot overflow an int32 whatever the document asks for.
const maxFontPt = 2048

// boundFontPt applies tex.web §1259 to a size: anything that is not strictly
// between 0 and 2048pt (zero, negative, 2048pt or more, NaN, either infinity) is
// replaced by 10pt, as TeX does after its error. It does not otherwise change a
// size: a small positive size is kept. The callers that derive a size from the
// class base (the percentage and size-table setters, and setClassBasePt) raise a
// result under 1pt to 1 themselves, before they call it.
func boundFontPt(pt float64) float64 {
	if !(pt > 0 && pt < maxFontPt) { // also true for NaN
		return 10
	}
	return pt
}

// NewOpenTypeFont builds a metrics source from a font and a size in points.
func NewOpenTypeFont(fontBytes []byte, sizePt float64) (*OpenTypeFont, error) {
	sizePt = boundFontPt(sizePt)
	f, err := opentype.Parse(fontBytes)
	if err != nil {
		return nil, err
	}
	o := &OpenTypeFont{f: f, fc: f.NewFaceAt(sizePt), upem: float64(f.UnitsPerEm()), pt: sizePt, data: fontBytes}
	// A Latin Modern face carries its family's size→file table, so a later
	// \footnotesize or \Large takes the file the reference takes rather than this
	// one scaled. A host's own font gets nil and is never re-faced. See
	// lmoptical.go.
	o.optical = opticalOf(fontBytes)
	// Name the file we opened, so \fontname can answer. atOptical may hand back
	// a different face for this size; when it hands back THIS one, it is because
	// this file is the right one for the size, and the name belongs to it.
	if o.optical != nil {
		_, name := o.optical.pick(sizePt)
		o.fileName, o.design = name, opticalDesignPt(name)
	}
	return o.atOptical(sizePt), nil
}

// atOptical returns the face for pt, switching to the optical size's own file
// when the family has one and the requested size is outside this file's range.
//
// ⛔ IT IS A CONSTRUCTOR, NOT A MUTATOR. A face is shared — \rm, \bf and the
// NFSS aliases all hold one — so re-pointing this font's program would change
// the size of every holder. Each size gets its own face over its own program.
func (o *OpenTypeFont) atOptical(pt float64) *OpenTypeFont {
	if o.optical == nil {
		return o
	}
	f, data, name := opticalProgram(o.optical, pt)
	if f == nil {
		return o // an embedded file that will not parse: scale what we have
	}
	if f == o.f {
		return o
	}
	return &OpenTypeFont{
		f: f, fc: f.NewFaceAt(pt), upem: float64(f.UnitsPerEm()),
		pt: pt, data: data, optical: o.optical,
		fileName: name, design: opticalDesignPt(name),
	}
}

// fontBytes returns the original font blob (for the PDF driver to embed).
func (o *OpenTypeFont) fontBytes() []byte { return o.data }

// embeddableFont is a fontFace that can also supply its bytes for PDF embedding.
type embeddableFont interface {
	fontFace
	fontBytes() []byte
}

// glyphFor resolves a rune to a glyph, asking the FONT and not only its cmap.
//
// ⛔⛔ THE CMAP IS THE WRONG QUESTION FOR A LIGATURE. The paragraph builder folds
// "fi" into U+FB01 and then everything downstream — this, and the drawing path —
// looks that presentation form up. A font that files its f-ligatures in GSUB
// alone, which is ordinary modern practice, has no cmap entry for U+FB01 and so
// answered "no glyph", though it has the glyph and go-opentype can reach it:
// Shape("fi", "liga") returns exactly one.
//
// Measured on LibertinusSerif at 10pt against XeTeX, per occurrence:
//
//	ff   6.20 against 5.82   lost 0.38pt
//	fi   5.81 against 5.60   lost 0.21pt
//	fl   6.14 against 5.40   lost 0.74pt
//	ffi  8.91 against 8.29   lost 0.62pt
//	ffl  9.24 against 8.15   lost 1.09pt
//
// and "fi" is in first, find, file, specific, definition, significant,
// efficient. TeXGyreTermesX is the control that kept this invisible: it DOES name
// its ligatures in cmap, so the old question worked there and matched XeTeX
// exactly.
//
// ⛔ The two halves of the same glyph disagreed about how to find it: the drawing
// path already shapes (pdfdriver.go's TextShaped with "liga"), only measuring
// went through the cmap — so on a font like Libertinus the fold never happened
// and the drawing path was never reached.
//
// The components come from expandLigature, which already holds this mapping for
// the text layer; a second table would be a second thing to keep in step.
func (o *OpenTypeFont) glyphFor(r rune) (opentype.GlyphIndex, bool) {
	if gid, ok := o.f.GlyphIndex(r); ok {
		return gid, true
	}
	if o.ligCache == nil {
		o.ligCache = map[rune]opentype.GlyphIndex{}
	} else if gid, ok := o.ligCache[r]; ok {
		return gid, gid != 0
	}
	comps := expandLigature(r)
	if len(comps) < 2 {
		return 0, false // not a form this engine folds into: the cmap was the answer
	}
	// Exactly one glyph, and not .notdef: a face that cannot ligate returns the
	// components unchanged, which is the "no" this has to report.
	gids := o.fc.Shape(string(comps), "liga")
	if len(gids) != 1 || gids[0] == 0 {
		o.ligCache[r] = 0
		return 0, false
	}
	o.ligCache[r] = gids[0]
	return gids[0], true
}

// hasGlyphFor reports whether this face can set r as a single glyph — the
// question the ligature program needs, and which glyphPathAt could not answer
// for a GSUB-only ligature.
func (o *OpenTypeFont) hasGlyphFor(r rune) bool {
	_, ok := o.glyphFor(r)
	return ok
}

// CharDims returns a glyph's advance width and its ink height above and depth
// below the baseline, in pixels.
func (o *OpenTypeFont) CharDims(r rune) (float64, float64, float64) {
	if d, ok := o.dimCache[r]; ok {
		return d[0], d[1], d[2]
	}
	gid, ok := o.glyphFor(r)
	if !ok {
		return 0, 0, 0
	}
	// Unrounded advance: AdvanceIndexUnits returns the font-unit advance, which we
	// scale to points ourselves. AdvanceIndex would round to a whole pixel first,
	// which at a 10pt design size zeroes sub-pixel fractions and inflates text width
	// (~+1.7% on kern-rich runs), throwing off the first line-breaks of a paragraph.
	w := o.fc.AdvanceIndexUnits(gid) * o.fc.Scale()
	segs, _ := o.fc.GlyphOutline(gid)
	// The face's own scale, not one recomputed from a rounded size: the face is
	// built at a fractional point size, and float64(px)/upem would quietly put the
	// outline back on the whole-point ladder the advance above has already left.
	scale := o.fc.Scale()
	var minY, maxY float64
	for _, s := range segs {
		for _, p := range s.P {
			y := -p.Y * scale
			if y < minY {
				minY = y
			}
			if y > maxY {
				maxY = y
			}
		}
	}
	if o.dimCache == nil {
		o.dimCache = map[rune][3]float64{}
	}
	o.dimCache[r] = [3]float64{w, -minY, maxY}
	return w, -minY, maxY
}

// italCorrSP is r's italic correction in scaled points: how far the glyph's ink
// reaches past its advance, never negative. It is XeTeX's for an OpenType face —
// XeTeXFontInst::getGlyphItalCorr sets rval = bbox.xMax - width when the
// unscaled glyph box (FT_Glyph_Get_CBox) reaches past the advance, and 0
// otherwise — because an OpenType font carries no per-glyph italic correction
// outside its MATH table, which is a different quantity.
//
// FreeType's box is the CONTROL box — every on- and off-curve point — which
// GlyphControlBox answers. The flattened outline's maximum is not it: a slanted
// f's control points reach past its curve (\textsl{f} 4.64pt against tectonic's
// 4.69 when this read the outline).
func (o *OpenTypeFont) italCorrSP(r rune) int {
	if ic, ok := o.icCache[r]; ok {
		return ic
	}
	ic := 0
	if v, ok := o.tfmItalic(r); ok {
		// The TFM is what TeX reads, so it answers where it can (tfm_face.go).
		ic = v
	} else if gid, ok := o.glyphFor(r); ok {
		_, _, xMax, _, seen := o.fc.GlyphControlBox(gid)
		if adv := o.fc.AdvanceIndexUnits(gid); seen && xMax > adv {
			ic = ptToSP((xMax - adv) * o.fc.Scale())
		}
	}
	if o.icCache == nil {
		o.icCache = map[rune]int{}
	}
	o.icCache[r] = ic
	return ic
}

// glyphPath returns the SVG path ("d") for a rune's glyph at the face's size,
// baseline-relative in SVG (Y-down) coordinates. Empty if the font lacks it.
func (o *OpenTypeFont) glyphPath(r rune) string {
	if d, ok := o.pathCache[r]; ok {
		return d
	}
	gid, ok := o.f.GlyphIndex(r)
	if !ok {
		if o.pathCache == nil {
			o.pathCache = map[rune]string{}
		}
		o.pathCache[r] = "" // a missing glyph is worth caching too: it is looked up as often
		return ""
	}
	d, _ := o.fc.GlyphSVGPath(gid)
	if o.pathCache == nil {
		o.pathCache = map[rune]string{}
	}
	o.pathCache[r] = d
	return d
}

// Space returns TeX-like interword glue derived from the space advance.
//
// ⛔ AdvanceUnits and NOT Advance: Advance rounds to a whole pixel, and the space
// is the one glyph whose advance is most often a half — 235 units at 10pt is
// 2.35pt, 250 units is 2.5pt — so the rounded form answered 2 or 3 and was wrong
// on both. That is up to half a point on EVERY interword space in the document,
// about 20% of the space itself, and ~3.9pt per 66-character line.
//
// Measured against XeTeX on the same file, \hbox{A B} minus \hbox{AB}:
//
//	                   ours (rounded)   ours (here)   XeTeX
//	LibertinusSerif        3.00            2.50        2.50
//	TeXGyreTermesX         3.00            2.50        2.50
//
// and XeTeX's own \fontdimen2 is 2.5pt for both — the glyph's advance exactly, so
// the quantity was never in doubt, only the rounding.
//
// The unrounded accessor is go-opentype's (v0.19.0), added there rather than
// spelled out here as AdvanceIndexUnits × Scale, so that every consumer of that
// library gets the exact path as cheaply as the lossy one.
func (o *OpenTypeFont) Space() (float64, float64, float64) {
	w := o.fc.AdvanceUnits(' ')
	if w == 0 {
		// No space glyph at all: a quarter em is a stated convention rather than
		// a number taken from this font.
		w = o.pt * 0.25
	}
	return w, w * 0.5, w / 3
}

// fontFace is the engine's current-font abstraction: glyph metrics in scaled
// points plus an optional outline path for rendering. OpenTypeFont satisfies it;
// tests use a deterministic mock. The face's pixel size is interpreted as its
// point size, so 1px = 1pt and glyph coordinates match the sp box geometry.
type fontFace interface {
	charDimsSP(r rune) (w, h, d int)
	spaceSP() glueSpec
	glyphPathAt(r rune) string // "" if the font lacks the glyph
	kernSP(prev, cur rune) int // inter-character kern in sp (0 if none)
	// hasGlyphFor reports whether the face can set r as ONE glyph. It is not
	// glyphPathAt(r) != "": a ligature filed in GSUB alone has no cmap entry for
	// its presentation form, so the path lookup says no about a glyph the font
	// has (see glyphFor).
	hasGlyphFor(r rune) bool
	sizePt() float64 // the face's design size in points (fractional: \Large is 14.4)
}

// faceProgram identifies the font PROGRAM behind a face, independently of the size
// it is faced at: \large and \normalsize of one family share it. A PDF embeds one
// subset per program, so a driver that keyed its fonts on the face would embed the
// same family once per size a document uses.
type faceProgram interface{ faceProgram() any }

func (o *OpenTypeFont) faceProgram() any { return o.f }

// programOf is a face's cache key: its program when it can name one, and the face
// itself otherwise (a mock, nullFont — each its own key, which is correct if
// wasteful, and neither is ever embedded).
func programOf(f fontFace) any {
	if p, ok := f.(faceProgram); ok {
		return p.faceProgram()
	}
	return f
}

// charFace is the face a glyph must be DRAWN with, and the scale its outline needs
// relative to that face.
//
// A node that names its own face is drawn with it at scale 1: the face carries the
// size the glyph was measured at, so there is nothing left to scale. A node with
// none falls back to the driver's single face, scaled to the glyph's recorded size
// — which is how every glyph was drawn before charNode carried a face.
func charFace(c charNode, driver fontFace) (fontFace, float64) {
	if c.face != nil {
		return c.face, 1
	}
	if driver == nil {
		return nil, 1
	}
	return driver, glyphScale(c, driver)
}

// ptToSP rounds points to scaled points.
func ptToSP(pt float64) int { return int(pt*float64(unity) + 0.5) }

func (o *OpenTypeFont) charDimsSP(r rune) (int, int, int) {
	w, h, d := o.CharDims(r)
	return ptToSP(w), ptToSP(h), ptToSP(d)
}

func (o *OpenTypeFont) spaceSP() glueSpec {
	w, st, sh := o.Space()
	return glueSpec{width: ptToSP(w), stretch: ptToSP(st), shrink: ptToSP(sh)}
}

func (o *OpenTypeFont) glyphPathAt(r rune) string { return o.glyphPath(r) }

// kernSP returns the inter-character kern in scaled points. It uses KernUnits (the
// unrounded font-unit kern) scaled to points rather than Kern, which rounds to a
// whole pixel first — at a 10pt design size that whole-pixel round drops sub-pixel
// kerns to zero, widening kern-rich text and diverging from real LaTeX line-breaks.
//
// ⛔⛔ AND KernUnits IS A PAIR QUERY, WHICH CANNOT SPEAK FOR EVERY FONT. GPOS
// lookup types 7 (Contextual) and 8 (Chained Contextual) position pairs too, and
// a pair query cannot evaluate them: such a rule is matched against the glyphs
// AROUND a position, which (prev, cur) does not carry. go-opentype's kernCovered
// therefore skips those subtables and this returns 0 — the same 0 it returns for a
// pair the font deliberately leaves alone.
//
// That silence is #716: a kerning defect of 1.12pt per "AV" invisible to every
// number this engine's fidelity measurement steers by. The fix is not a better
// pair answer, it is knowing when the answer is a floor, which is what
// KerningIsContextual (go-opentype/opentype v0.22.0) reports per face.
//
// ⚠ This still returns the pair answer. Driving the shaping path instead is #792's
// "the shaper we already depend on but never call" and is not this change; what
// this change does is stop the floor from passing for a measurement.
func (o *OpenTypeFont) kernSP(prev, cur rune) int {
	return ptToSP(o.fc.KernUnits(prev, cur) * o.fc.Scale())
}

// KerningIsAFloor reports whether this face's kerning is one this engine cannot
// fully read: the font puts part of its `kern` feature in GPOS lookups a pair
// query cannot evaluate.
//
// ⛔ IT IS ASKED ONCE PER FACE AND NOT PER PAIR, because the condition is a
// property of the font's lookup list. The library genuinely does not know whether
// the contextual lookup it skipped would have matched at some position, so a
// per-pair answer could only ever be "maybe".
func (o *OpenTypeFont) KerningIsAFloor() bool { return o.fc.KerningIsContextual() }

func (o *OpenTypeFont) sizePt() float64 { return o.pt }

// SetFont sets the current font used to measure and render characters in
// horizontal mode. Passing an *OpenTypeFont (or any fontFace) is the Go-level
// stand-in for TeX's \font primitive until font-file loading via \font lands.
func (e *Engine) SetFont(f fontFace) {
	e.curFont = f
	e.baseFont = f // the size set here is \normalsize — the 100% for \large/\small/…
	if f != nil {
		e.baseFontPt = f.sizePt()
	}
	e.noteKerningFloor(f)
}

// noteKerningFloor records that a face whose kerning this engine cannot fully
// read has been used, so Diagnostics can say so.
//
// ⛔ IT IS A TYPE ASSERTION AND NOT A fontFace METHOD, deliberately. fontFace is
// implemented by the test mocks as well, and widening the interface would make
// every one of them answer a question about OpenType lookups that has no meaning
// for a mock. A face that cannot be asked is not a face whose kerning is a floor,
// so the assertion failing is the right answer and not a missing case.
func (e *Engine) noteKerningFloor(f fontFace) {
	type kernFloorer interface{ KerningIsAFloor() bool }
	if kf, ok := f.(kernFloorer); ok && kf.KerningIsAFloor() {
		e.kerningIsAFloor = true
	}
}

// loadSelectFont installs \gotex@selectbasefont, the primitive \selectfont is
// defined in terms of: it makes the base (roman, \normalsize) face current
// again. It is scoped like any other font switch, so a group restores whatever
// was in force before.
func (e *Engine) loadSelectFont() {
	e.prim("gotex@selectbasefont", func(e *Engine) {
		if e.baseFont != nil {
			e.selectFont(e.baseFont)
		}
	})
}

// renderFont is the font the drivers use as the glyph source and size reference:
// the \normalsize base (so per-glyph sizes scale relative to a fixed 100%), or the
// current font when no base was set.
func (e *Engine) renderFont() fontFace {
	if e.baseFont != nil {
		return e.baseFont
	}
	return e.curFont
}

// doFontSize implements the \gotexsize primitive: it reads a permille factor and
// puts the CURRENT face at the base (\normalsize) size scaled by that factor, so
// \large (1200) is 1.2× the base size. selectFont scopes the change to the
// current group. A font that can't rescale leaves the size unchanged.
//
// ⛔ The size is the base's, the FACE is the current one. A size command changes
// the size and nothing else (\@setfontsize is \fontsize..\selectfont, which reads
// \f@family, \f@series and \f@shape back), as doFontSizeAt below already does for
// a class with a size table. This rebuilt e.baseFont, the roman: under the kernel's
// own \tiny…\Huge, \sffamily\small was lmroman9 and \bfseries\large lost the bold.
func (e *Engine) doFontSize() {
	permille := e.scanInt()
	if e.baseFont == nil || e.baseFontPt == 0 {
		return
	}
	sf, ok := e.sizeSource()
	if !ok {
		return
	}
	pt := e.baseFontPt * float64(permille) / 1000
	if pt < 1 {
		pt = 1
	}
	e.selectFont(sf.atSize(pt))
}

// sizeSource is the face a size command rescales: the current one, or the base
// roman when the current face cannot rescale (none, \nullfont, a mock). That is
// \selectfont's own rule (amssubstrate.go, nfss.go): a package that switches to
// \nullfont around material it measures gets the roman back with the next size
// command, so {\nullfont\small X} sets X in lmroman9 rather than in nothing.
func (e *Engine) sizeSource() (scalableFont, bool) {
	if sf, ok := e.curFont.(scalableFont); ok {
		return sf, true
	}
	sf, ok := e.baseFont.(scalableFont)
	return sf, ok
}

// mathScriptSizes is fontmath.ltx:75-86, the \DeclareMathSizes table that gives \sf@size
// for each text size (text size -> script size, in points).
var mathScriptSizes = [...][2]float64{
	{5, 5}, {6, 5}, {7, 5}, {8, 6}, {9, 6}, {10, 7}, {10.95, 8}, {12, 8},
	{14.4, 10}, {17.28, 12}, {20.74, 14.4}, {24.88, 17.28},
}

// mathSizeTriples is \DeclareMathSizes as LaTeX applies it: text size -> script and
// scriptscript sizes, read from tectonic 0.17.0 as \f@size/\sf@size/\ssf@size after
// \fontsize{N}{N}\selectfont and a formula, for each of the twelve sizes (fontmath.ltx:75-86).
// ⚠ At 24.88 tectonic gives 20.74/17.28 where mathScriptSizes above (and the
// \textsuperscript test that pins it) say 17.28; \textsuperscript is left as it was.
var mathSizeTriples = [...][3]float64{
	{5, 5, 5}, {6, 5, 5}, {7, 5, 5}, {8, 6, 5}, {9, 6, 5}, {10, 7, 5}, {10.95, 8, 6}, {12, 8, 6},
	{14.4, 10, 7}, {17.28, 12, 10}, {20.74, 14.4, 12}, {24.88, 20.74, 17.28},
}

// mathScriptSizesOf is the script and scriptscript sizes of a text size of pt points:
// the declared entry, else latex.ltx:7782-7790 (\calculate@math@sizes), .7 and .5 of it.
func mathScriptSizesOf(pt float64) (script, scriptscript float64) {
	for _, r := range mathSizeTriples {
		if d := r[0] - pt; d < 0.05 && d > -0.05 {
			return r[1], r[2]
		}
	}
	return 0.7 * pt, 0.5 * pt
}

// scriptSizeOf is \sf@size for a text size of pt points: the declared entry, else
// latex.ltx:7782-7786 (\calculate@math@sizes) with \defaultscriptratio = .7.
func scriptSizeOf(pt float64) float64 {
	for _, r := range mathScriptSizes {
		if d := r[0] - pt; d < 0.05 && d > -0.05 {
			return r[1]
		}
	}
	return 0.7 * pt
}

// doSupSize implements \gotexsupsize: the current font at \sf@size, the size
// \@textsuperscript sets its argument in (latex.ltx:13172, \fontsize\sf@size\sf@size).
func (e *Engine) doSupSize() {
	sf, ok := e.curFont.(scalableFont)
	if !ok {
		return
	}
	e.selectFont(sf.atSize(scriptSizeOf(e.curFont.sizePt())))
}

// scaleClassFontsToBase re-faces every bound TEXT face — the \normalsize base
// (which \selectfont/\normalfont/\rmfamily reselect and the drivers render from)
// and the roman/bold/italic/typewriter/sans bindings — to the class's base point
// size, then makes the base face current. A [11pt]/[12pt] document class scales
// the 10pt design by 110%/120% (permille), so \normalsize body text is set at
// 11/12pt and wraps like real LaTeX; \large/\small/… follow, scaling off the new
// base through \gotexsize. This drives the class base size entirely through the
// font system, so it is robust against every font-selection command and needs no
// change to \@setfontsize's tokens. A 10pt class (permille 1000) is a no-op, so
// 10pt documents stay byte-identical. Non-scalable faces (mocks) are left as-is.
func (e *Engine) scaleClassFontsToBase(permille int) {
	if permille == 0 || permille == 1000 || e.baseFontPt == 0 {
		return
	}
	e.setClassBasePt(e.baseFontPt * float64(permille) / 1000)
}

// setClassBasePt is the re-facing scaleClassFontsToBase describes, for a base size
// given directly in the engine's size unit (TeX points: an 11pt class is 10.95).
func (e *Engine) setClassBasePt(pt float64) {
	if pt < 1 {
		pt = 1
	}
	pt = boundFontPt(pt)
	e.baseFontPt = pt
	if sf, ok := e.baseFont.(scalableFont); ok {
		e.baseFont = sf.atSize(pt)
		e.curFont = e.baseFont
	}
	// Re-face the family bindings (\rm/\bf/\it/\tt/\sf and their NFSS aliases) so a
	// switch inside 11/12pt body text stays at the class size rather than snapping
	// back to the 10pt design.
	for _, m := range e.eq {
		if m != nil && m.kind == mFont && m.font != nil {
			if sf, ok := m.font.(scalableFont); ok {
				m.font = sf.atSize(pt)
			}
		}
	}
}

// scalableFont is a font that can produce a copy of itself at a different point
// size (same shapes, scaled metrics) — the basis for \large/\small/… . Only real
// fonts implement it; a mock or a font that can't rescale simply keeps its size.
type scalableFont interface {
	atSize(pt float64) fontFace
}

// atSize returns the same font re-faced at pt points, sharing the parsed tables
// and embeddable bytes (a new face is cheap; no re-parse).
//
// NewFaceAt and not NewFace: the latter takes a whole number, so every fractional
// entry of LaTeX's size table was truncated on the way in. go-opentype v0.17.1
// added the fractional constructor for exactly this caller; the face still
// rasterises at a whole ppem, because hinting is whole-pixel, while its metrics
// scale by the true size (go-opentype/opentype#62).
// ⛔ AND IT CONSULTS THE OPTICAL TABLE FIRST. Latin Modern is an optically
// sized family: \footnotesize is lmroman9, not lmroman10 at 9pt. atOptical
// returns this font unchanged when the family has no table (a host's own font)
// or when the size stays inside this file's range, so the common case is the
// same allocation it always was.
func (o *OpenTypeFont) atSize(pt float64) fontFace {
	pt = boundFontPt(pt)
	if n := o.atOptical(pt); n != o {
		return n
	}
	return &OpenTypeFont{
		f: o.f, fc: o.f.NewFaceAt(pt), upem: o.upem, pt: pt, data: o.data,
		optical: o.optical, fileName: o.fileName, design: o.design,
	}
}

// faceAtCurrentSize re-faces a FAMILY switch at the size already in force.
//
// ⛔⛔ \rm, \bf, \it, \tt and \sf change the family; they do not change the size.
// Each is bound to a face built once, at the document's base size (api.go's
// bindOptionalFont), so selecting one as bound silently undid any size switch
// before it. LaTeX's own \section states its style as
//
//	{\normalfont\Large\bfseries}
//
// — size first, series LAST — so every section heading in every document came out
// at body size. Measured against tectonic on a two-word witness:
//
//	{\Large …}            ours 13.95   reference 14.35
//	{\Large\bfseries …}   ours  9.96   reference 14.35   ← the defect
//	{\large …}            ours 11.96   reference 11.96
//
// The size the switch must keep is the CURRENT face's, not the base: a heading
// inside a \small environment is \Large relative to that, and reading e.baseFontPx
// here would quietly re-anchor it.
//
// ⚠ A face that cannot rescale — a test mock, a bitmap — keeps its own size rather
// than being dropped: a family switch that silently did nothing would be worse than
// one that ignores the size.
func (e *Engine) faceAtCurrentSize(f fontFace) fontFace {
	if f == nil || e.curFont == nil {
		return f
	}
	pt := e.curFont.sizePt()
	// A size tex.web §1259 replaced by 10pt keeps the design NFSS picked for the size
	// asked for: \selectfont and a family switch after it stay on that design.
	if cur, ok := e.curFont.(*OpenTypeFont); ok && cur.designFor > 0 && pt > 0 {
		if df, ok := f.(designedFont); ok {
			return df.atSizeDesignedFor(cur.designFor, pt)
		}
	}
	if pt <= 0 || pt == f.sizePt() {
		return f
	}
	sf, ok := f.(scalableFont)
	if !ok {
		return f
	}
	return sf.atSize(pt)
}

// doFontSizeAt implements the \gotex@fontsizeat primitive: it reads the size a
// class size table states for one of \tiny…\Huge and puts the font there.
//
// LaTeX's ladder is a TABLE, not a scale factor. Every class size option file
// redefines all ten commands (size11.clo:80-86, and our byte-identical copies in
// texmf/):
//
//	\DeclareRobustCommand\large{\@setfontsize\large\@xiipt{14}}
//
// so \large is 12pt in a 10pt AND in an 11pt document, and size12.clo caps \Huge
// at \@xxvpt — the same 24.88pt as \huge. \@setfontsize is the hook they all go
// through (latex.ltx:10003-10007: \fontsize{#2}{#3}\selectfont), and ours threw
// the size away, so every one of those redefinitions landed as a no-op: a document
// that loaded article.cls came out with ONE font size for \tiny through \Huge —
// a probe of all ten set at 10pt, \Huge 57% too narrow.
//
// The table's points are taken RELATIVE to the class's own \normalsize, not as
// absolute points: Options.Size lets a caller pick the base size, and everything
// scales off it. The ratio is what the table actually states — \Large is 14.4/10
// of the body in a 10pt class and 14.4/10.95 in an 11pt one. The switch is scoped
// like any other, so a group restores it.
func (e *Engine) doFontSizeAt() {
	size, ok := e.scanPtArg()
	if !ok || e.baseFontPt == 0 {
		return
	}
	size, designFor, replaced := e.checkFontSize(size)
	norm := e.classNormalsizePt
	if norm <= 0 {
		norm = 10 // the design size the kernel's number macros are stated against
	}
	sf, sok := e.sizeSource()
	if !sok {
		return
	}
	// No rounding: the table's own number is the size. \Large is 14.4 of a 10pt
	// body, and rounding it here was the whole defect.
	pt := e.baseFontPt * size / norm
	if replaced {
		// "replaced by 10pt" is TeX's own absolute 10pt (tex.web §1259), not a table
		// entry: it must not follow Options.Size the way a size the document wrote does.
		pt = 10
	}
	if pt < 1 {
		pt = 1
	}
	if df, ok := sf.(designedFont); ok && designFor > 0 {
		e.selectFont(df.atSizeDesignedFor(designFor, pt))
		return
	}
	e.selectFont(sf.atSize(pt))
}

// designedFont is a scalableFont that can pick its optical design for one size and
// set it at another: NFSS chooses the design for the size \fontsize asked for, and
// tex.web §1259 then replaces the AT size by 10pt, so pdflatex loads lmr17 at 10pt
// for \fontsize{3000}.
type designedFont interface {
	atSizeDesignedFor(designPt, pt float64) fontFace
}

// atSizeDesignedFor returns the face whose optical design is the one the family
// picks for designPt, set at pt. A font without an optical table has one design.
func (o *OpenTypeFont) atSizeDesignedFor(designPt, pt float64) fontFace {
	pt = boundFontPt(pt)
	f, data, name := opticalProgram(o.optical, designPt)
	if f == nil { // no table (a nil family picks nothing) or a file that will not parse
		return o.atSize(pt)
	}
	return &OpenTypeFont{
		f: f, fc: f.NewFaceAt(pt), upem: float64(f.UnitsPerEm()),
		pt: pt, data: data, optical: o.optical,
		fileName: name, design: opticalDesignPt(name), designFor: designPt,
	}
}

// checkFontSize applies to a size \fontsize asked for the errors and recoveries a
// real TeX applies on the way to loading the font, records each error in
// e.fontErrors, and returns the size the font is loaded at. Before it, a size of 0
// or below was dropped without a word and one of 2048pt or more was turned into
// 10pt by boundFontPt, also without a word (go-tex/engine#1074).
//
// Measured against pdflatex on lmodern T1 (testdata/nfss_improper_pdflatex.golden):
//   - |size| >= 16384pt: "Dimension too large" (tex.web §448), the size becomes
//     ±max_dimen (16383.99998pt), and the font declaration has no such size;
//   - a negative size: "LaTeX Error: Font <enc>/<fam>/<ser>/<shp>/<size> not found",
//     and LaTeX falls back to its default font at 10pt;
//   - a size whose sp rounds to 0 or reaches 2^27 (0, 0.000007, 2048 to 16383):
//     tex.web §1259's "Improper `at' size", shared with nfssSelect, loaded at 10pt.
//
// A NaN or Inf, which strconv reads and TeX does not, is read the way tex.web §448
// and §459 read a letter where a number belongs: "Missing number, treated as zero",
// "Illegal unit of measure (pt inserted)", then a size of 0. That case was derived
// from tex.web, not measured.
//
// It returns the size to load, the size whose optical design to load it from (0 =
// the current design) and whether TeX replaced the size by its absolute 10pt.
// NFSS substitutes the DESIGN for the size asked for, and §1259 then replaces only
// the at size: pdflatex loads ec-lmr17 at 10pt for 2048 to 16383pt and ec-lmr5 at
// 10pt for 0 and 0.000007pt (the golden's \fontname column).
//
// The size is rounded to sp before it is judged, as scan_dimen does: -0.000001pt is
// 0sp and gets "Improper `at' size" (tectonic 0.17.0, T1/lmr), not "not found".
//
// Known gaps: LaTeX also switches the FACE to its default (cmr10) when the font is
// not found, where the engine keeps the current face at 10pt; and doFontSizeAt
// still floors a size below 1pt to 1pt, where pdflatex loads 0.00001pt at 1sp.
func (e *Engine) checkFontSize(size float64) (float64, float64, bool) {
	if math.IsNaN(size) || math.IsInf(size, 0) {
		e.fontErrors = append(e.fontErrors, "Missing number, treated as zero", "Illegal unit of measure (pt inserted)")
		size = 0
	}
	if math.Abs(size) >= 16384 {
		e.fontErrors = append(e.fontErrors, "Dimension too large")
		size = math.Copysign(float64(1<<30-1)/65536, size)
	}
	sp := int64(math.Round(size * 65536))
	if sp < 0 || sp == 1<<30-1 {
		e.fontErrors = append(e.fontErrors, "LaTeX Error: Font "+e.nfssGet("f@encoding", "T1")+"/"+
			e.texFamily()+"/"+e.nfssSeries()+"/"+e.nfssShape()+"/"+
			strings.TrimSuffix(nfssPrintScaled(sp), ".0")+" not found")
		return 10, 0, true
	}
	if msg, improper := improperAtSize(sp); improper {
		e.fontErrors = append(e.fontErrors, msg)
		// 0 (and a size that rounds to it) asks for the smallest design; a positive
		// number keeps it distinct from "no design requested".
		return 10, max(size, 1.0/65536), true
	}
	return size, 0, false
}

// texFamily names the current family as LaTeX's \f@family would. The engine's
// \f@family holds which of the three families is current (rm, sf, tt: see nfss.go),
// and the kernel names each through \rmdefault, \sfdefault or \ttdefault
// (classkernel.go: lmodern's lmr, lmss, lmtt unless a package redefines them).
func (e *Engine) texFamily() string {
	switch f := e.nfssGet("f@family", "rm"); f {
	case "sf":
		return e.nfssGet("sfdefault", "lmss")
	case "tt":
		return e.nfssGet("ttdefault", "lmtt")
	case "rm":
		return e.nfssGet("rmdefault", "lmr")
	default:
		return f
	}
}

// doClassNormalsize implements \gotex@classnormalsize: it records the size the
// class states for \normalsize, which is what the rest of its table is measured
// against. \@setfontsize reports it when the command being (re)defined is
// \normalsize, the same test that already reports the body leading.
func (e *Engine) doClassNormalsize() {
	if v, ok := e.scanPtArg(); ok && v > 0 {
		e.classNormalsizePt = v
		// The class's \normalsize IS the body size (latex.ltx \set@fontsize: \fontsize
		// then \selectfont). The size option only chose which table the class loaded;
		// a class that restates \normalsize — sn-jnl's \@setfontsize\normalsize
		// {10bp}{12bp} over \LoadClass[11pt]{article} (arxiv.cls:57,160) — overrides
		// it, and the rest of its table is stated against that body. Both sizes are
		// TeX points (the PDF writer scales them by 72/72.27).
		if e.baseFontPt > 0 && math.Abs(v-e.baseFontPt) > 0.02 {
			e.setClassBasePt(v)
		}
	}
}

// doSetFSize implements \gotex@setfsize{size}: \f@size as latex.ltx:11033-11034
// (\set@fontsize) leaves it, the size in points as a bare number whatever unit the
// class wrote — 10bp is 10.03749 — so IEEEtran.cls:1043's \f@size pt reads it. It
// is one unexpandable primitive, not the \@defaultunits\@tempdimb…\strip@pt
// sequence latex.ltx runs, because that sequence is expandable here and a size
// command inside a \markboth or an \edef (LaTeX's are robust) would have its
// size deleted by \remove@to@nnil. A size that is not a dimension is kept as
// written, as before.
//
// The value is read by the engine's own <dimen> scanner (scanDimen, with "pt"
// appended as \@defaultunits does), so it is tex.web §448-458 exactly: the
// fraction is rounded to sp first (round_decimals), then a physical unit goes
// through xn_over_d, and a size past \maxdimen is capped there.
func (e *Engine) doSetFSize() {
	raw := e.expandList(e.grabUndelimited())
	body := raw
	arg := trimSpaces(e.toksToString(raw))
	if _, ok := parsePtArg(arg); ok && startsLikeDimen(arg) {
		toks := append(append([]tok(nil), raw...), stringToToks("pt")...)
		sp := e.evalDimenTokens(toks)
		s := strings.TrimSuffix(formatPt(sp), "pt")
		body = stringToToks(strings.TrimSuffix(s, ".0"))
	}
	e.define("f@size", &meaning{kind: mMacro, body: body}, false)
}

// startsLikeDimen reports whether s begins as a TeX <dimen> does: an optional
// sign, then a digit or a decimal point. It keeps "NaN" and "Inf", which
// strconv reads as numbers, out of the size.
func startsLikeDimen(s string) bool {
	s = strings.TrimLeft(s, "+-")
	return s != "" && (s[0] >= '0' && s[0] <= '9' || s[0] == '.' || s[0] == ',')
}

// scanPtArg reads one brace group, expands it and reads a point value from it.
// The class tables state a size as one of the kernel's number macros (\@xivpt →
// 14.4), so the argument has to be expanded before it can be read.
func (e *Engine) scanPtArg() (float64, bool) {
	return parsePtArg(e.toksToString(e.expandList(e.grabUndelimited())))
}

// parsePtArg reads a size as \set@fontsize does (latex.ltx: \@defaultunits
// \@tempdimb#2pt\relax\nnil): a bare number is points, and an explicit "pt" is
// accepted, so \fontsize{12pt}{14pt} and \fontsize{12}{14} are one size.
//
// \@defaultunits reads a full <dimen>, so any TeX unit is read as that unit and the
// trailing "pt" is discarded: springer's sn-jnl states \@setfontsize\normalsize
// {10bp}{12bp} and \fontsize{17bp}{22.5bp} (arxiv.cls:160,465), which tex.web
// §458 reads as 10.0375pt and 17.06pt. A unit not in tex.web §458's list (and em/ex,
// which depend on a font) is refused rather than misread as points.
func parsePtArg(s string) (float64, bool) {
	s = trimSpaces(s)
	for _, u := range sizeUnits {
		if strings.HasSuffix(s, u.name) {
			v, ok := parseFloatArg(strings.TrimSuffix(s, u.name))
			return v * u.pt, ok
		}
	}
	return parseFloatArg(s)
}

// sizeUnits are the physical units of tex.web §458, as points (§458: 1in = 72.27pt,
// 1bp = 1/72in, 1dd = 1238/1157pt, 1cc = 12dd, 1pc = 12pt, 1sp = 1/65536pt).
var sizeUnits = []struct {
	name string
	pt   float64
}{
	{"pt", 1},
	{"bp", 72.27 / 72},
	{"mm", 72.27 / 25.4},
	{"cm", 72.27 / 2.54},
	{"in", 72.27},
	{"pc", 12},
	{"dd", 1238.0 / 1157},
	{"cc", 12 * 1238.0 / 1157},
	{"sp", 1.0 / 65536},
}
