// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

// Package engine is the core of a pure-Go (CGO=0) TeX engine: a faithful
// re-implementation of TeX's mouth and gullet — category-code tokenization,
// the equivalents table (eqtb) with grouping/scoping, macro definition with
// delimited parameters, and the expansion machinery (\def, \edef, \let,
// \expandafter, \csname, \noexpand, \string, \the, \number, conditionals,
// integer registers). It is the foundation on which the real LaTeX kernel and
// packages will run, gated by TeX's own conformance suite (the TRIP test) — the
// path to functional parity with a TeX distribution, not a subset.
package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// ── category codes & tokens ─────────────────────────────────────────────────

type cat uint8

const (
	catEsc     cat = 0 // \
	catBegin   cat = 1 // {
	catEnd     cat = 2 // }
	catMath    cat = 3 // $
	catAlign   cat = 4 // &
	catEOL     cat = 5 // end of line
	catParam   cat = 6 // #
	catSup     cat = 7 // ^
	catSub     cat = 8 // _
	catIgnore  cat = 9
	catSpace   cat = 10 // space
	catLetter  cat = 11 // a-z A-Z
	catOther   cat = 12 // everything else
	catActive  cat = 13 // ~
	catComment cat = 14 // %
	catInvalid cat = 15
)

// tok is a TeX token: either a control sequence (cs set) or a character with a
// category code. A parameter marker (from a macro parameter text) uses catParam
// with ch = '1'..'9', or ch = '#' for a literal doubled ##.
type tok struct {
	cs    string
	ch    rune
	cat   cat
	cs_   bool // is a control sequence
	noexp bool // \noexpand'd: pass through getXToken unexpanded once
}

func csTok(name string) tok         { return tok{cs: name, cs_: true} }
func chTok(r rune, c cat) tok       { return tok{ch: r, cat: c} }
func (t tok) isCS() bool            { return t.cs_ }
func (t tok) is(r rune, c cat) bool { return !t.cs_ && t.ch == r && t.cat == c }

func (t tok) String() string {
	if t.cs_ {
		return "\\" + t.cs
	}
	return string(t.ch)
}

// ── the engine ──────────────────────────────────────────────────────────────

// Engine holds all TeX state: the input stack, the eqtb (control-sequence
// meanings), integer registers, category codes, the grouping save stack, and
// the \message output buffer.
type Engine struct {
	// pendingScanned counts the visits scanPending has made in this run (verbatim.go).
	pendingScanned int

	// tblr is what \DefTblrTemplate and \SetTblrTemplate changed (see tblr.go).
	tblr tblrStyle

	// input: a stack of token lists (top = most recent), plus the base string.
	lists [][]tok
	// backSlab is where back takes its one-token lists from, a chunk at a time
	// (see back).
	backSlab []tok
	base     []rune
	bpos     int

	catcode [256]cat
	// catHigh holds the catcodes of characters past the table, see catOf.
	catHigh map[rune]cat
	eq      map[string]*meaning

	// source-position tracking (see srcmap.go): where the mouth is reading, so
	// glyphs/boxes can be stamped with their origin line for errors + navigation.
	lineStarts []int // rune offset of each source line's start
	srcPos     int   // rune offset where the current token began
	// expandingCS is the control sequence whose macro is being expanded right now,
	// so a recovery can name it (see noteExtraBrace).
	expandingCS string

	// beamerBands: this document is a beamer talk, whose head/foot geometry bands
	// must be folded into the body because its frame machinery is not run here.
	beamerBands bool
	// shipBands holds \headheight and \headsep as \end{document} found them, inside
	// the document group (see recordShipBands). Pages are assembled after the run,
	// once that group has restored whatever the body assigned locally.
	shipBands map[string]int
	// bodyState is every value the body had assigned locally, as \end{document}
	// found it: the running heads and feet are typeset in it (bodystate.go).
	bodyState []saveItem
	// gobbleRec, when set, receives every token gobbleEnvBody reads, so a picture
	// whose size follows from its body can be measured (pgfbbox.go).
	gobbleRec *[]tok
	// importPath is the directory \import is currently reading from, and importStack
	// the enclosing ones (importpkg.go).
	importPath   string
	readsOutside map[string]int // paths read from outside the document's tree (readaudit.go)
	treeRootOnce string         // the working directory, captured once
	importStack  []string
	// coveringDepth counts the open \pgfsys@begininvisible groups: beamer wraps
	// material an overlay has not reached in them, and while it is positive every
	// glyph set is marked covered (metrics kept, no ink).
	coveringDepth int
	curSrcLine    int // 1-based line of the current token (0 = unknown)
	curSrcCol     int // 0-based column of the current token
	// The four register pools. ⛔ THEIR LENGTH IS NOT THE POOL SIZE — it is how
	// much of the pool has been reached so far, grown on write by growPool and
	// capped at registerPoolSize (registers.go). Anything asking "is this index
	// legal?" must ask registerPoolSize; len() answers "is it stored yet?", and
	// a guard written against len() refuses every register a document has not
	// used, which is most of them.
	count   []int      // \count registers
	dimen   []int      // \dimen registers, in scaled points (1pt = 65536sp)
	skip    []glueSpec // \skip (glue) registers
	box     []*boxNode // \box registers (nil = void)
	mvl     []node     // main vertical list (top-level contributions)
	curFont fontFace   // current font for measuring/rendering characters
	// fontDimens holds \fontdimen<n><font> values a document ASSIGNED, per face.
	// TeX derives the interword glue from three of them — 2 nominal, 3 stretch,
	// 4 shrink (tex.web §433, and the comment block in IEEEtran.cls l.1037-1039
	// says the same) — so an assignment to those must reach the glue or it is a
	// silent no-op. Absent an entry the face's own advance stands, which is where
	// every value comes from until a document says otherwise.
	fontDimens map[fontFace]map[int]int
	baseFont   fontFace // the \normalsize font — glyph source + size reference for scaling
	baseFontPt float64  // \normalsize size in points (the 100% for \large/\small/…)
	// alignDisplay marks the display being placed as an ALIGNMENT (align, gather,
	// multline), which TeX splices into the page rather than contributing through
	// append_to_vlist — see placeAlignmentDisplay.
	alignDisplay bool
	// classNormalsizePt is the size the loaded class states for \normalsize (10,
	// 10.95 or 12 for the standard size1x.clo). A class size table gives every
	// other size in the same points, so this is the 100% they are read against.
	classNormalsizePt float64
	curColor          uint32            // current text colour (0xRRGGBB; 0 = default black)
	colors            map[string]uint32 // \definecolor names → 0xRRGGBB (see color.go)

	// hyperref link styling (see hyperstyle.go). When colorlinks is on the link
	// text is painted in its colour instead of a border box being drawn.
	hyperColorlinks bool          // colorlinks option: colour link text (else leave it black)
	hyperURLColor   uint32        // \url/\href colour when colorlinks is on (hyperref urlcolor)
	hyperLinkColor  uint32        // \hyperlink colour when colorlinks is on (hyperref linkcolor)
	pdfTitle        string        // \hypersetup{pdftitle=…} → PDF /Info /Title
	pdfAuthor       string        // \hypersetup{pdfauthor=…} → PDF /Info /Author
	pdfSubject      string        // \hypersetup{pdfsubject=…} → PDF /Info /Subject
	pdfKeywords     string        // \hypersetup{pdfkeywords=…} → PDF /Info /Keywords
	pdfUseTitle     bool          // \hypersetup{pdfusetitle}: derive title/author from \@title/\@author
	mathR           mathRendererT // lazily-built go-tex/math renderer (see math.go)

	// paragraph-builder state (horizontal mode at top level)
	inPar            bool   // a paragraph is being accumulated
	atDisplay        bool   // the paragraph being ended is cut by a display (\displaywidowpenalty)
	restrictedH      bool   // an \hbox's list is being built (TeX's -hmode); \par does nothing
	parList          []node // the current paragraph's horizontal list
	everypar         []tok  // \everypar hook, fired at each paragraph start
	inEverypar       bool   // guard: do not re-fire \everypar while it is running
	hsize            int    // line width for breaking (sp)
	vsize            int    // page height for the page builder (sp)
	baselineskip     int    // baseline-to-baseline glue (sp)
	baseBaselineskip int    // the single-spaced baseline skip, the 1.0 reference for setspace
	explicitStretch  bool   // an explicit spacing command (setspace / \linespread / \setstretch) ran
	lineskip         int    // minimum interline glue when baselineskip is too small (sp)
	// lineskiplimit is the THRESHOLD that decides which of the two is used
	// (tex.web §679: "if d<line_skip_limit"), not the same thing as lineskip. It is
	// 0pt in plain TeX and LaTeX while \lineskip is 1pt, so conflating them moved
	// the crossover by a point — see interlineGlue.
	lineskiplimit   int
	parindent       int  // width of the indentation box at a paragraph's start (sp)
	prevDepth       int  // \prevdepth for interline glue (ignoreDepth = suppress)
	noIndentNext    bool // the next paragraph starts unindented, once (\@afterheading under \@afterindentfalse)
	suppressParskip bool // skip the next paragraph's \parskip: set after a display (text resumes the SAME paragraph in TeX), cleared by an explicit \par

	hyphExcept    hyphExceptions // \hyphenation{…}: the words a document spells out itself
	hyph          *hyphenator    // a document's own \patterns, if any (nil = none loaded)
	enHyph        *hyphenator    // lazily built cache of the embedded US-English patterns
	hyphenpenalty int            // penalty at a discretionary hyphen
	leftskip      glueSpec       // glue at the left of every line
	rightskip     glueSpec       // glue at the right of every line (fil ⇒ ragged right)
	columnsep     int            // \columnsep: gap between multicols columns AND two-column page columns (sp)
	columnseprule int            // \columnseprule: rule thickness between columns (sp, 0 = none)
	twoColumn     bool           // class/\twocolumn two-column page layout (see twocolumn.go)
	twoColLive    bool           // the class genuinely wants two-column, so \twocolumn/\onecolumn fire without GOTEX_TWOCOLUMN
	revtexReprint bool           // revtex emulation in reprint/journal (two-column) mode: \maketitle switches the body to two columns
	twoColApplied bool           // guard: the column measure has been applied to e.hsize once
	oneColHsize   int            // full-width (one-column) measure, saved when two-column halves e.hsize (sp)
	colRegions    []colRegion    // ordered \onecolumn/\twocolumn regions over the main vertical list (twocolumn.go)
	// landscape* belong to the lscape/pdflscape environment (landscape.go).
	landscapeSpans []landscapeSpan // main-list ranges typeset inside \begin{landscape}
	landscapeDepth int             // open \begin{landscape}, nested ones included
	// the portrait \textwidth while a landscape is open (0 outside one)
	landscapeTextWidth int
	landscapeRot       bool   // pagination is inside a landscape segment: text blocks are rotated
	landscapePDF       bool   // pdflscape or lscape[pdftex] loaded: landscape pages carry /Rotate 90
	landscapeOn        bool   // the segment being paginated sets /Rotate 90
	pageBase           int    // pages already produced by earlier segments (landscape.go)
	classPaperSize     string // paper-size option from \documentclass (a4paper/…); geometry's default when it names none
	// hasClass records that the document declared a \documentclass at all. A
	// document has a PAPER — US letter unless something says otherwise — while a
	// bare snippet run through the engine has none and is sized to its own content
	// (see paperSizePt, and the SVG page in boxrender).
	hasClass bool
	// inBody is set by \document (\begin{document}). Before it, nothing is
	// typeset, so lenient recovery may discard an undefined command's arguments —
	// see skipUndefined.
	inBody bool
	// eso-pic shipout pictures (shippic.go): the preamble's, and the state of one
	// pagination run.
	shipPicPre, shipPicPreOnce, shipPics []pageOverlay
	shipPicEven                          *boxNode // the next picture's even-page variant
	shipPicSeen                          map[int]bool
	shipPicFirst                         bool
	shipPicSeq                           int
	carryPics                            []shipPicNode
	// komaClass records that \documentclass named a KOMA-Script class, whose base
	// size default is 11pt rather than the standard classes' 10pt (see isKomaClass).
	komaClass bool
	// classStarOptions records that the class file of \documentclass calls
	// \ProcessOptions*, which runs the options in the order the document wrote them
	// (memoir.cls:702); setPtsize then keeps the LAST size named, not the largest.
	classStarOptions bool
	// prevBaselineskip is the \baselineskip in force just before the last stretch
	// command changed it, so a group-local \setstretch can restore it.
	prevBaselineskip int
	geom             *geomState // geometry package layout (nil until \usepackage[..]{geometry} or \geometry; see geometry.go)
	geomPkg          *geomSnap  // the layout at \begin{document}, what \restoregeometry returns to (geometry.go)

	// save stack for grouping: each entry restores one eqtb/register/catcode.
	save        []saveItem
	groups      []groupFrame               // one frame per open group, innermost last
	groupFence  int                        // groups up to this depth are not closed by a } or \endgroup (inBoxGroup)
	readStreams [maxReadStreams]readStream // \openin streams
	allocRead   int                        // next \newread stream number
	allocWrite  int                        // next \newwrite stream number

	// resolve is Options.Resolve: a host-supplied source of texmf files, tried
	// after the search path and before the embedded set (see hostTeXFile).
	resolve func(name string) ([]byte, bool)
	jobName string // \jobname: the main input file's base name ("" ⇒ texput)

	out    strings.Builder   // \message output
	shows  strings.Builder   // \showthe output: a diagnostic TeX prints unconditionally
	labels map[string]string // \label → \@currentlabel text, resolved by \ref (two-pass)
	// typed cross-references (see typedrefs.go): recorded beside labels at \label
	// time and carried through the two-pass compile exactly like labels.
	refTypes map[string]string // \label → \@currentreftype, used by \autoref / \cref

	// listings' document-wide options (\lstset) and named styles
	// (\lstdefinestyle). Both were no-op macros, so a document that set its code
	// size once at the top — which is how listings is normally used — had every
	// block set at BODY size. See lstOptionsFor (listings.go).
	lstDefaults string
	lstStyles   map[string]string
	refNames    map[string]string // \label → \@currentlabelname (title), used by \nameref
	// crefNames holds a document's own \crefname/\Crefname, which override
	// cleveref's defaults for one reference type. Nil until a document names one.
	crefNames map[string]crefForm
	// crefThmNames holds the names \newtheorem headings give their environments,
	// a tier below crefNames (see crefFormFor).
	crefThmNames map[string]crefForm
	// crefFormats holds \crefformat / \Crefformat templates, which replace the
	// whole rendering rather than the name (see crefFormatted).
	crefFormats map[string]crefFmt
	// inAppendix is set between \appendix (or \begin{appendices}) and the end of
	// the document: it retargets the section family's reference type (see
	// appendixRefType).
	inAppendix bool
	// cleveref's capitalise / noabbrev package options, which select among the
	// four default naming sets the package ships (see crefFormFor).
	crefCapitalise bool
	crefNoAbbrev   bool
	// \pageref: where in the main vertical list each \label was declared, turned
	// into a page number once the run has finished and carried into the render
	// pass — the same marker→page mechanism the table of contents uses, because
	// a label's page is knowable only after the whole document has been broken
	// into pages.
	// Display-math environments whose \halign-based redefinition by a class was
	// refused, so that the matching \end… half is refused too (see doDef).
	keptNativeEnv map[string]bool

	labelMarks map[string]int // \label → len(mvl) at declaration, this run
	labelPages map[string]int // \label → page number, carried from the aux pass
	err        error

	// BibTeX bibliography (see bibtex.go): which keys were \cite'd/\nocite'd (and
	// their first-citation order), whether \nocite{*} requested every entry, the
	// accepted \bibliographystyle name, and the first-author label per key used by
	// natbib's \citet — carried from the aux pass so a \citet before the
	// \bibliography resolves, exactly like labels.
	citedKeys  map[string]bool
	citeOrder  []string
	nociteAll  bool
	bibStyle   string
	bibAuthor  map[string]string
	bibUnitSeq int // bibunits: how many \putbib have run, to name bu<N>.bbl

	// table of contents (see toc.go): entries recorded as \section/\subsection and
	// \caption run (via the \@tocentry prim), carried from the aux pass into the
	// render pass exactly like labels, and consumed by \tableofcontents /
	// \listoffigures / \listoftables — LaTeX's .toc/.lof/.lot two-pass mechanism.
	tocEntries []tocEntry // recorded during the current run
	tocSource  []tocEntry // entries carried from the aux pass, rendered by \tableofcontents
	// tocShort is the [Short] title of the sectioning command being run, waiting for
	// the \@tocentry that records its heading (toc.go, \gotex@tocshort).
	tocShort *tocEntry
	// tocLongOnly: the class lists the LONG title and ignores [Short] (revtex4-2).
	tocLongOnly bool

	// structure export (see structure.go): the caller's sink, this engine's
	// buffered events, whether they go straight to the sink (NewDocument), and
	// whether the cite being recorded came from \nocite.
	structure       StructureSink
	structureEvents []StructureEvent
	structureDirect bool
	structureNocite bool
	structureMuted  int // inside a contents list, which sets stored titles again
	structureBytes  int // what structureEvents holds, against maxStructureBytes

	// index (see index.go): \makeindex enables collection, \index records entries
	// (carried from the aux pass into the render pass exactly like tocEntries),
	// and \printindex typesets a sorted, grouped index — LaTeX's .idx two-pass.
	indexEnabled bool         // set by \makeindex; when false \index is a no-op
	indexEntries []indexEntry // recorded during the current run
	indexSource  []indexEntry // entries carried from the aux pass, rendered by \printindex

	// footnotes (see footnote.go): a counter, bodies awaiting attachment to the
	// vertical list, and a guard so a footnote's own paragraph build doesn't
	// recursively flush pending footnotes.
	footnoteCounter  int
	pendingFootnotes []*boxNode
	footinsInit      bool // the class kernel installed \skip\footins (see footinsGlue)
	buildingFootnote bool
	levels           []mouthLevel // the input levels below this one (see pushInputLevel)
	noBase           bool         // when true, getNext does not fall through to the base string at fenceAt or below
	fenceAt          int          // the input depth (len(levels)) noBase was raised at; see fenceBase
	lookaheadExpands bool         // expandList runs \@ifstar / \@ifnextchar (a robust command's own body, robust.go)
	// boxLists is the stack of lists being built by buildBoxList, innermost last.
	// Only \lastskip reads it: TeX's "current list" is the box's when one is open.
	boxLists []*[]node
	// internalVertical counts the \vbox/\vtop bodies open right now. It is not
	// bookkeeping for its own sake: buildVBoxList SWAPS e.mvl for the box's list,
	// so while a \vbox is open "the current list is e.mvl" is true of the BOX,
	// and nothing else in the engine can tell that from outer vertical mode. A
	// zero here, with no paragraph and no hbox open, is the only reading of "we
	// are on the page" — which is what \lastbox has to refuse (lastbox.go).
	internalVertical int
	negateNextIf     int // pending \unless prefixes (e-TeX): reverse the next conditional
	allocCnt         int // next free \count register handed out by \newcount
	allocDim         int // next free \dimen register handed out by \newdimen
	// boxMetricDims holds the \dimen registers \height / \depth / \width /
	// \totalheight are bound to inside \raisebox (see bindBoxMetrics).
	boxMetricDims map[string]int
	allocSkp      int // next free \skip register handed out by \newskip
	allocBox      int // next free \box register handed out by \newsavebox

	// token registers (see toks.go): \toks<n> / \newtoks-allocated registers store
	// a token list each. A class's title/mark machinery (amsart's \andify, \toks@,
	// \@temptokena) reads and rewrites them via \the\toks@ and \toks@\expandafter{…}.
	// Stored globally (no group save-stack) — enough for the single-pass title
	// assembly they perform.
	toks      [][]tok
	allocToks int

	// page style (see pagenum.go): the page builder places a centred page number at
	// the foot of each page when pageStyle is not "empty". pageNumStyle formats it.
	pageStyle    string // "plain" ⇒ bottom-centred number; "empty" (default) ⇒ none
	pageNumStyle byte   // page-number format: 'a' arabic (default), 'r'/'R' roman, 'l'/'L' alph
	today        string // \today text (from Options.Date); empty ⇒ \today expands to nothing

	// page background colour (see color.go): \pagecolor fills the page; the drivers
	// paint it behind the content. hasPageColor distinguishes "unset" from black.
	pageColor    uint32
	hasPageColor bool

	// running headers/footers (see fancyhdr.go): with \pagestyle{fancy}, six fields
	// (header/footer × left/centre/right) are typeset at the top and foot of each
	// page. curPageNum is the ordinal being assembled, so \thepage in a field (or in
	// the plain foot number) reflects the real page.
	fancyHF    [6][]tok // 0 hl,1 hc,2 hr,3 fl,4 fc,5 fr
	headRule   int      // \headrulewidth (sp; a rule under the header)
	footRule   int      // \footrulewidth (sp; a rule over the footer)
	curPageNum int      // page ordinal during assembly (0 ⇒ unknown ⇒ 1)

	// folioDelta is what the last \c@page write (pageCounterSetNode) added to a page's
	// ordinal to make its folio; carrySets holds the writes a two-column page lifted
	// out of its columns for assemblePageTopskip to apply.
	folioDelta int
	carrySets  []pageCounterSetNode
	parSets    []pageCounterSetNode // writes made inside a paragraph, listed after it

	// enumitem (see enumitem.go): the last counter value each enumerate nesting
	// level reached, keyed by the kernel suffix (i, ii, …), so a [resume] list can
	// continue from it. Recorded by \@enumitemrec at every \end{enumerate}.
	enumitemLast map[string]int

	// lenient mode (see Options.Lenient): when set, an undefined control sequence
	// is skipped (with its likely argument block) instead of aborting, and its
	// name is tallied here for reporting. nil until the first skip.
	lenient bool
	// badBox tallies the overfull and underfull lines of the paragraphs the
	// document actually got. The breaker has always judged them — hasBadLine
	// decides which pass to run — and nothing ever reported it. See badbox.go.
	badBox badBoxes

	// hyphenChars is \hyphenchar, keyed on the font PROGRAM rather than on a
	// face at a size (see hyphenCharKey): a size switch re-makes the face and
	// would otherwise lose the setting. A program that is absent permits
	// hyphenation; a negative value forbids it outright (tex.web §896). See
	// hyphenchar.go for why this does NOT fall back to \defaulthyphenchar.
	hyphenChars map[any]int

	skippedCS map[string]int

	// kerningIsAFloor is set when a face is used whose kerning this engine cannot
	// fully read: the font puts part of its `kern` feature in GPOS contextual
	// lookups, which the pair query kernSP uses cannot evaluate. Surfaced as
	// Diagnostics.KerningIsAFloor — see noteKerningFloor and #716.
	kerningIsAFloor bool

	// urlPathBound says \path carries url.sty's meaning — set when url or hyperref
	// is loaded and no pgf-family package owns the name already. See bindURLPath.
	urlPathBound bool

	// frenchPunct says babel's french is the language in force: a thin space goes
	// before ; ! ? and a full one before :. See babel.go.
	frenchPunct bool
	// fontSubst records the text-font packages the document asked for, by package
	// name -> the face it wanted. The engine sets one built-in face, so each of
	// these is a silent substitution of a DIFFERENT WIDTH — see fontsubst.go.
	fontSubst map[string]string
	// inPkg is set while the mouth is reading a class or package body (see
	// pushPackageLevel): the one place lenient recovery may discard tokens.
	inPkg bool

	// undefinedEnvs tallies \begin{env} occurrences whose environment control
	// sequence (\env) was undefined at \begin time — before \csname coerces it to
	// \relax and swallows it silently. Kept separate from skippedCS because an
	// undefined ENVIRONMENT never surfaces as an undefined command (see doCheckEnv,
	// the \gotex@checkenv hook wired into \begin). nil until the first undefined env.
	undefinedEnvs map[string]int
	// mathDropped tallies equations the go-tex/math layer refused (an unknown math
	// command or an unrecoverable math error), keyed the same as their skippedCS
	// entry so Diagnostics can lift math drops out of the text-mode Skipped tally
	// into their own MathDropped view. nil until the first math drop. See
	// recordMathSkip; the raw entries also remain in skippedCS for SkippedCommands.
	mathDropped map[string]int

	// mathFlatten is set only while flattenMathBody runs a macro body through the
	// gullet, and suspends the expansion of a font or size switch there.
	mathFlatten bool
	// figuresDropped tallies \includegraphics calls whose FILE could not be loaded,
	// keyed by cause (see figureDropReason). Separate from skippedCS because the
	// command is defined and ran — it reserved a placeholder box — so reporting it
	// as an undefined command names the wrong thing entirely. nil until the first
	// figure is dropped.
	figuresDropped map[string]int
	// fontErrors are the errors a real TeX raises loading a font at the size the
	// document asked for (see checkFontSize), in order. nil until the first.
	fontErrors []string
	// graphicsPaths is \graphicspath{{dir1/}{dir2/}}: the directories a relative
	// \includegraphics name is also looked up in (graphics.sty \Ginput@path).
	graphicsPaths []string

	// filesMissing tallies files the document NAMES and that were not shipped with
	// it, keyed by the command that asked for one. See recordMissingFile.
	filesMissing map[string]int

	// regExhausted tallies register allocations refused because that pool is
	// full, by kind (\count, \dimen, \skip, \box, \toks). See
	// noteRegisterExhausted and Diagnostics.RegistersExhausted (#788).
	regExhausted map[string]int

	// regBadIndex tallies register accesses whose index cannot exist in any pool
	// (negative, or at least registerPoolSize), by kind. A merely unwritten
	// register is NOT one of these. See noteBadRegisterIndex and
	// Diagnostics.RegistersOutOfRange.
	regBadIndex map[string]int

	// alignAbandoned tallies alignments dropped whole because the mandatory brace
	// was not found, keyed by the primitive. See scanLeftBrace.
	alignAbandoned map[string]int
	// align is the \halign entry being read live, nil outside one. See alignCtx.
	align *alignCtx

	// sfcode is \sfcode, the space-factor code per character: only what a document
	// assigned, with defaultSfcode supplying the rest. spaceFactor is TeX's
	// space_factor, updated after every character set. See spacefactor.go.
	sfcode      map[rune]int
	spaceFactor int

	// class/package loading (see packages.go): the stack of files being \input as
	// classes/packages (each restores @'s catcode when done), the loaded registry,
	// options queued by \PassOptionsTo*, and a depth that makes loading tolerant of
	// commands the engine lacks (so a real .cls contributes what it can).
	loadStack      []loadFrame
	loadDepth      int
	loadedPackages map[string]bool
	passedOptions  map[string][]string
	lccode         map[rune]int // \lccode: what \lowercase maps a character to
	uccode         map[rune]int // \uccode: what \uppercase maps a character to
	afterGroup     [][]tok      // \aftergroup tokens, one list per open group
	xpEnvArgs      [][][]tok    // xparse \NewDocumentEnvironment arguments, one frame per open such environment

	// runaway guard: a bound on macro expansion so a pathological input (an
	// infinite \def loop, or a tolerantly-skipped arg-consuming command that
	// leaves a self-referential token behind) cannot hang. steps counts
	// expansions; runaway trips when steps or the input-stack depth exceed their
	// limits, stopping the loop (partial output in tolerant mode, an error in
	// strict mode).
	steps     int
	stepLimit int // absolute expansion ceiling (New sets maxExpandSteps; tests may lower it)
	runaway   bool
	// endlineReg is the \count register \endlinechar is bound to (see
	// loadTeXParams), cached because the mouth reads it at every line end.
	endlineReg int
	// hangIndentReg is the \dimen register \hangindent landed on, cached the same
	// way endlineReg is, so the write path can recognise an assignment to it
	// without a map lookup per dimension set. -1 when the parameter is not
	// bound — and -1 rather than 0 ON PURPOSE: register 0 is a real register
	// somebody else holds, so a zero default would report every assignment to it
	// as a dropped hanging indent. See noteDroppedShape.
	hangIndentReg int
	// parShape is \parshape's (indent, width) list, in POINTS, empty when no
	// shape is set. It is not a register: tex.web keeps it in par_shape_loc as a
	// shape_ref (:4732), outside the dimension registers, and so does this.
	//
	// ⭐ It TAKES PRECEDENCE over \hangindent (:16706), and normalParagraph
	// clears it at every \par (:20760) like the other three shape parameters.
	parShape []Shape
	// escapeReg is the \count register \escapechar is bound to; read every time a
	// control-sequence name is printed (see escapeStr).
	escapeReg int
	// condOpen counts the conditionals whose \else/\fi is still to come, and
	// condMarks records that count at the start of each conditional-operand scan.
	// Together they decide when TeX's "insert \relax" rule applies — see
	// insertRelax in primitives.go.
	condOpen    int
	condPending int
	condMarks   []int

	// argRunaway: set when a delimited macro-argument scan reaches the end of the
	// file that began it without finding its delimiter (a TeX "Runaway argument").
	// matchParams stops grabbing and expandMacro abandons the call, pushing the
	// consumed tokens back so the rest of the file (and the document after it)
	// processes normally instead of being swallowed.
	argRunaway bool
	// argMissing: set by matchParams when, while math source is being flattened, an
	// undelimited argument would start at expandList's sentinel: the list ends before
	// the call does. expandMacro then puts back what it read of the arguments, and
	// its caller, which holds the macro token, leaves that token unexpanded. Each
	// matchParams clears it first, so it speaks of the last call only.
	argMissing    bool
	runawayArgs   int            // macro calls abandoned by a \par in an argument (tex.web §392)
	runawayMacros map[string]int // …and which macro each abandoned call was reading for
	// pkgRequested is every package name \usepackage asked for, whether or not a
	// .sty was found. An emulated package has no file to record itself.
	pkgRequested map[string]bool
	// pkgNoSty is the subset of pkgRequested for which no .sty could be resolved and
	// that the engine does not take over wholesale (emulateOnly): the packages a
	// document asked for and that were never read.
	pkgNoSty map[string]bool

	// tight-loop guard: TeX-style "no forward progress" detection. A pathological
	// loop (a self-referential macro, or a peeking idiom the kernel helpers
	// approximate imperfectly — e.g. amsart's \newtheorem…[section]) churns
	// expansion on the input stack while the mouth consumes NO new base input, so
	// e.bpos stays put. We count expansion steps taken with e.bpos unmoved and trip
	// the guard once that no-progress run exceeds tightLimit — catching such loops
	// in a fraction of a second, far below the coarse absolute ceiling. A legitimate
	// document (however large) keeps reading base input, which advances e.bpos and
	// resets the counter, so it never false-trips. e.bpos is monotonic within a Run
	// (Run resets it to 0; class/package loading splices file bodies into e.base at
	// e.bpos and scanning advances through them), which makes it a sound progress
	// signal even while a heavy .cls is loading.
	afterToken       *tok     // token saved by \afterassignment, inserted after the next one
	marks            marks    // what \topmark/\firstmark/\botmark report for the page being shipped
	expandDepth      int      // >0 while an isolated expansion (\edef/\message) is running
	lookahead        int      // >0 inside a scan that may back its tokens out (see getXToken)
	textWidth        int      // \textwidth's own value; 0 until a class states it (see setTextWidth)
	columnWidth      int      // \columnwidth's own value; 0 until something states it (see setColumnWidth)
	lineWidth        int      // \linewidth's own value; 0 reads as \hsize (see lineWidthValue)
	trace            []string // names of the last expansions, for the runaway report (GOTEX_TRACE)
	traceHead        []string // and the first ones since the input last moved forward
	literalActive    bool     // suppress active-char expansion: a file name reads ~ (and any active char) as a literal character, not the \nobreakspace tie
	pendingProtected bool     // a \protected prefix waiting for the \def it applies to
	// outStream holds the text \write has sent to each open \openout stream, and
	// outName the file name that stream was opened with. On \closeout the text
	// becomes an entry in writtenFile, which findTeXFile consults before the disk —
	// so a file the document WROTE can be \input back, which is how beamer renders a
	// [fragile] frame (see doOpenout).
	outStream       map[int]*strings.Builder
	outName         map[int]string
	writtenFile     map[string]string
	pendingLong     bool   // a \long prefix is waiting for the \def it applies to
	scanningNonLong bool   // arguments being read for a macro that is NOT \long (§392)
	progBpos        int    // e.bpos at the last observed forward progress
	noProgSteps     int    // expansion steps since e.bpos last advanced
	noProgPeak      int    // the longest such run this compile, for Diagnostics
	tripCeiling     string // which ceiling stopped the compile: "" until one does
	tightLimit      int    // no-progress ceiling (New sets tightLoopSteps; tests may adjust)
	// The token-churn guard (see churnCheckpoint). The step counters above tally
	// EXPANSIONS, and a loop can do unbounded work between two of them: one turn of
	// \def\a{\csname <2000 letters>\endcsname\a}\a reads 2000 tokens for 2 steps,
	// so the no-progress ceiling takes a thousand times longer to fire than it was
	// sized for. These count TOKENS instead, at the one place every token read from
	// a pending list passes through (getNextRaw). int64 so a long render on a 32-bit
	// target cannot wrap them.
	popped    int64           // tokens taken from the pending lists this Run
	churnBase int64           // popped when the mouth last read a token from its character buffer
	churnPeak int64           // the longest run of list tokens with no buffer token between, for Diagnostics
	nextCheck int64           // popped value at which getNextRaw next calls churnCheckpoint
	ctx       context.Context // Options.Context; nil = no deadline
}

const (
	maxExpandSteps = 60_000_000 // absolute expansion ceiling; a large real document stays well under it
	// maxExpandStepsHeavy is that ceiling for a program that RENDERS documents,
	// where the sentence above is not true.
	//
	// ⛔ MEASURED, on arXiv 2405.11065 with the real pgf sources (two tikzDevice
	// figures of ~489 KB each, R's output): the paper takes 106_315_622 expansion
	// steps. Against the 60M ceiling above it was cut off at 7 pages of 18 and
	// reported as a possible loop. Its longest run reading NO new input is
	// 3_117_166 — six times under the no-progress ceiling of 20M, which it
	// therefore never approached. That is why raising THAT ceiling twentyfold
	// changed nothing (go-tex/engine#360), and it is the evidence that the
	// document never looped: it advanced the whole way, it is simply enormous.
	//
	// 600M leaves this paper a factor of 5.6, which the corpus needs: #410 lists
	// a 333-page paper losing 232 pages on this same path, and it will want more
	// than 106M. Measuring that one is the next step, named in the pull request
	// rather than guessed at here.
	//
	// ⚠ THE COST IS REAL AND IT IS NOT A HANG. A document whose input keeps
	// advancing may now spend 600M steps before it aborts — minutes, where 60M
	// was tens of seconds. What it is NOT is slower loop detection: a loop stops
	// at the no-progress ceiling in under half a second whatever this is set to,
	// which TestALoopIsStillCaughtByTheNoProgressCeilingAtShippedLimits holds.
	maxExpandStepsHeavy = 600_000_000
	maxInputDepth       = 200_000 // input-stack depth ceiling (catches immediate left-recursion)
	// maxParNodes bounds the material ONE paragraph may hold. The step and depth
	// ceilings above count expansion; they do not count what the expansion
	// PRODUCES, so a document whose macros nest ten deep and ten wide — the
	// "billion laughs" shape — asks for 10^10 characters while taking few steps
	// and keeping a shallow stack. Measured on this engine before the ceiling: the
	// run reached 15.96 GB of resident memory in 30 seconds and was still
	// growing, with no guard due to fire. The reference engine stops: tectonic
	// fails the same file in 14.5 s at 4.3 GB with TeX's own capacity error, which
	// is the behaviour to match — a bounded failure, not an unbounded one.
	//
	// THE NUMBER IS MEASURED, not chosen. Instrumenting the engine to record the
	// largest paragraph it builds, over all 154 papers of the fidelity corpus:
	//
	//	largest    8_881 nodes   (2308.07586)
	//	then       6_142, 5_937, 4_984, 4_921
	//	median     1_476
	//
	// So 200_000 is twenty-two times the largest paragraph any real document in
	// the corpus builds, and three orders of magnitude below what the attack
	// wants. A first version used 5_000_000 — bounded, and still 1.6 GB and
	// minutes of work, because the cost of the paragraph is superlinear in its
	// size: at 10_000 the same file returns in 5 seconds and 28 MB.
	maxParNodes = 200_000
	// maxTokenList bounds the material ONE replacement text may hold. maxParNodes
	// above counts what expansion puts on a PAGE; this counts what it puts in a
	// MACRO, and the two are different surfaces: \edef\boom{…} never builds a
	// paragraph, so the same "billion laughs" expansion routed into a macro body
	// passed the paragraph ceiling untouched. Measured on a paired witness, the
	// same source bytes differing only in the last line:
	//
	//	the expansion TYPESET      94 MB   0.06 s   maxParNodes fires
	//	the same in an \edef     5072 MB   1.66 s   nothing fires
	//
	// The reference stops both. tectonic fails the \edef form in 0.10 s at 236 MB
	// with "TeX capacity exceeded, sorry [main memory size=5000000]", so this is a
	// divergence to close rather than a comfort to add.
	//
	// THE NUMBER IS MEASURED, not chosen. Instrumenting expandList to record the
	// largest replacement text it builds, over all 154 papers of the fidelity
	// corpus, none unread:
	//
	//	largest    2_999 tokens   (2310.11517)
	//	then       2_676, 2_220, 2_153, 1_925
	//	median       414
	//
	// So 1_000_000 is 333 times the largest replacement text any real document in
	// the corpus builds, and 67 times below what the attack wants. The multiple is
	// larger than maxParNodes's 22 because the costs differ: a paragraph's cost is
	// superlinear in its size, a token list's is linear — a million tokens is tens
	// of megabytes, bounded and uninteresting. For scale, TeX's own main_memory is
	// 5_000_000 words, so this is the conservative end of the same range.
	maxTokenList = 1_000_000
	// maxControlSequences bounds HOW MANY control sequences may exist. maxParNodes
	// counts what expansion puts on a page and maxTokenList what it puts in one
	// macro; this counts how many macros there are, and it is a third surface that
	// neither of the other two can see. A loop that defines a new, SMALL macro per
	// turn builds no paragraph and no long replacement text:
	//
	//	\loop\advance\n by1 \expandafter\def\csname c\the\n\endcsname{y}\repeat
	//
	// Measured on that witness, twenty million turns: 9_713 MB in 6.15 s before
	// the expansion ceiling finally stopped it, and 12_430 MB with longer names.
	// The ceiling that fired is maxExpandSteps, which is 60 million steps away —
	// far too late to keep the memory bounded.
	//
	// THE NUMBER IS MEASURED, twice over. What real documents use: a bare engine
	// holds 623 control sequences and 1_948 after LoadLaTeX; a \documentclass{book}
	// with amsmath, amssymb, amsthm, graphicx, xcolor, hyperref, listings and
	// booktabs reaches 2_065, and tikz+pgfplots, beamer, and acmart with eight more
	// packages all land between 2_036 and 2_045. Nothing real goes near.
	//
	// And what each candidate ceiling actually bounds, on the witness above:
	//
	//	ceiling    short names   1024-char names
	//	500_000       1_066 MB          1_848 MB
	//	200_000         450 MB            736 MB
	//	100_000         231 MB            420 MB
	//	 50_000         130 MB            209 MB
	//
	// 100_000 is 48 times the heaviest real document and bounds the table at a few
	// hundred megabytes. It is deliberately ABOVE TeX's own hash_size of 65_536 —
	// which raises "TeX capacity exceeded, sorry [hash size=…]" — so a document the
	// reference accepts is never refused here, where 50_000 would have been below
	// it and could refuse one.
	maxControlSequences = 100_000
	// tightLoopSteps is the no-progress ceiling: expansion steps taken with no new
	// base input consumed. A non-terminating expansion churns the input stack
	// without ever reading further, so it hits this in a fraction of a second,
	// while a document that keeps consuming its own source resets the counter
	// long before.
	tightLoopSteps = 2_000_000
	// tightLoopStepsHeavy is the ceiling a program that renders whole documents
	// should ask for through Options.NoProgressLimit. Two million is too tight
	// for a real package: pgfplots needs between three and four million such
	// steps — measured by bisection — both to load and to draw, so it tripped the
	// guard and the document stopped there.
	//
	// The ceiling looks like a cost and is not. An arXiv paper that loads
	// pgfplots rendered 1 page holding a single glyph and no vector paths at all,
	// in 2 seconds; with the ceiling raised it renders 6 pages, 12752 glyphs and
	// 2735 vector paths. The old two seconds were not speed, they were the engine
	// giving up before the document began.
	//
	// It is not the default because the cost is real where the guard is what is
	// under test: a genuine loop takes ten times as long to abort, which on a CI
	// runner turned a nine-minute suite into a failing one. A caller that renders
	// documents wants the headroom; a caller that exercises the guard wants it
	// tight.
	tightLoopStepsHeavy = 20_000_000
	maxArgToks          = 2_000_000 // single-argument ceiling: a runaway argument (TeX §338) is aborted here
)

// tolerant reports whether an unimplemented construct should be skipped rather
// than aborting: either the caller asked for lenient mode, or a class/package file
// is being loaded (a real .cls/.sty always loads best-effort).
func (e *Engine) tolerant() bool { return e.lenient || e.loadDepth > 0 }

type mkind uint8

const (
	mMacro mkind = iota
	mPrim
	mLetChar  // \let to a character token
	mCharDef  // \chardef
	mCountRef // \countdef / \newcount — an alias for a \count register (code = index)
	mDimenRef // \dimendef / \newdimen — an alias for a \dimen register (code = index)
	mSkipRef  // \skipdef / \newskip — an alias for a \skip register (code = index)
	mToksRef  // \toksdef / \newtoks — an alias for a \toks register (code = index)
	mBoxRef   // \newsavebox — an alias for a \box register (code = index)
	mFont     // a font-switching control sequence defined by \font
	mUndef
)

type meaning struct {
	kind   mkind
	params []tok // macro parameter text
	body   []tok // macro replacement text
	// bodyPlain memoises whether body contains no parameter token, so a macro with
	// no parameters can be pushed WITHOUT copying: a pushed list is read-only (see
	// getNext, which consumes it by re-slicing, and back, which pushes a fresh
	// slice). 0 = not yet examined, 1 = plain, 2 = contains a parameter.
	bodyPlain int8

	// optArg marks a LaTeX-style macro whose first parameter is optional: at call
	// time #1 is taken from a bracketed [..] argument if one is present, otherwise
	// from optDefault. The remaining params[1:] are grabbed as usual.
	optArg     bool
	optDefault []tok
	prim       func(e *Engine)
	name       string // primitive name (for \meaning/\string)
	// xpSpecs is the argument specification of an xparse document command
	// (\NewDocumentCommand and friends). Such a command is bound to a STOMACH
	// primitive — a real one is \protected — so the maths layer's string-level
	// expansion, which only ever looked at mMacro, could not reach it and every
	// \NewDocumentCommand macro arrived in a formula as a bare name. Keeping the
	// specification and the body HERE, beside the closure that also captures them,
	// lets expandMacroInMathSource serve the cases it can serve exactly.
	// Measured: 99 census triggers, 1193 equations (go-tex/engine#496).
	//
	// ⛔ xpDoc is a separate flag and not "xpSpecs != nil", because an EMPTY
	// specification — \NewDocumentCommand \dist {} {…}, a command with no arguments —
	// gives a nil slice. Keying on the slice made the one case worth most (37 of the 99
	// triggers, 293 equations) indistinguishable from "not an xparse command at all",
	// and the fix silently did nothing until this flag replaced the test.
	xpDoc   bool
	xpSpecs []xpArg
	ch      rune // let-char / chardef code
	cat     cat
	code    int
	// protected marks a \protected macro. TeX expands such a macro when it is
	// executed but NOT inside an isolated expansion (\edef, \message, \write,
	// \special), which is how a macro survives being written into a token list
	// and runs later instead. See doProtected.
	protected bool
	// long marks a \long macro: one whose arguments may contain \par. tex.web keeps
	// it in the macro's own command code (§4209-4212: call / long_call), reads it back
	// at every call (§391: long_state := eq_type(cur_cs)) and refuses a \par in an
	// argument when it is absent (§392). It is part of the meaning, so \ifx separates
	// \long\def\a{} from \def\a{} and \meaning prints it.
	long bool
	// mathChar marks a \mathchardef constant (as against \chardef): the two read as
	// the same integer but are different meanings to \ifx and \meaning.
	mathChar bool
	font     fontFace // mFont: the font this cs selects
}

type saveItem struct {
	kind    int // 0=eqtb 1=count 2=catcode 3=dimen 4=skip 5=font 6=leftskip 7=rightskip 10=box 11..14=engine dimen params
	name    string
	old     *meaning
	idx     int
	oldi    int
	oldc    cat
	oldd    int
	oldg    glueSpec
	oldf    fontFace
	oldtoks []tok
	oldbox  *boxNode
	oldshp  []Shape
}

// New builds an engine with TeX's default category codes and primitives loaded.
func New() *Engine {
	// ⚠ registerBaseSize, not a literal 256: `toks` is grown by setToks like the
	// other four pools, and a second spelling of the base size is a second place
	// for it to drift (#849, and #844's own lesson about a bound duplicated per
	// site).
	e := &Engine{eq: map[string]*meaning{}, allocCnt: 10, allocDim: 10, allocSkp: 10, allocBox: 10, allocToks: 10, toks: make([][]tok, registerBaseSize)} // allocators start at 10
	// The pools start at TeX82's width and grow from there (registers.go), so a
	// document that never names a high register costs what it always did.
	e.count = make([]int, registerBaseSize)
	e.dimen = make([]int, registerBaseSize)
	e.skip = make([]glueSpec, registerBaseSize)
	e.box = make([]*boxNode, registerBaseSize)
	e.lccode = map[rune]int{}
	e.uccode = map[rune]int{}
	e.hsize = ptToSP(6.5 * 7227.0 / 100.0) // plain TeX \hsize = 6.5in
	e.vsize = ptToSP(8.9 * 7227.0 / 100.0) // plain TeX \vsize = 8.9in
	e.baselineskip = 12 * unity            // 12pt
	e.baseBaselineskip = e.baselineskip    // setspace 1.0 ref
	e.lineskip = unity                     // 1pt
	e.parindent = 20 * unity               // plain TeX \parindent = 20pt
	e.columnsep = 10 * unity               // LaTeX \columnsep = 10pt (\columnseprule defaults to 0)
	e.hyphenpenalty = 50                   // plain TeX \hyphenpenalty
	e.prevDepth = ignoreDepth
	e.stepLimit = maxExpandSteps // absolute runaway-expansion ceiling (tests may lower it)
	e.tightLimit = tightLoopSteps
	e.pageStyle = "empty"       // no page number until \pagestyle{plain}/\pagenumbering
	e.pageNumStyle = 'a'        // arabic page numbers by default
	e.hyperURLColor = 0xFF00FF  // hyperref default urlcolor (magenta) — used once colorlinks is on
	e.hyperLinkColor = 0xFF0000 // hyperref default linkcolor (red)
	for i := range e.catcode {
		e.catcode[i] = catOther
	}
	for c := 'a'; c <= 'z'; c++ {
		e.catcode[c] = catLetter
	}
	for c := 'A'; c <= 'Z'; c++ {
		e.catcode[c] = catLetter
	}
	// space_factor starts at 1000, as TeX starts every horizontal list (§1034).
	e.spaceFactor = 1000
	e.catcode['\\'] = catEsc
	e.catcode['{'] = catBegin
	e.catcode['}'] = catEnd
	e.catcode['$'] = catMath
	e.catcode['&'] = catAlign
	// Carriage return is TeX's end-of-line character: TeX turns the end of every
	// input line into char 13 and gives it catcode 5. This engine reads a line
	// ending as \n instead (see normalizeEOL), and mouthChar turns it into
	// \endlinechar — 13 — so char 13's catcode is what actually governs the end of
	// a line here too, and a package asking `\catcode`\^^M=12` (beamer does, to
	// read a line verbatim) changes the thing that is really consulted.
	e.catcode['\r'] = catEOL
	// ⛔⛔ Char 10 is catcode 12, "other", as INITEX leaves it (tex.web §232 gives
	// catcode 5 to \r ALONE). It used to be catEOL here, which cost nothing for
	// line endings — mouthChar never hands char 10 to the catcode table, it hands
	// \endlinechar — and broke ^^J, the only way a document can write char 10:
	//
	//	\the\catcode`\^^J    tectonic 12    this engine 5
	//
	// A ^^J followed by the source's own newline was then TWO ends of line, which
	// is \par, and a \par inside a macro argument abandons the call (§392). So
	// fancyhdr's \@fancywarning{… ^^J … ^^J …} — a warning whose text spans lines,
	// which is how warnings are written — lost its call and left its PROSE in the
	// input, typeset onto the page. Two corpus papers carried it onto page 1
	// (go-tex/engine#607).
	e.catcode['\n'] = catOther
	e.catcode['#'] = catParam
	e.catcode['^'] = catSup
	e.catcode['_'] = catSub
	e.catcode[' '] = catSpace
	e.catcode['\t'] = catSpace
	e.catcode['~'] = catActive
	e.catcode['%'] = catComment
	e.loadPrimitives()
	e.loadMore()
	e.loadClassPrims()
	e.loadToksPrims()
	e.loadAMSPrims()
	e.loadIfthen()
	return e
}

// Run tokenizes src as the base input and processes it to completion, returning
// the accumulated \message output.
func (e *Engine) Run(src string) (string, error) {
	e.base = []rune(src)
	e.bpos = 0
	e.progBpos = 0    // fresh document: reset the no-progress guard
	e.noProgSteps = 0 // (e.bpos is monotonic within a Run, so this is a clean baseline)
	e.levels = nil    // fresh document: no file is open
	e.afterGroup = nil
	e.pendingScanned = 0                         // the budget is per run, not per engine
	e.popped, e.churnBase, e.nextCheck = 0, 0, 0 // nextCheck 0: the first list token checks the context
	e.buildLineStarts()
	e.mainLoop()
	return e.out.String(), e.err
}

// ── input & tokenization ────────────────────────────────────────────────────

// push puts a token list on the input stack (read before the base input).
func (e *Engine) push(ts []tok) {
	if len(ts) == 0 {
		return
	}
	e.lists = append(e.lists, ts)
}

// getNext returns the next raw token (no expansion), or ok=false at end.
//
// It reads the pending token lists first, then the current input LEVEL's character
// buffer, and when that runs out it pops back to the level underneath (tex.web §537
// end_file_reading). The pop is what makes a file a level of its own: the file is
// finished before whatever was being read when it was opened resumes.
func (e *Engine) getNext() (tok, bool) {
	if e.align == nil {
		return e.getNextRaw()
	}
	return e.getNextAligned()
}

// getNextRaw is getNext without the alignment bookkeeping of getNextAligned.
func (e *Engine) getNextRaw() (tok, bool) {
	for {
		for len(e.lists) > 0 {
			top := e.lists[len(e.lists)-1]
			if len(top) == 0 {
				e.lists = e.lists[:len(e.lists)-1]
				continue
			}
			t := top[0]
			if rest := top[1:]; len(rest) == 0 {
				e.lists = e.lists[:len(e.lists)-1] // drop the drained list eagerly so
			} else { //                              len(e.lists) reflects real nesting
				e.lists[len(e.lists)-1] = rest
			}
			// One add and one compare on the hot path: churnCheckpoint folds both
			// the churn ceiling and the context poll into the next value to watch.
			e.popped++
			if e.popped >= e.nextCheck && e.churnCheckpoint() {
				return tok{}, false
			}
			return t, true
		}
		if e.baseFenced() {
			return tok{}, false
		}
		if t, ok := e.scan(); ok {
			return t, true
		}
		if !e.popInputLevel() {
			return tok{}, false
		}
	}
}

// back pushes a single token back onto the input.
func (e *Engine) back(t tok) {
	if e.align != nil {
		e.align.unread(t)
	}
	// Every scanner that looks one token ahead (optional spaces, signs, =,
	// keywords) comes through here, so a fresh one-element slice per call was
	// a third of a list-heavy document's allocations. The lists are carved
	// from a shared chunk instead; the capacity of each is capped at 1, so an
	// append to one copies and never writes into its neighbour.
	if len(e.backSlab) == 0 {
		e.backSlab = make([]tok, backSlabSize)
	}
	l := e.backSlab[0:1:1]
	l[0] = t
	e.backSlab = e.backSlab[1:]
	e.lists = append(e.lists, l)
}

// backSlabSize is how many one-token lists back carves from one allocation.
// A chunk stays alive while any of its lists is on the input, so it is kept
// small.
const backSlabSize = 64

// scan reads the next token from the base string using current catcodes.
func (e *Engine) scan() (tok, bool) {
	// The mouth turning to its character buffer closes the churn run: the buffer
	// is finite, so a loop cannot keep coming back to it. Branchless on purpose —
	// this runs once per source token.
	e.churnPeak = max(e.churnPeak, e.popped-e.churnBase)
	e.churnBase = e.popped
	for e.bpos < len(e.base) {
		start := e.bpos
		r, after, have := e.mouthChar(e.bpos)
		if !have {
			e.bpos = after // \endlinechar is out of range: this line end is nothing
			continue
		}
		c := e.catOf(r)
		switch c {
		case catEsc:
			e.setSrcPos(start)
			e.bpos = after
			return e.scanCS(), true
		case catComment:
			// A comment runs to the end of the line. In TeX the terminating
			// end-of-line is consumed by the comment — it produces NO interword
			// space — and the next line begins in state N, where leading spaces
			// are ignored. So `\def\x#1%⏎   {…}` defines an UNDELIMITED macro
			// (the `%` is exactly what suppresses the space that the line break
			// would otherwise leave in the parameter text), and `foo%⏎bar` joins
			// as `foobar`. A following blank line still breaks the paragraph.
			e.setSrcPos(start)
			for e.bpos < len(e.base) && e.base[e.bpos] != '\n' {
				e.bpos++
			}
			// tex.web §350: a comment is <Finish line, goto switch>, i.e.
			// loc := limit+1 — PAST the \endlinechar the line carries (§362 puts it
			// at buffer[limit]). The line's end is therefore discarded with the rest
			// of the line, positionally, WHATEVER its catcode.
			//
			// Stopping on the end-of-line and letting the next scan classify it was
			// invisible while \catcode`\^^M was 5 — the loop below swallowed it as
			// an end-of-line anyway. It stopped being invisible the moment a package
			// changed that catcode: beamer reads a line verbatim under
			// \catcode`\^^M=12, and every %-terminated line inside that group then
			// left a category-12 character to be TYPESET.
			//
			// The line's own end is consumed here and NOT counted below, so the
			// blank-line test keeps its meaning: one further end-of-line after the
			// comment is an empty line, which TeX turns into \par (§347,
			// new_line+car_ret).
			if e.bpos < len(e.base) {
				e.bpos++
			}
			newlines := 0
			for e.bpos < len(e.base) {
				rr, nx, ok := e.mouthChar(e.bpos)
				if !ok {
					e.bpos = nx
					continue
				}
				cc := e.catOf(rr)
				if cc == catEOL {
					newlines++
					e.bpos = nx
					continue
				}
				if cc == catSpace {
					e.bpos = nx
					continue
				}
				break
			}
			if newlines >= 1 {
				return csTok("par"), true
			}
		case catSpace, catEOL:
			e.setSrcPos(start)
			// Collapse a run of spaces and line-endings into one token. A single
			// line-ending is interword space; two or more (a blank line) is a
			// paragraph break, which TeX turns into \par.
			newlines := 0
			if c == catEOL {
				newlines++
			}
			e.bpos = after
			for e.bpos < len(e.base) {
				rr, nx, ok := e.mouthChar(e.bpos)
				if !ok {
					e.bpos = nx
					continue
				}
				cc := e.catOf(rr)
				if cc != catSpace && cc != catEOL {
					break
				}
				if cc == catEOL {
					newlines++
				}
				e.bpos = nx
			}
			if newlines >= 2 {
				// A blank line is \par. In TeX the end-of-line that first LEAVES the
				// text (mid-line, state M) is a space; only the following blank line
				// is \par — so content immediately before the break yields
				// "<space>\par", not a bare \par. A macro whose parameter text is
				// delimited by " \par" (a real LaTeX idiom — sn-jnl's
				// \abstract#1 \par, and others) matches its delimiter ONLY when that
				// space is present; without it the scan runs past the intended end
				// and swallows the rest of the document. Emit the space before the
				// \par when the run began after content on the line (not at a fresh
				// line start, where TeX is in state N and \par stands alone).
				if start > 0 && e.catOf(e.base[start-1]) != catEOL {
					e.push([]tok{csTok("par")})
					return chTok(' ', catSpace), true
				}
				return csTok("par"), true
			}
			return chTok(' ', catSpace), true
		case catIgnore:
			e.bpos = after
		default:
			e.setSrcPos(start)
			e.bpos = after
			return chTok(r, c), true
		}
	}
	return tok{}, false
}

func (e *Engine) catOf(r rune) cat {
	if r < 256 {
		return e.catcode[r]
	}
	// Past the table, every character is `other` (11 for none) unless a document has
	// said otherwise: \DeclareUnicodeCharacter makes its character active, and XeTeX
	// lets \catcode address any code point (tex.web's 256 is a Knuth-era limit).
	if c, ok := e.catHigh[r]; ok {
		return c
	}
	return catOther
}

// catValue is \the\catcode n for any n a document can write: a number outside the
// code points reads as `other`, which is what a character without a declaration is.
func (e *Engine) catValue(n int) int {
	if n < 0 || n > 0x10FFFF {
		return int(catOther)
	}
	return int(e.catOf(rune(n)))
}

// setHighCat records the catcode of a character the 256-entry table cannot hold.
// `other` is the default, so it is stored as absence and the map stays the size of
// what a document declared.
func (e *Engine) setHighCat(r rune, c cat) {
	if c == catOther {
		delete(e.catHigh, r)
		return
	}
	if e.catHigh == nil {
		e.catHigh = map[rune]cat{}
	}
	e.catHigh[r] = c
}

// scanCS reads a control-sequence name after an escape char.
func (e *Engine) scanCS() tok {
	if e.bpos >= len(e.base) {
		return csTok("")
	}
	r, after, have := e.mouthChar(e.bpos)
	if !have {
		e.bpos = after
		return csTok("")
	}
	if e.catOf(r) != catLetter {
		e.bpos = after
		return csTok(string(r))
	}
	var name []rune
	for e.bpos < len(e.base) {
		rr, nx, ok := e.mouthChar(e.bpos)
		if !ok || e.catOf(rr) != catLetter {
			break
		}
		name = append(name, rr)
		e.bpos = nx
	}
	// A control word absorbs following spaces AND the line's own end, but only that
	// one end. tex.web §354 leaves the tokenizer in state S (skip blanks) after a
	// control word; §348 has an end-of-line in state S finish the line and start the
	// next one in state N — where a blank line is \par, not an interword space.
	//
	// Absorbing every end-of-line instead swallowed the paragraph break: `X\relax`
	// followed by a blank line left the paragraph OPEN, where tectonic ends it.
	// Ending a paragraph with a macro is ordinary (\noindent, \ldots, a document's
	// own \ack, an \end{...} reached through a macro), so this reached real text.
	//
	// The comment branch in scan() states the same rule for %: the line's own end is
	// consumed and NOT counted, so one further end-of-line is an empty line.
	sawEOL := false
	for e.bpos < len(e.base) {
		rr, nx, ok := e.mouthChar(e.bpos)
		if !ok {
			e.bpos = nx
			continue
		}
		cc := e.catOf(rr)
		if cc == catSpace {
			e.bpos = nx
			continue
		}
		if cc == catEOL && !sawEOL {
			sawEOL, e.bpos = true, nx
			continue
		}
		break
	}
	if sawEOL {
		// State N: one more end-of-line is an empty line. Consume the run and leave
		// \par behind the control word, the way the space/end-of-line branch does.
		p, more := e.bpos, 0
		for p < len(e.base) {
			rr, nx, ok := e.mouthChar(p)
			if !ok {
				p = nx
				continue
			}
			cc := e.catOf(rr)
			if cc == catEOL {
				more++
				p = nx
				continue
			}
			if cc == catSpace {
				p = nx
				continue
			}
			break
		}
		if more >= 1 {
			e.bpos = p
			e.push([]tok{csTok("par")})
		}
	}
	return csTok(string(name))
}

// rawAt reads the character at index i, resolving TeX's ^^ notation (TeX §352),
// and returns it with the index just past what it consumed.
//
// A character whose catcode is 7 (superscript — "^" by default), doubled, escapes
// the character that follows: ^^ then TWO lowercase hex digits is that character
// code, otherwise the single following character is shifted by 64 — so ^^M is
// carriage return, ^^I is tab, ^^J is line feed and ^^7e is "~". This is how a
// package writes a control character it cannot type: beamer's
//
//	\catcode`\^^M=12
//
// asks for the code of carriage return, and without the notation the engine read
// a "^" and typeset the rest, putting a stray "M=12" on the first page of every
// beamer talk.
//
// The notation is resolved at the point a character is FETCHED, so it works
// everywhere: in ordinary text, in a control-sequence name, and in the argument
// of \catcode.
func (e *Engine) rawAt(i int) (rune, int) {
	if i >= len(e.base) {
		return 0, i + 1
	}
	r := e.base[i]
	if e.catOf(r) != catSup || i+2 >= len(e.base) || e.base[i+1] != r {
		return r, i + 1
	}
	if i+3 < len(e.base) {
		if h1, ok1 := lowerHexVal(e.base[i+2]); ok1 {
			if h2, ok2 := lowerHexVal(e.base[i+3]); ok2 {
				return rune(h1*16 + h2), i + 4
			}
		}
	}
	c := e.base[i+2]
	if c >= 128 {
		return r, i + 1 // not a character ^^ can shift; leave the "^" alone
	}
	if c < 64 {
		return c + 64, i + 3
	}
	return c - 64, i + 3
}

// escapechar is the character TeX prints in front of a control-sequence name —
// 92 ("\") unless a package changes it. Outside 0..255 it prints nothing.
func (e *Engine) escapechar() int {
	if e.escapeReg < 0 || e.escapeReg >= registerPoolSize {
		return '\\'
	}
	return e.getCount(e.escapeReg)
}

// endlinechar is the character TeX appends to every input line — 13 (^^M) unless
// a package changes it. A value outside 0..255 means "append nothing".
func (e *Engine) endlinechar() int {
	if e.endlineReg < 0 || e.endlineReg >= registerPoolSize {
		return '\r'
	}
	return e.getCount(e.endlineReg)
}

// mouthChar returns the character the mouth sees at index i, the index just past
// it, and whether there is a character there at all.
//
// It resolves the two things TeX resolves at this level: the ^^ notation (rawAt),
// and the END OF LINE. TeX reads its input one LINE at a time and appends the
// character \endlinechar to each line; from then on that character acts on its
// CATCODE like any other. This engine keeps the whole source in one buffer with \n
// as the line separator, so the \n is presented as \endlinechar here.
//
// With the defaults — \endlinechar = 13 and \catcode13 = 5 — that is exactly the
// end-of-line token the mouth produced before. It matters when a package CHANGES
// them, and beamer does: it reads a line verbatim with \catcode`+"`"+`\^^M=12,
// \endlinechar=-1 and a macro delimited by ^^M. Against a hardwired end-of-line
// token that delimiter can never match, and the macro swallows the rest of the
// document — which is what happened to every line after \documentclass{beamer}.
func (e *Engine) mouthChar(i int) (rune, int, bool) {
	if i >= len(e.base) {
		return 0, i + 1, false
	}
	if e.base[i] == '\n' {
		c := e.endlinechar()
		if c < 0 || c > 255 {
			return 0, i + 1, false // \endlinechar out of range: the line just ends
		}
		return rune(c), i + 1, true
	}
	r, next := e.rawAt(i)
	return r, next, true
}

// lowerHexVal reports the value of a LOWERCASE hex digit, as TeX's ^^ notation
// requires: ^^4A is not hex (A is uppercase), it is "^^4" followed by "A".
func lowerHexVal(r rune) (int, bool) {
	switch {
	case r >= '0' && r <= '9':
		return int(r - '0'), true
	case r >= 'a' && r <= 'f':
		return int(r-'a') + 10, true
	}
	return 0, false
}

// ── meanings & grouping ─────────────────────────────────────────────────────

func (e *Engine) meaningOf(t tok) *meaning {
	if t.cs_ {
		return e.eq[t.cs]
	}
	if t.cat == catActive {
		return e.eq[activeName(t.ch)]
	}
	return nil
}

func (e *Engine) define(name string, m *meaning, global bool) {
	// A NEW name is what grows the table; redefining one is free. See
	// maxControlSequences for the witness and the number.
	if _, exists := e.eq[name]; !exists && len(e.eq) >= maxControlSequences {
		e.tripNameCapacity()
		return
	}
	if global {
		e.forgetSaved(0, 0, name)
	} else if len(e.groups) > 0 {
		e.save = append(e.save, saveItem{kind: 0, name: name, old: e.eq[name]})
	}
	e.eq[name] = m
	// ⛔ THE \hangindent CACHE IS MAINTAINED HERE, WHERE EVERY BINDING PASSES,
	// and not at the end of loadTeXParams where it would have been natural.
	// classkernel.go runs afterwards and declares \newdimen\hangindent, rebinding
	// the name to a DIFFERENT register: a value cached earlier would name a
	// register nothing writes to, so noteDroppedShape would report nothing for
	// ever while looking perfectly alive. The same load-order trap took
	// \prevdepth (#438) and \hangafter (#759), and in both cases the wrong
	// binding won silently. One string comparison per define is the price of not
	// depending on the order of two files.
	if name == "hangindent" && m != nil && m.kind == mDimenRef {
		e.hangIndentReg = m.code
	}
}

// forgetSaved drops the pending restores for one quantity, which is what makes an
// assignment *global*: the value must outlive every group that is open, so a
// local assignment made earlier in one of them must no longer be restored over
// it at the closing brace. Without this, {\x=1 \global\x=2 } would leave \x at
// its value from before the group — and the idiom that carries a result out of a
// group (pgf's \pgf@process does exactly {…\global\pgf@x=\pgf@x}) would return
// nothing.
func (e *Engine) forgetSaved(kind, idx int, name string) {
	if len(e.save) == 0 {
		return
	}
	var dropped []int
	out := e.save[:0]
	for i, it := range e.save {
		byName := kind == 0 || kind == saveColorName
		if it.kind == kind && ((byName && it.name == name) || (!byName && it.idx == idx)) {
			dropped = append(dropped, i)
			continue
		}
		out = append(out, it)
	}
	if len(dropped) == 0 {
		return
	}
	e.save = out
	// Every open group remembers where the save stack stood when it opened and
	// restores down to that index when it closes. Dropping entries from the
	// middle shifts everything above them down, so a mark taken earlier would
	// point past its own entries and the group would close restoring too few —
	// often none at all, leaving an inner value in force outside the group that
	// made it. Each mark moves down by however many entries were dropped from
	// below it. This is what makes a \global assignment inside a group safe:
	// pgf performs them constantly while it builds a path, and every one of
	// them used to shift the marks of the groups enclosing it.
	for j := range e.groups {
		e.groups[j].mark -= sort.SearchInts(dropped, e.groups[j].mark)
	}
}

// setCount assigns \count<i>. ⛔ THE GUARD IS HERE AND NOWHERE ELSE: it used to
// live at each caller as `i >= 0 && i < 256`, which is how \the\count300 came to
// have no guard at all (registers.go).
func (e *Engine) setCount(i, v int, global bool) {
	grown, ok := growPool(e.count, i)
	if !ok {
		e.noteBadRegisterIndex(i, `\count`)
		return
	}
	e.count = grown
	if global {
		e.forgetSaved(1, i, "")
	} else if len(e.groups) > 0 {
		e.save = append(e.save, saveItem{kind: 1, idx: i, oldi: e.count[i]})
	}
	e.count[i] = v
}

func (e *Engine) setDimen(i, v int, global bool) {
	grown, ok := growPool(e.dimen, i)
	if !ok {
		e.noteBadRegisterIndex(i, `\dimen`)
		return
	}
	e.dimen = grown
	if global {
		e.forgetSaved(3, i, "")
	} else if len(e.groups) > 0 {
		e.save = append(e.save, saveItem{kind: 3, idx: i, oldd: e.dimen[i]})
	}
	e.dimen[i] = v
}

// ⭐ THE DROPPED-SHAPE CENSUS IS GONE, BECAUSE THE SHAPE IS NO LONGER DROPPED.
//
// What stood here reported every non-zero \hangindent a document set, under the
// rule that "a feature silently dropped is worse than one refused": the
// parameter was declared (classkernel.go), listed among the dimensions a
// document may set (texparams.go), assignable and readable back — and consulted
// by nothing. Measured against tectonic on #757's witness, a paragraph asking
// for \hangindent=4em came out flush left AND re-broken.
//
// paragraphShape now builds a per-line Measure from it (tex.web §847-850,
// go-typeset/linebreak v1.10.0), so the paragraph is broken on the shape it asks
// for. Keeping the census would have it report a drop that no longer happens,
// which is a false statement about our own behaviour — worse than either the
// drop or the silence it replaced.
//
// hangIndentReg stays, and matters MORE: it fed a report, and now it feeds the
// feature. A stale value used to mean a census that never fired; it now means
// every hanging indent is ignored again. droppedshape_test.go guards it.

func (e *Engine) setSkip(i int, v glueSpec, global bool) {
	grown, ok := growPool(e.skip, i)
	if !ok {
		e.noteBadRegisterIndex(i, `\skip`)
		return
	}
	e.skip = grown
	if global {
		e.forgetSaved(4, i, "")
	} else if len(e.groups) > 0 {
		e.save = append(e.save, saveItem{kind: 4, idx: i, oldg: e.skip[i]})
	}
	e.skip[i] = v
}

// selectFont makes f the current font, saving the previous one for restoration
// at the end of the current group (so { \bf … } reverts afterwards).
func (e *Engine) selectFont(f fontFace) {
	if len(e.groups) > 0 {
		e.save = append(e.save, saveItem{kind: 5, oldf: e.curFont})
	}
	e.curFont = f
	// ⛔ HERE TOO, AND THIS IS THE PATH THAT MATTERS. SetFont is how a host installs
	// the base face once; \rmfamily, \ttfamily, a math font and every size change
	// come through HERE, so a kerning-floor flag hooked only into SetFont would be
	// blind to every switch a real document makes — and my own test would still
	// have passed, because it switches faces the way a host does and not the way a
	// document does. See noteKerningFloor and Diagnostics.KerningIsAFloor.
	//
	// ⚠ The flag is NOT restored when the group ends, unlike e.curFont above. It
	// records that text was set in such a face, which the group's end does not
	// undo.
	e.noteKerningFloor(f)
}

func (e *Engine) setCat(r rune, c cat, global bool) {
	if r < 0 || r > 0x10FFFF {
		return
	}
	if !global && len(e.groups) > 0 {
		e.save = append(e.save, saveItem{kind: 2, idx: int(r), oldc: e.catOf(r)})
	}
	if r >= 256 {
		e.setHighCat(r, c)
		return
	}
	e.catcode[r] = c
}

// groupKind records what OPENED a level of grouping, mirroring tex.web
// §5870-5884. Without it a closer cannot be recognised as belonging to another
// level: \endgroup would happily pop a box group and leave the semi simple one
// open for the rest of the document.
type groupKind uint8

const (
	simpleGroup     groupKind = iota // an explicit { … }
	boxGroup                         // the { … } of \hbox{…} / \vbox{…}
	semiSimpleGroup                  // \begingroup … \endgroup
)

// groupFrame is one level of the grouping stack: where the save stack stood when
// the group opened, and what opened it.
type groupFrame struct {
	mark int
	kind groupKind
}

func (e *Engine) beginGroup() { e.beginGroupKind(simpleGroup) }

func (e *Engine) beginGroupKind(k groupKind) {
	e.groups = append(e.groups, groupFrame{mark: len(e.save), kind: k})
	e.afterGroup = append(e.afterGroup, nil)
}

// curGroupKind reports what opened the innermost open group.
func (e *Engine) curGroupKind() (groupKind, bool) {
	if len(e.groups) == 0 {
		return simpleGroup, false
	}
	return e.groups[len(e.groups)-1].kind, true
}

// closeBrace handles a } arriving in the stomach. It closes the group only when
// that group was opened by a { — a simple or a box group. It reports whether it
// closed one, so a caller that was waiting for its own closer (the box builder)
// does not mistake a deleted brace for the end of its body.
func (e *Engine) closeBrace() bool {
	k, open := e.curGroupKind()
	if !open || len(e.groups) <= e.groupFence {
		// Real TeX says "! Too many }'s." here. This engine stays silent: several
		// of its own recovery paths (a \rotatebox whose angle fails to parse, a
		// delimited argument refusing a brace) drop a stray } into the stomach on
		// purpose, and turning that into a document error would report the engine's
		// bookkeeping as the author's mistake. Diagnose it once those paths balance.
		return false
	}
	if k == semiSimpleGroup {
		// tectonic: "! Extra }, or forgotten \endgroup.", whose help text says
		// "I've deleted a group-closing symbol" — TeX DELETES the brace and leaves
		// both groups open. This engine reports the mismatch but still closes the
		// group, and the difference is deliberate: reproducing the deletion was
		// MEASURED over the 10025-document beamer corpus and cost pages in two
		// talks, because the brace lands on \end{document} with four groups still
		// open that TeX never opened. Faithful recovery from a state TeX would
		// never be in is not fidelity. Delete instead of closing once the engine's
		// grouping state matches TeX's — the diagnostic below is what will show it.
		e.groupError("Extra }, or forgotten \\endgroup.")
	}
	e.endGroup()
	return true
}

// closeSemiSimple handles \endgroup. It closes the group only when \begingroup
// opened it. Against a simple or box group TeX takes the OTHER of its two
// recoveries: rather than delete the \endgroup it INSERTS the } that group is
// waiting for, then re-reads the \endgroup, so both levels unwind.
func (e *Engine) closeSemiSimple() {
	k, open := e.curGroupKind()
	if !open || len(e.groups) <= e.groupFence {
		// Real TeX says "! Extra \endgroup." — silent here for the same reason as
		// the stray } above.
		return
	}
	if k != semiSimpleGroup {
		// tectonic: "! Missing } inserted."
		e.groupError("Missing } inserted.")
		e.offSave(csTok("endgroup"), chTok('}', catEnd))
		return
	}
	e.endGroup()
}

// offSave is tex.web §20659, the insert half. A closer has arrived at a level its
// partner did not open. TeX does not pop the wrong group: it puts the offending
// token back and INSERTS the closer the current group is waiting for, so both
// levels unwind in order. Popping instead balances the COUNT while restoring the
// wrong save-stack marks, which is how a value assigned inside a group survives
// past its end.
//
// back pushes a fresh list that is read before the ones under it, so the offending
// token goes down first and the inserted closer on top of it.
func (e *Engine) offSave(offending, inserted tok) {
	e.back(offending)
	e.back(inserted)
}

// groupError reports a grouping mismatch. Real TeX reports these and recovers;
// so does this engine in tolerant mode, where the partial document is still
// worth rendering. Strict mode records the first one and stops.
func (e *Engine) groupError(msg string) {
	if !e.tolerant() {
		e.fail(msg)
	}
}

func (e *Engine) endGroup() {
	if len(e.groups) == 0 {
		return
	}
	mark := e.groups[len(e.groups)-1].mark
	e.groups = e.groups[:len(e.groups)-1]
	after := e.takeAfterGroup()
	for len(e.save) > mark {
		s := e.save[len(e.save)-1]
		e.save = e.save[:len(e.save)-1]
		e.restoreSaved(s)
	}
	// \aftergroup's tokens are put back once the group is closed and its values
	// restored, so they act outside it — which is what makes them useful: a
	// package builds something inside a box and arranges for the code that
	// finishes it to run after the box is complete (every TikZ node ends that
	// way). They are inserted in the order they were saved.
	for i := len(after) - 1; i >= 0; i-- {
		e.back(after[i])
	}
}

// afterGroupToken saves a token for insertion when the current group ends. With
// no group open TeX inserts it immediately, since there is nothing to wait for.
func (e *Engine) afterGroupToken(t tok) {
	if n := len(e.afterGroup); n > 0 {
		e.afterGroup[n-1] = append(e.afterGroup[n-1], t)
		return
	}
	e.back(t)
}

// takeAfterGroup pops the tokens saved for the group being closed.
func (e *Engine) takeAfterGroup() []tok {
	n := len(e.afterGroup)
	if n == 0 {
		return nil
	}
	ts := e.afterGroup[n-1]
	e.afterGroup = e.afterGroup[:n-1]
	return ts
}

// setEverypar assigns the \everypar hook, recording the old value on the save
// stack so a group (e.g. a list environment) restores it at \endgroup.
func (e *Engine) setEverypar(ts []tok) {
	if len(e.groups) > 0 {
		e.save = append(e.save, saveItem{kind: 9, oldtoks: e.everypar})
	}
	e.everypar = ts
}

// ── expansion ───────────────────────────────────────────────────────────────

// getXToken returns the next token, expanding expandable control sequences
// (macros and expandable primitives) until a non-expandable token surfaces.
func (e *Engine) getXToken() (tok, bool) {
	for {
		if e.runaway {
			return tok{}, false
		}
		t, ok := e.getNext()
		if !ok {
			return tok{}, false
		}
		if t.noexp {
			t.noexp = false
			return t, true
		}
		// While a macro body is being flattened for the maths layer, a font or size
		// switch is left UNEXPANDED, the way \protected leaves a macro alone inside
		// an \edef. Its replacement text is \@setfontsize and a run of glue
		// assignments that the maths layer can only refuse, and it reaches a formula
		// through an indirection — \codify{x} → {\codefont x} → {\ttfamily\small x}
		// — so marking the body's own tokens beforehand cannot catch it: nothing in
		// that body says \small. Left standing as a name, the retry strips it
		// (mathFontSwitch, math.go) and the formula keeps its content.
		// Every mathNoise entry, not only the font switches: a macro body that
		// carries \label expands it here, before the retry can strip it, and the
		// maths layer is handed \@bsphack's innards instead (math.go).
		if e.mathFlatten && t.cs_ && (mathFontSwitch[t.cs] || mathNoiseCS(t.cs)) {
			return t, true
		}
		if e.literalActive && t.cat == catActive && !t.cs_ {
			// Reading a file name: an active character is part of the name, not a
			// command. Windows 8.3 short paths embed one — "C:/Users/RUNNER~1/…" —
			// and expanding the active ~ (\nobreakspace) there would truncate the
			// name at the tilde. Return it raw so scanFileName keeps its character.
			return t, true
		}
		m := e.meaningOf(t)
		if m == nil {
			return t, true
		}
		switch m.kind {
		case mMacro:
			// Flattening math source resolves NOTATION, so a macro whose body is an
			// ASSIGNMENT stays a token: expanding it yields the assignment's tokens,
			// and the engine then expands the very name it was about to redefine. See
			// macroRedefinesItself — the self-redefining idiom never terminates.
			if e.mathFlatten && e.macroRedefinesItself(t.cs) {
				return t, true
			}
			// A \protected macro stays a token while an \edef (or \message,
			// \write, \special) is building its list, and expands only when it
			// is executed. That is the whole point of the prefix.
			if m.protected && e.expandDepth > 0 {
				return t, true
			}
			if len(e.parList) > maxParNodes {
				e.tripCapacity()
				return tok{}, false
			}
			if e.stepOverrun() || len(e.lists) > maxInputDepth {
				e.tripRunaway()
				return tok{}, false
			}
			if traceRunaway {
				e.trace = append(e.trace, t.cs)
				if len(e.trace) > traceDepth {
					e.trace = e.trace[len(e.trace)-traceDepth:]
				}
				if len(e.traceHead) < traceDepth {
					e.traceHead = append(e.traceHead, t.cs)
				}
			}
			saved := e.expandingCS
			e.expandingCS = t.cs
			e.expandMacro(m)
			e.expandingCS = saved
			if e.argMissing {
				e.argMissing = false
				return t, true // the call stays whole
			}
		case mPrim:
			if isExpandable(m.name) {
				if e.lookahead > 0 && stomachInGullet[m.name] {
					// A scan that can back out expands, but never EXECUTES: TeX's
					// get_x_token returns any command code <= max_command as it
					// stands (tex.web §380), so scan_keyword meets \begingroup
					// and backs it up instead of opening a group. Our \begin is
					// expandable and reaches the same stomach work through
					// \gotex@checkenv; held here, the token has consumed nothing
					// and the caller backs it out unharmed.
					return t, true
				}
				if e.stepOverrun() {
					e.tripRunaway()
					return tok{}, false
				}
				m.prim(e)
			} else {
				return t, true
			}
		default:
			return t, true
		}
	}
}

// peekXToken is getXToken for a scan that may hand the token back: the digit after
// a number, the "plus" after a glue. It expands as getXToken does but never lets an
// expandable primitive that acts on the STOMACH run (see stomachInGullet), because
// the token it would consume is one the caller is about to put back. TeX gets this
// for free — its lookahead stops in front of any unexpandable command (tex.web §380)
// and \begin's group is opened by \begingroup, which is one.
func (e *Engine) peekXToken() (tok, bool) {
	e.lookahead++
	t, ok := e.getXToken()
	e.lookahead--
	return t, ok
}

// expandMacro matches the macro's parameters against the input and pushes the
// substituted body. When it leaves argMissing set, the math source being flattened
// ends before the call's arguments do: what was read of them is back in the input,
// and the macro token, which the caller holds, stands for itself.
func (e *Engine) expandMacro(m *meaning) {
	// tex.web §391 reads the macro's own long-ness back at every call
	// (long_state := eq_type(cur_cs)) and §392 refuses a \par in an argument when it
	// is absent. The flag is set around the argument scan only.
	savedNonLong := e.scanningNonLong
	e.scanningNonLong = !m.long
	defer func() { e.scanningNonLong = savedNonLong }()

	var args [][]tok
	if m.optArg && len(m.params) > 0 {
		// #1 is optional: read a bracketed [..] argument if present, else the
		// default. The rest of the parameters are grabbed normally.
		args = append(args, e.grabOptArg(m.optDefault))
		args = append(args, e.matchParams(m.params[1:])...)
	} else {
		args = e.matchParams(m.params)
	}
	if e.argRunaway {
		// A delimited argument ran away to a file-end sentinel: abandon this call.
		// grabDelimited has consumed the runaway text (as TeX does) and left the
		// sentinel in the input, so dropping the macro lets the file's end and the
		// document after it process normally.
		e.argRunaway = false
		return
	}
	if e.argMissing {
		e.push(callText(m, args))
		return
	}
	// A macro whose body holds no parameter token expands to that body unchanged,
	// so with no arguments to substitute the copy below would be a verbatim one.
	// Push the stored body instead: pushed lists are read-only, and this is the
	// common case (most kernel and class macros take no arguments), which made the
	// per-call copy the engine's single largest allocation after glyph outlines
	// were memoised.
	if m.bodyPlain == 0 {
		m.bodyPlain = 1
		for _, b := range m.body {
			if b.cat == catParam && !b.cs_ && b.ch >= '1' && b.ch <= '9' {
				m.bodyPlain = 2
				break
			}
		}
	}
	if m.bodyPlain == 1 && len(args) == 0 {
		e.push(m.body)
		return
	}
	// Otherwise build the replacement text. Sizing it up front turns the append
	// growth (nil, 1, 2, 4, …) into a single allocation for the common shapes.
	body := make([]tok, 0, len(m.body))
	for i := 0; i < len(m.body); i++ {
		b := m.body[i]
		if b.cat == catParam && !b.cs_ && b.ch >= '1' && b.ch <= '9' {
			n := int(b.ch - '1')
			if n < len(args) {
				body = append(body, args[n]...)
			}
			continue
		}
		body = append(body, b)
	}
	e.push(body)
}

// callText rebuilds the input a call of m read args from, for a call that stopped at
// a missing argument: reading it again gives the same arguments. An argument that is
// one plain token goes back as it is, any other in the braces that delimit it.
func callText(m *meaning, args [][]tok) []tok {
	var out []tok
	group := func(arg []tok) {
		out = append(out, chTok('{', catBegin))
		out = append(out, arg...)
		out = append(out, chTok('}', catEnd))
	}
	params := m.params
	if m.optArg && len(params) > 0 && len(args) > 0 {
		// The braces keep a "]" of the argument from ending it.
		out = append(out, chTok('[', catOther))
		group(args[0])
		out = append(out, chTok(']', catOther))
		params, args = params[1:], args[1:]
	}
	isParam := func(i int) bool { return params[i].cat == catParam && !params[i].cs_ }
	for i, p := range params {
		if !isParam(i) {
			out = append(out, p)
			continue
		}
		if len(args) == 0 {
			break
		}
		arg := args[0]
		args = args[1:]
		delimited := i+1 < len(params) && !isParam(i+1)
		if !delimited && len(arg) == 1 && (arg[0].cs_ || arg[0].cat != catSpace) {
			out = append(out, arg[0])
			continue
		}
		group(arg)
	}
	return out
}

// matchParams consumes the arguments for a parameter text, honoring literal
// delimiter tokens between parameters.
func (e *Engine) matchParams(params []tok) [][]tok {
	e.argMissing = false
	// A parameter text ending in "#{" (see scanDefText) puts a brace marker last:
	// the final argument runs up to the next opening brace, which stays in the
	// input.
	braceEnd := false
	if n := len(params); n > 0 && params[n-1].cat == catParam && !params[n-1].cs_ && params[n-1].ch == '{' {
		braceEnd = true
		params = params[:n-1]
	}
	var args [][]tok
	i := 0
	for i < len(params) {
		p := params[i]
		if p.cat == catParam && !p.cs_ && p.ch >= '1' && p.ch <= '9' {
			// Determine the delimiter that terminates this argument.
			var delim []tok
			j := i + 1
			for j < len(params) && !(params[j].cat == catParam && !params[j].cs_) {
				delim = append(delim, params[j])
				j++
			}
			switch {
			case len(delim) == 0 && braceEnd && j == len(params):
				args = append(args, e.grabUntilBrace())
			case len(delim) == 0:
				if !e.extraBraceEndsCall() {
					arg := e.grabUndelimited()
					if len(arg) == 1 && arg[0].cs_ && arg[0].cs == sentinel.cs {
						// expandList's end mark is not an argument. Taken as one it
						// came back wherever the body uses the parameter, expandList
						// stopped at the first copy, and the rest of the body was
						// left in the document's input.
						e.back(arg[0])
						if e.mathFlatten {
							e.argMissing = !e.argRunaway // a runaway drops the call instead
							return args
						}
						arg = nil
					}
					args = append(args, arg)
				}
			default:
				args = append(args, e.grabDelimited(delim))
			}
			if e.argRunaway {
				return args // a runaway arg abandons the call (expandMacro checks the flag)
			}
			i = j
			continue
		}
		// literal delimiter in the parameter text: must match input.
		e.matchLiteral(p)
		i++
	}
	return args
}

// extraBraceEndsCall is tex.web §395 for an undelimited parameter: a right brace
// where the argument should start matches nothing, so TeX puts it back, inserts
// \par in front of it and abandons the call, \long or not. Taken as the argument,
// it left the group it closes open: in \hbox{\@firstoftwo{X}} the box then read
// past its own end, and inside \twocolumn[...] the document went with it.
//
// Only there (groupFence is set by the band alone): the engine's own macros
// still meet a } where the LaTeX ones they stand for do not (\@imakepicbox,
// \gotex@ifsubstr...), so elsewhere the call keeps the brace as before, and
// nothing is peeked at or skipped here: grabUndelimited does its own reading.
func (e *Engine) extraBraceEndsCall() bool {
	if e.groupFence == 0 {
		return false
	}
	e.skipOptSpace()
	t, ok := e.getNext()
	if !ok {
		return false
	}
	e.back(t)
	if t.cat != catEnd || t.cs_ {
		return false
	}
	e.back(tok{cs_: true, cs: "par"})
	e.argRunaway = true
	e.noteExtraBrace()
	return true
}

// grabOptArg reads the optional first argument of a LaTeX macro: the content of a
// bracketed [..] group when one follows, otherwise the supplied default tokens.
func (e *Engine) grabOptArg(def []tok) []tok {
	if toks, ok := e.scanOptBracketToks(); ok {
		return toks
	}
	return def
}

// grabUntilBrace reads the argument of a "#{" parameter: everything up to the
// next opening brace, which is left in the input (TeX §399 — the brace delimits
// the argument and simultaneously opens the group that follows).
func (e *Engine) grabUntilBrace() []tok {
	var arg []tok
	for {
		t, ok := e.getNext()
		if !ok {
			return arg
		}
		if t.cat == catBegin && !t.cs_ {
			e.back(t)
			return arg
		}
		arg = append(arg, t)
		if e.argOverrun(arg) {
			return arg
		}
	}
}

// argOverrun reports a runaway argument (TeX §338): a macro argument grabbed
// while no base input is consumed, past the point where that can be legitimate.
// It charges each grabbed token to the same no-progress guard that catches a
// self-expanding macro (stepOverrun): while grabbing reads new base input the
// counter keeps resetting, so an ordinary — even very large — argument never
// trips, but an argument assembled entirely from re-pushed tokens does. A class
// whose kernel the engine models only in part supplies exactly such a case:
// revtex/aastex adds \rvtx@enddocument@patch (parameter text "#1#2\@checkend#3")
// to the enddocument hook, where it re-grabs and re-scans forever hunting for a
// \@checkend{document} the engine's simplified \enddocument never emits — the
// mouth already at end of file, so nothing advances while the loop churns. A hard
// maxArgToks ceiling backs the guard up for the case a single grab balloons. When
// either trips, tripRunaway unwinds the input so what was built still renders.
func (e *Engine) argOverrun(arg []tok) bool {
	if len(arg) > maxArgToks || e.stepOverrun() {
		e.tripRunaway()
		return true
	}
	return false
}

func (e *Engine) grabUndelimited() []tok {
	e.skipOptSpace()
	t, ok := e.getNext()
	if !ok {
		return nil
	}
	if e.parEndsArgument(t) {
		return nil
	}
	// An UNDELIMITED argument takes exactly one token and cannot run away, so the
	// file-end sentinels are NOT special here — they are ordinary control sequences
	// that LaTeX passes around by name. Refusing them broke the kernel's own
	//
	//	\AtEndOfPackage#1{\g@addto@macro\@endofpackagehook{#1}}
	//
	// whose FIRST argument is \@endofpackagehook: the call was abandoned, the
	// {code} that followed executed on the spot instead of being stored, and the
	// hook stayed empty. etoolbox registers its catcode restore that way
	// (\AtEndOfPackage{\etb@catcodes…}), so | kept the catcode 3 etoolbox gives it,
	// beamerbasedecode's |-delimited \beamer@@decodefind never matched, and every
	// beamer document rendered zero pages. The guard belongs to grabDelimited,
	// where a scan really can run past the end of its file.
	if t.cat == catBegin && !t.cs_ {
		return e.grabGroup()
	}
	return []tok{t}
}

// parEndsArgument implements tex.web §392: a \par token inside the argument of a
// macro that is not \long is a RUNAWAY. §396 reports "Paragraph ended before \x was
// complete", puts the \par back (back_error) and abandons the call.
//
// This is not pedantry about an error message: the check is TeX's own runaway
// DETECTOR. Without it an argument that has lost its closing brace is scanned on and
// on until some generic limit stops it, and everything in between is swallowed. TeX
// stops at the end of the paragraph, where the mistake actually is.
//
// The call is abandoned through the same argRunaway path a delimited runaway uses.
func (e *Engine) parEndsArgument(t tok) bool {
	// ⛔⛔ tex.web tests the TOKEN, not its meaning — :8035 and :8148 both read
	//
	//	if cur_tok=par_token then if long_state<>long_call then
	//	  <Report a runaway argument and abort>
	//
	// with par_token:=cs_token_flag+par_loc (:7139): the control sequence NAMED
	// \par, whatever it means at the time. So:
	//   - \@@par, a \let copy of the primitive, is a different token and is ALLOWED
	//     in a non-\long argument. The kernel depends on it: \@trivlist runs
	//     \@setpar{\if@newlist … {\@@par}\fi} (ltlists.dtx:617-625), and \@setpar is
	//     not \long. Treated as a runaway, every LaTeX list lost its \par.
	//   - \par redefined as a macro is STILL par_token and still a runaway.
	// Measured against tectonic (plain TeX, \def\one#1{…}): `\let\myp\par
	// \one{A\myp B}` runs \one; `{\def\par{x}\one{A\par B}}` reports "Runaway
	// argument? ! Paragraph ended before \one was complete."
	//
	// #324 had changed this to the command code (cur_cmd=par_end), citing an
	// unmeasured "real TeX reports a runaway here" — inverted in both directions.
	// The name test it replaced was the right one.
	if !e.scanningNonLong || !t.cs_ || t.cs != "par" {
		return false
	}
	e.back(t) // back_error: the \par is put back, not consumed
	e.argRunaway = true
	e.runawayArgs++
	// WHICH macro was abandoned. expandingCS is set immediately before the argument
	// scan (the mMacro case in getXToken), so it names the call being read here.
	// Counted alone, 199 abandoned calls over 23 corpus documents were a sum with no
	// handle on it — the same fault #262 repaired for the maths layer's "$math$".
	name := e.expandingCS
	if name == "" {
		name = "(unnamed)"
	}
	if e.runawayMacros == nil {
		e.runawayMacros = map[string]int{}
	}
	e.runawayMacros[name]++
	return true
}

// isFileEndSentinel reports whether t is one of the control sequences the splicer
// appends at the end of a loaded file (\gotexendinput / \gotexatletter /
// \@endofpackagehook /
// \@endofclasshook, see io.go). These are hard "stop reading THIS file" markers.
func isFileEndSentinel(t tok) bool {
	if !t.cs_ {
		return false
	}
	switch t.cs {
	case "gotexendinput", "gotexatletter", "@endofpackagehook", "@endofclasshook", "@gotex@endload":
		return true
	}
	return false
}

// noteExtraBrace records TeX's "Argument of \x has an extra }" the way the engine
// records its other recoveries, so a document that trips it is not silently wrong.
//
// It names the macro. The tally used to carry one anonymous "Argument has an extra
// }" line, which says that an argument grab was abandoned somewhere and leaves the
// reader to bisect the document to find out where — hours, on a paper of any size.
// The name is the macro currently being expanded (expandingCS), which is exactly
// the \x of TeX's own message.
// extraBracePrefix marks the recovery in the shared tally so Diagnostics can lift it
// back out. A prefix rather than a second map because noteExtraBrace is called from
// the token loop, where one map write is the whole cost.
const extraBracePrefix = "Argument of "

func (e *Engine) noteExtraBrace() {
	if e.skippedCS == nil {
		e.skippedCS = map[string]int{}
	}
	key := extraBracePrefix + "(unnamed) has an extra }"
	if e.expandingCS != "" {
		key = extraBracePrefix + "\\" + e.expandingCS + " has an extra }"
	}
	// …and WHERE. The name says which macro to look at, the line says which of its
	// hundreds of calls: on a paper with seven of these, the name alone still left a
	// bisection to do. Recovery lines are tallied by key, so the line number is part
	// of the key — the same macro failing on two lines makes two entries.
	if e.curSrcLine > 0 {
		key += " (line " + strconv.Itoa(e.curSrcLine) + ")"
	}
	e.skippedCS[key]++
}

func (e *Engine) grabDelimited(delim []tok) []tok {
	var arg []tok
	depth := 0
	for {
		if e.argOverrun(arg) {
			return arg
		}
		t, ok := e.getNext()
		if !ok {
			return arg
		}
		// A delimited argument must not run past the end of the file that began it:
		// if the closing delimiter is never found, scanning used to consume the
		// file-end sentinel and every token of the PARENT file after it, swallowing
		// the rest of the document. This bites real class code — amsart's unguarded
		// \expandafter\@tempa\[\@nil display-math patch, where \@tempa's #1$… scan
		// finds no $ because the engine's \[ is a primitive rather than a $$-macro.
		// TeX reports "Runaway argument" here; the engine abandons the macro call
		// (matchParams/expandMacro) and reinserts everything scanned so the file's
		// tail and the document after the sentinel process normally.
		if isFileEndSentinel(t) {
			// The scanned text is DROPPED, not put back: in TeX it has already been
			// eaten as the argument ("Runaway argument? … File ended while scanning
			// use of \x"), and TeX never re-reads it. Only the sentinel goes back,
			// so the file's end and the document after it process normally.
			//
			// Putting the text back instead made it TYPESET, and what it says is
			// internal: a runaway inside a class file reinserts the loader's own
			// splice — \UseHook{package/…}\@gotex@endload — and a caller that has
			// changed the catcode of \ (beamer's line-by-line comment skipper does
			// \@makeother\\) prints it as literal characters onto the page.
			e.argRunaway = true
			e.back(t)
			return nil
		}
		if depth == 0 && t.cat == catEnd && !t.cs_ {
			// An UNMATCHED } can never be part of an argument. Real TeX stops here
			// with "Argument of \x has an extra }" (checked against tectonic); this
			// engine used to take the brace INTO the argument, where it went on to
			// close a group it did not open. That is how a brace counter drifts: the
			// box builder (buildBoxList, stomach.go) raises its depth on a { it sees
			// and never gets the } back, so the box's own closing brace is spent on
			// the wrong level and the loop reads past the end of the box.
			//
			// The brace goes back to whoever is reading, and the call is abandoned
			// the same way a runaway argument is (see argRunaway just above).
			e.argRunaway = true
			e.noteExtraBrace()
			e.back(t)
			return nil
		}
		if depth == 0 && t.cat == catBegin && !t.cs_ {
			depth++
			arg = append(arg, t)
			continue
		}
		if depth > 0 {
			if t.cat == catBegin && !t.cs_ {
				depth++
			} else if t.cat == catEnd && !t.cs_ {
				depth--
			}
			arg = append(arg, t)
			continue
		}
		// try to match the delimiter starting here.
		if tokEq(t, delim[0]) {
			matched := []tok{t}
			ok2 := true
			for k := 1; k < len(delim); k++ {
				u, uk := e.getNext()
				if !uk || !tokEq(u, delim[k]) {
					if uk {
						e.back(u)
					}
					ok2 = false
					break
				}
				matched = append(matched, u)
			}
			if ok2 {
				return e.stripOuterBraces(arg)
			}
			// partial match: keep first token, back the rest
			for k := len(matched) - 1; k >= 1; k-- {
				e.back(matched[k])
			}
		}
		arg = append(arg, t)
	}
}

// stripOuterBraces removes one level of braces when the whole argument is a single
// enclosing group — TeX strips the braces of a delimited macro argument that is
// wholly wrapped in one matching { } pair (so \@oparg{\@ynthm{thm}}[] delivers
// \@ynthm{thm}, not {\@ynthm{thm}}; the latter re-braces the token and derails a
// downstream delimited match — the amsart \newtheorem loop). It must NOT strip when
// the leading { closes before the end (e.g. {a}{b}), where the braces are not a
// single enclosing pair.
func (e *Engine) stripOuterBraces(arg []tok) []tok {
	if len(arg) < 2 || !(arg[0].cat == catBegin && !arg[0].cs_) || !(arg[len(arg)-1].cat == catEnd && !arg[len(arg)-1].cs_) {
		return arg
	}
	depth := 0
	for i, t := range arg {
		switch {
		case t.cat == catBegin && !t.cs_:
			depth++
		case t.cat == catEnd && !t.cs_:
			depth--
			if depth == 0 && i != len(arg)-1 {
				return arg // the first group closes before the end: not one enclosing pair
			}
		}
	}
	return arg[1 : len(arg)-1]
}

func (e *Engine) grabGroup() []tok {
	depth := 1
	var g []tok
	for {
		t, ok := e.getNext()
		if !ok {
			return g
		}
		// tex.web §392 tests every token of the parameter, and it tests it BEFORE
		// deciding whether the token opens a group — so a \par buried inside braces
		// is caught too, not just one at the top level of the argument.
		if e.parEndsArgument(t) {
			return g
		}
		if t.cat == catBegin && !t.cs_ {
			depth++
		} else if t.cat == catEnd && !t.cs_ {
			depth--
			if depth == 0 {
				return g
			}
		}
		g = append(g, t)
		if e.argOverrun(g) {
			return g
		}
	}
}

func (e *Engine) matchLiteral(p tok) {
	t, ok := e.getNext()
	if !ok {
		return
	}
	if !tokEq(t, p) {
		e.back(t) // best-effort: don't consume a non-match
	}
}

func (e *Engine) skipOptSpace() {
	for {
		t, ok := e.getNext()
		if !ok {
			return
		}
		if !(t.cat == catSpace && !t.cs_) {
			e.back(t)
			return
		}
	}
}

func tokEq(a, b tok) bool {
	if a.cs_ != b.cs_ {
		return false
	}
	if a.cs_ {
		return a.cs == b.cs
	}
	return a.ch == b.ch && a.cat == b.cat
}

// ── main loop ───────────────────────────────────────────────────────────────

// mainLoop drives execution: it fetches expanded tokens and performs the
// non-expandable ones (assignments, grouping, \message, …). Characters that are
// not consumed by a primitive are dropped (this core has no typesetting stomach
// yet — that is the next stage).
func (e *Engine) mainLoop() {
	for e.err == nil {
		t, ok := e.getXToken()
		if !ok {
			e.endParagraph() // flush a trailing paragraph at end of input
			return
		}
		if !e.stepToken(t) {
			return
		}
	}
}

// implicitChar resolves an implicit character token: a control sequence \let to a
// character (mLetChar, e.g. \bgroup={ or \egroup=}). In the stomach and while
// scanning box material such a token acts as its character — opening or closing a
// group and so on — exactly as TeX treats implicit character tokens. Meaning-level
// operators (\ifx, \let, \string, \meaning) are unaffected: they read tokens
// without dispatching them through here. Returns the character token and true when
// t is such a control sequence.
func (e *Engine) implicitChar(t tok) (tok, bool) {
	if !t.cs_ {
		return t, false
	}
	if m := e.meaningOf(t); m != nil && m.kind == mLetChar {
		return tok{ch: m.ch, cat: m.cat}, true
	}
	return t, false
}

// stepToken processes one already-expanded token in the main horizontal/vertical
// loop: grouping, characters, interword space, math shift, or a control sequence.
// It returns false when a primitive asks the loop to stop. Shared by mainLoop and
// the sandboxed builds (e.g. a footnote body) that run material to completion.
func (e *Engine) stepToken(t tok) bool {
	if c, ok := e.implicitChar(t); ok {
		t = c // an implicit { / } / space etc. acts as its character in the stomach
	}
	if !t.cs_ {
		switch t.cat {
		case catBegin:
			e.beginGroup()
		case catEnd:
			e.closeBrace()
		case catLetter, catOther, catParam:
			// catParam here is a stray literal '#' (a ## reduced by scanBody that was
			// not consumed as a parameter char by a nested \def); typeset it as text.
			if t.cat == catOther {
				e.frenchHighPunct(t.ch)
			}
			e.startChar(t.ch) // begin/continue a paragraph in horizontal mode
		case catSpace:
			if e.inPar && e.curFont != nil {
				e.parList = append(e.parList, glueNode{spec: e.spaceGlueForFactor(e.curFont)})
			}
		case catMath:
			e.doMath()
		}
		return true
	}
	return e.execCS(t)
}

// startChar appends a measured character to the current paragraph, starting one
// (with indentation) if needed. Without a current font there is nothing to
// measure, so it is a no-op (the character is dropped, as in the pre-font core).
func (e *Engine) startChar(ch rune) {
	if e.curFont == nil {
		return
	}
	if !e.inPar {
		e.beginParagraph(true)
	}
	e.parList = e.appendChar(e.parList, ch)
}

// charNodeFor builds a measured character node for the current font, or reports
// ok=false when there is no font to measure with.
func (e *Engine) charNodeFor(ch rune) (charNode, bool) {
	if e.curFont == nil {
		return charNode{}, false
	}
	w, h, d := e.curFont.charDimsSP(ch)
	return charNode{ch: ch, width: w, height: h, depth: d, srcLine: e.curSrcLine, size: e.curFont.sizePt(), face: e.curFont}, true
}

// appendChar appends a measured character to a horizontal list. First it applies
// TeX's text ligatures and quote/dash forms (see ligature.go): a pair that forms a
// ligature folds into the trailing character, a lone ` or ' becomes a curly quote.
// Then rawAppendChar sets the resulting glyph with the font's inter-character kern.
func (e *Engine) appendChar(list []node, ch rune) []node {
	if prev, idx, ok := trailingChar(list); ok {
		if lig, ok := e.ligature(prev, ch); ok {
			return e.rawAppendChar(list[:idx], lig) // replace the trailing char with the ligature
		}
	}
	return e.rawAppendChar(list, e.singleForm(ch))
}

// rawAppendChar sets a single glyph, inserting the font's inter-character kern
// before it when the previous node is a character (TeX's font kern program).
func (e *Engine) rawAppendChar(list []node, ch rune) []node {
	if prev, ok := lastChar(list); ok {
		if k := e.curFont.kernSP(prev, ch); k != 0 {
			list = append(list, kernNode{width: k, font: true})
		}
	}
	w, h, d := e.curFont.charDimsSP(ch)
	// Every character set moves the space factor (tex.web §1034's
	// adjust_space_factor, at the top of the main loop), which is what makes the
	// space AFTER this character depend on what it was.
	e.adjustSpaceFactor(ch)
	return append(list, charNode{ch: ch, width: w, height: h, depth: d, srcLine: e.curSrcLine, size: e.curFont.sizePt(), face: e.curFont, color: e.curColor, covered: e.coveringDepth > 0})
}

// lastChar returns the rune of the trailing character node, if the list ends in
// one (so a kern can be inserted before the next character).
func lastChar(list []node) (rune, bool) {
	if len(list) > 0 {
		if c, ok := list[len(list)-1].(charNode); ok {
			return c.ch, true
		}
	}
	return 0, false
}

// beginParagraph starts a paragraph, optionally prefixing the \parindent box
// (an empty hbox of that width) as TeX does for an indented paragraph.
func (e *Engine) beginParagraph(indent bool) {
	e.inPar = true
	// \@afterheading with \@afterindentfalse (a heading whose beforeskip was negative,
	// which is every \section of the standard classes): the paragraph that follows is
	// not indented, once. See \gotexnoindentnext in classprims.go.
	if e.noIndentNext {
		indent = false
		e.noIndentNext = false
	}
	// TeX puts \parskip glue on the vertical list before a paragraph that begins
	// in vertical mode (it is discarded at a page top). \parskip is ~0 in the
	// standard classes, so this is a no-op for a plain article; but parskip.sty and
	// the Pandoc article preamble set it to a real length (e.g. 6pt plus 2pt) and
	// separate EVERY paragraph by it. Without the glue such a document packed the
	// inter-paragraph space onto the page and under-paginated. The glue is appended
	// only once the vertical list is non-empty, mirroring TeX's page-top discard for
	// the first paragraph; it sits in ADDITION to the interline glue the first line
	// then gets (prevDepth is left untouched), as TeX stacks \parskip and the
	// baselineskip between two paragraphs. It is suppressed once right after a
	// display: in TeX the text following \[…\]/equation/align resumes the SAME
	// paragraph, so no \parskip falls there — but this engine ends the paragraph at
	// a display and starts a fresh one for the trailing text, which would otherwise
	// insert a spurious \parskip after every display (hundreds of them, and hundreds
	// of surplus points, in a math paper that set \parskip).
	if e.mvlHasNodesBesidesPageCounter() && !e.suppressParskip {
		e.mvl = append(e.mvl, glueNode{spec: e.namedSkip("parskip")})
	}
	e.suppressParskip = false
	if indent {
		e.parList = append(e.parList, &boxNode{kind: hbox, width: e.parindent})
	}
	// Fire \everypar at the very start of the paragraph, before any of its text —
	// TeX inserts the hook tokens as horizontal material. Running them to
	// completion here (into parList) keeps them ahead of the character that began
	// the paragraph. inPar is already set, and inEverypar guards against a \par or
	// paragraph-start inside the hook re-triggering it.
	if len(e.everypar) > 0 && !e.inEverypar {
		hook := e.everypar
		e.inEverypar = true
		e.execToks(hook)
		e.inEverypar = false
	}
}

// execToks runs a token list to completion in the current stomach mode, stopping
// at a private sentinel rather than falling through to the base input. It routes
// each token through stepToken, so the tokens act exactly as if they appeared in
// the source at this point (used to fire \everypar).
func (e *Engine) execToks(ts []tok) {
	e.push(append(append([]tok(nil), ts...), sentinel))
	for e.err == nil {
		t, ok := e.getXToken()
		if !ok || (t.cs_ && t.cs == sentinel.cs) {
			return
		}
		if !e.stepToken(t) {
			return
		}
	}
}

// execCS performs one control-sequence token (an assignment or non-expandable
// primitive). It returns false on a fatal error (undefined cs). Expandable
// tokens never reach here — getXToken has already expanded them. Both the main
// loop and box building route control sequences through this one dispatch.
func (e *Engine) execCS(t tok) bool {
	m := e.meaningOf(t)
	if m == nil {
		if e.tolerant() {
			e.skipUndefined(t.cs)
			return true
		}
		e.fail("Undefined control sequence \\" + t.cs)
		return false
	}
	if m.kind == mPrim && m.name == "afterassignment" {
		m.prim(e)
		return true
	}
	// A \protected prefix applies to the definition it precedes and to nothing
	// else. It survives the other prefixes, which may come in any order, and is
	// consumed by the \def that follows; anything else ends it, so a stray
	// \protected cannot silently protect a later, unrelated macro. TeX reports
	// such a prefix as an error; ending it quietly is the tolerant equivalent
	// and leaves the following definition correct either way.
	if e.pendingProtected && !(m.kind == mPrim && keepsProtectedPrefix(m.name)) {
		e.pendingProtected = false
	}
	defer e.flushAfterAssignment(m)
	switch m.kind {
	case mCharDef:
		// \chardef\x=65 makes \x behave exactly as \char65 does: in horizontal
		// mode it typesets that character. Without this the token was readable
		// as a number and nothing else, so LaTeX's \# — a \chardef token, not a
		// macro — put nothing on the page. A \mathchardef token is deliberately
		// left alone: it names a class and family, not a glyph, and outside
		// math mode TeX rejects it rather than typesetting anything.
		if !m.mathChar {
			e.startChar(rune(m.code))
		}
	case mCountRef:
		e.countRefAssign(m.code, false) // \n=<v>
	case mDimenRef:
		e.dimenRefAssign(m.code, false) // \d=<dimen>
	case mSkipRef:
		e.skipRefAssign(m.code, false) // \s=<glue>
	case mToksRef:
		e.toksRefAssign(m.code) // \t{<toks>} or \t\otherreg
	case mFont:
		// ⛔⛔ AT THE SIZE IN FORCE, not at the size the face was bound with.
		// \rm/\bf/\it/\tt/\sf swap the FAMILY; they must not undo a size switch.
		// \section's style argument is {\normalfont\Large\bfseries} — size first,
		// series last — so selecting the bold face as it was bound put every heading
		// in every document back at body size. Measured against tectonic:
		// {\Large\bfseries …} came out at 9.96 where {\Large …} alone came out at
		// 13.95 and the reference gives 14.35 for both.
		e.runFontSwitch(m)
	case mPrim:
		if !isExpandable(m.name) {
			m.prim(e)
		}
	}
	return true
}

// skipUndefined handles an undefined control sequence in lenient mode: it tallies
// the name and swallows the command's likely argument block so a stray
// \somemacro[opt]{body} does not spill "opt"/"body" onto the page as text. The
// arity of an unknown macro is unknowable, so this is a heuristic: an optional
// star, then any run of immediately-following [optional] and {mandatory}
// arguments. A no-argument command (\somemacro Word) consumes nothing extra, so
// "Word" is typeset normally.
func (e *Engine) skipUndefined(name string) {
	if e.skippedCS == nil {
		e.skippedCS = map[string]int{}
	}
	e.skippedCS[name]++
	// optional star form (\cmd*)
	if t, ok := e.getNext(); ok {
		if t.cs_ || t.ch != '*' {
			e.back(t)
		}
	}
	// Inside a class or package body the arguments ARE discarded: nothing there is
	// content, and the alternative is a page of theme definitions (beamer's own
	// substrate types out its colour and template tables otherwise — measured, two
	// beamer tests went from 3 pages to 7). This is lenient recovery, not TeX; the
	// rule for where it may discard is "only where nothing is typeset".
	// …and the PREAMBLE is such a place too, which this missed. Nothing between
	// \documentclass and \begin{document} is typeset — LaTeX itself refuses text
	// there ("Missing \begin{document}") — so an undefined command's arguments are
	// as discardable as they are inside a package.
	//
	// Left standing they made a SPURIOUS FIRST PAGE. Corpus paper 2304.01951
	// \input{macros.tex} from its preamble, and macros.tex carries
	//
	//	\pgfdeclarelayer{background}
	//	\pgfsetlayers{background,main}
	//
	// which are undefined with GOTEX_PGF off. Their arguments were typeset, that text
	// opened a page, and the paper's real title page became page 2 — a page 1 holding
	// the words "background" and "background,main" and nothing else of the document.
	//
	// The e.hasClass guard is what keeps a FRAGMENT safe: a file with no
	// \documentclass (a body someone \inputs) has no preamble, so nothing there may
	// be discarded — that mistake reads as a smaller corpus (measure/TOOLS.md,
	// go-tex/engine#395).
	if e.inPkg || (e.hasClass && !e.inBody) {
		e.skipUndefinedArgs()
		return
	}
	// In the DOCUMENT the arguments are NOT read. tex.web's expand sends an
	// undefined control sequence to "Complain about an undefined macro"
	// (l.7693 → l.7723-7731): print the error, then continue — "and I'll forget
	// about whatever was undefined". It consumes nothing further, because an
	// undefined cs has no parameter text to read arguments by. The following {…} is
	// then an ordinary group and its contents are TYPESET.
	//
	// This engine used to swallow "any run of [optional] then {mandatory}
	// arguments" here too, which turned a missing definition into missing CONTENT:
	// \newcommand{\juanggr}[1]{\textcolor{black}{#1}} wrapping a paragraph,
	// undefined at use, took the paragraph with it — 257 characters cut out of the
	// middle of corpus paper 2304.01951 with no page-count change and every later
	// page identical, so only a glyph census could see it (go-tex/engine#302).
	// Measured over the 157-paper corpus: Sigma 348 → 344 and 89586 glyphs
	// recovered over 74 papers, four of which lose 3419 between them.
	//
	// Why \juanggr was undefined at all, and what is STILL open: the scan in
	// skipUndefinedArgs stops at the first token that is neither [ nor {, so
	// xkeyval's PLUS variant marker (\XKV@ifplus, xkeyval.tex:71, the twin of
	// \XKV@ifstar on line 70) ends it early — acmart.cls's sixteen
	// \define@boolkey+ blocks and its \define@choicekey*+ (l.49) each leave a
	// trailing {\PackageError…} group OPEN. The preamble then runs seventeen groups
	// deep, so every \newcommand in it is group-local and is rolled back when one
	// of those groups closes. Teaching the scan the plus marker cures the leak and
	// is measurably WORSE: Sigma 350 (+6) and 6269 fewer glyphs than this, because
	// the argument runs it then eats reach further. The four papers that lose
	// content here are all acmart, and all lose it that way. The real repair is to
	// implement the option machinery (\define@boolkey, \define@choicekey,
	// \DeclareOptionX, \ExecuteOptionsX — xkeyval), which 13 of the 157 corpus
	// papers use and which is also what puts the key lists on an acmart title page.
}

// skipUndefinedArgs consumes the LaTeX-shaped argument run after an undefined
// command name: any sequence of [optional] and {mandatory} groups, in either
// order. Used only inside a class or package body — see skipUndefined.
func (e *Engine) skipUndefinedArgs() {
	for {
		if _, ok := e.scanOptBracketToks(); ok {
			continue
		}
		e.skipOptSpace()
		t, ok := e.getNext()
		if !ok {
			return
		}
		if !t.cs_ && t.cat == catBegin {
			e.grabGroup()
			continue
		}
		e.back(t)
		return
	}
}

// SkippedCommands returns, for a lenient compile, how many times each undefined
// control sequence was skipped (empty when strict or when none were undefined).
// It lets a caller surface "these commands were dropped" after a preview compile.
func (e *Engine) SkippedCommands() map[string]int { return e.skippedCS }

// Diagnostics summarises what a lenient compile may have quietly lost. Beyond the
// undefined commands it skipped, it flags the signals of a SILENT swallow — content
// dropped with no undefined command at all: a runaway loop or exponential scan that
// tripped the guard, groups left open at the end of the document (an unbalanced {
// or \begingroup, the fingerprint of an eager-box or delimited-scan swallow), and a
// pagination explosion capped at maxPages. Aggregated over a corpus these surface
// problems SkippedCommands cannot see.
type Diagnostics struct {
	Skipped    map[string]int // undefined control sequences, by count (internal markers removed)
	Runaway    bool           // the expansion/argument runaway guard tripped
	OpenGroups int            // groups still open at end of the document (a likely swallow)
	PageCapHit bool           // pagination hit the maxPages backstop (a page-count explosion)
	// OverfullLines and UnderfullLines count the lines the breaker itself judged
	// bad in the paragraphs the document ACTUALLY GOT, and WorstOverfull is the
	// largest overflow among them, as a fraction of the line's shrink.
	//
	// ⛔ THE ENGINE KNEW THIS ALL ALONG AND SAID NOTHING. hasBadLine decides
	// which line-breaking pass to run and reached no caller — the same shape as
	// the \hangindent defect of #760, and worse, because an overfull line is the
	// single most common thing a real TeX complains about. See badbox.go for why
	// the thresholds are the breaker's own and not \hbadness/\hfuzz.
	OverfullLines  int
	UnderfullLines int
	WorstOverfull  float64
	// Messages is what the document itself said: the text of every \message and
	// \typeout, in order. A real TeX prints this to the terminal and the log, and
	// it is how a document (or a package) reports what it decided — which branch of
	// an \ifx it took, which driver it picked, what \the of a length says. The
	// engine collected it and no caller could see it, so a probe written the way TeX
	// documents it prints nothing, and a diagnosis has to typeset its answers onto a
	// page instead. Empty unless the document said something.
	Messages string
	// Shows is what \showthe asked to be shown, one "> value." per line.
	//
	// ⛔ IT IS SEPARATE FROM Messages BECAUSE TeX TREATS IT DIFFERENTLY. \message is
	// the document talking, and a caller may reasonably not want it; \showthe is a
	// DIAGNOSTIC the user asked for by name, and tex.web:23721-23726 writes it to the
	// log and the terminal whatever the interaction mode. Folding it into Messages put
	// it behind -messages, where our own measurement tooling could not see it: measure
	// dimens writes one \showthe per dimension and read ZERO of them, because the flag
	// it would have to pass is this engine's and not a real TeX's. (#686)
	Shows string
	// RunawayArgs counts the macro calls abandoned because a \par ended an argument
	// (tex.web §392/§396, parEndsArgument). It is an ALARM, not a feature gap: the
	// call is dropped, so whatever it would have set is gone. It used to be tallied
	// in Skipped under the error message itself, which the report then printed as a
	// command NAME — "\Paragraph ended before argument was complete", 44 of them on
	// one paper — so a corpus census read an error as the fifth most missing macro.
	RunawayArgs int
	// RunawayMacros counts those abandoned calls BY MACRO. The total alone says a
	// document lost something; the name says what, which is what makes the alarm
	// worth acting on.
	RunawayMacros map[string]int
	// UndefinedEnvs counts \begin{env} whose environment was undefined — a silent
	// no-op that never appears in Skipped (\csname coerces the missing \env to
	// \relax). Aggregated over a corpus it surfaces unimplemented environments
	// (math/float/theorem) whose bodies were then typeset in the wrong mode.
	UndefinedEnvs map[string]int

	// MathDropped tallies whole equations the go-tex/math layer refused and the engine
	// dropped, keyed by the unknown math command that triggered it ("\X") or "$math$"
	// for a non-command math error. This is invisible content loss INSIDE a formula:
	// one unrecognised token drops the entire equation. These are lifted out of Skipped
	// (which stays text-mode undefined commands) so a math feature gap is not conflated
	// with a missing text macro. nil/empty when no equation was dropped.
	MathDropped map[string]int

	// FontsSubstituted names the text-font packages the document asked for, mapped to
	// the face it wanted. The engine sets ONE built-in face, so every entry here is a
	// silent substitution of a different WIDTH — and width is what decides how many
	// words fit on a line, hence how long the document is. acmart's Linux Libertine
	// against our substitute measured 15.8% narrower per character, which is two
	// pages in eight (go-tex/engine#310). Reported because nothing else reveals it:
	// the package's macros are all defined, so it never appears in Skipped.
	FontsSubstituted map[string]string

	// FiguresDropped tallies figures whose file could not be loaded, keyed by cause
	// ("PDF figure, no rasteriser wired", "file not found", "unreadable or
	// unsupported format"). The engine still reserves a placeholder box, so this is
	// not lost layout — it is lost PICTURE, and the cause says whether the document
	// is at fault or the engine is. nil/empty when every figure loaded.
	FiguresDropped map[string]int

	// FontErrors are the errors a real TeX prints while loading a font at the size
	// the document asked for, in order, without "! " or the final period: "Improper
	// `at' size (3000.0pt), replaced by 10pt" (tex.web §1259), or "Dimension too
	// large" and "LaTeX Error: Font T1/lmr/m/n/-5 not found" for a size no font
	// declaration covers. The engine recovers as TeX does, at 10pt, and goes on.
	// Before this field the size was replaced SILENTLY: boundFontPt turned 3000pt
	// into 10pt and nothing told the caller (go-tex/engine#1074). nil when every
	// size the document asked for could be loaded.
	FontErrors []string

	// PackagesWithoutSty names the packages \usepackage asked for and for which no
	// .sty file could be resolved — not on the document's path, not in a support
	// tree, not embedded — so that nothing of them ran but what the engine itself
	// emulates. A package here that the document depends on is the cause behind its
	// skipped commands: the file was never read. Sorted. nil when every package
	// that is not emulated wholesale was found.
	PackagesWithoutSty []string

	// FilesMissing tallies files the document names and that are not there, keyed
	// by the command that asked: "\\input", "\\bibliography", "\\putbib". It is NOT
	// a missing command — every one of those is defined and RAN; what failed is
	// that the file is not in the submission. Tallied in Skipped, as they were,
	// the report printed "undefined command(s) skipped: \\input" over a corpus
	// where \\input works, and a census read that as an engine gap. nil/empty when
	// every named file was found.
	FilesMissing map[string]int

	// ExtraBrace tallies TeX's "Argument of \x has an extra }" recoveries, keyed by
	// the macro and the line, e.g. "\\use@pgfmodule (line 661)". It is a RECOVERY,
	// not a missing command, and it has its own field for the reason RunawayArgs
	// does: tallied in Skipped it was printed as a command NAME, so the report
	// offered "\Argument of \@authoropt has an extra }" as an undefined command and
	// a corpus census read a sentence as a macro. Same mistake, same fix.
	ExtraBrace map[string]int
	// ReadsOutsideTree counts the paths the DOCUMENT named that resolved outside the
	// directory the engine started in — an absolute path, or one that walked out with
	// ../ — by path. Reading a named file is what \input is for and this is not an
	// error; it is the fact a host compiling third-party documents needs in order to
	// refuse a result. Empty for every document that stays where it lives.
	ReadsOutsideTree map[string]int
	// AlignmentsAbandoned counts alignments dropped WHOLE because the mandatory
	// left brace was not found, keyed by the primitive ("\\halign"). It has its own
	// field for the reason every other alarm here does: nothing else could show it.
	// The primitive is defined and the preamble's commands are defined, so Skipped
	// stays empty; what reaches the page is the alignment's own source, preamble
	// included. \halign\bgroup — IEEEtran.cls writes exactly that for its author
	// block — put a stray "#" on a real paper's title page and made \noalign and
	// \everycr look undefined (#602). nil/empty when every alignment was entered.
	AlignmentsAbandoned map[string]int
	// ExpansionSteps is how many expansion steps the compile took, and
	// NoProgressPeak the longest run of them that read no new base input. The
	// guard that stops a runaway has TWO ceilings, and without these a reader
	// cannot tell which one a document is near — nor that it is near one at all
	// until it is over. A loop pins NoProgressPeak to the tight ceiling while
	// ExpansionSteps stays small; a document that is merely enormous does the
	// opposite. Reported for every compile, so the margin is visible BEFORE a
	// document crosses it.
	ExpansionSteps int
	NoProgressPeak int
	// ChurnPeak is the longest run of tokens read back from pending token lists
	// (macro bodies, tokens put back) with no token read from a source buffer
	// between them. It is the margin to the third ceiling, which counts tokens
	// where the two above count expansions: a loop whose every turn reads a long
	// replacement text — a \csname of two thousand letters — takes few steps and
	// would otherwise run a thousand times longer than the step ceilings allow.
	ChurnPeak int64
	// KerningIsAFloor says a face was used whose kerning this engine CANNOT FULLY
	// READ, so every kern figure in this compile is a floor and not a measurement.
	//
	// ⛔ IT BELONGS WITH THE SILENT-SWALLOW FLAGS ABOVE AND FOR THE SAME REASON.
	// kernSP asks go-opentype for the kern between two glyphs, and that is a PAIR
	// query: GPOS lookup types 7 (Contextual) and 8 (Chained Contextual) position
	// pairs too, and a pair query cannot evaluate them, because such a rule is
	// matched against the glyphs AROUND a position. The library skips those
	// subtables and answers 0 — the same 0 it gives for a pair the font
	// deliberately leaves alone. Nothing distinguished the two, which is #716: a
	// kerning defect of 1.12pt per "AV" invisible to every number this engine's
	// fidelity measurement steers by.
	//
	// ⚠ IT IS NOT A CLAIM THAT ANY KERN WAS WRONG. It says the figures are a
	// floor. Measured over the 81 fonts go-opentype/fonts bundles, 8 carry such
	// lookups — seven complex-script Noto faces and notosans.ttf, a general Latin
	// sans — so it is neither rare nor exotic. Whether it fires on a given
	// document's text, and by how much, this flag does not say.
	//
	// False for every font whose kerning is pair adjustment, which is the ordinary
	// case, and false for a face that cannot be asked at all (a test mock).
	KerningIsAFloor bool

	// RegistersExhausted counts allocations refused because that pool of
	// registers is full, keyed by kind (`\count`, `\dimen`, `\skip`, `\box`,
	// `\toks`).
	//
	// ⛔ A NON-EMPTY MAP MEANS THE DOCUMENT IS WRONG IN A WAY NOTHING ELSE
	// REPORTS. The name a \newcount could not satisfy stays UNDEFINED; whatever
	// used it reads 0 or vanishes, and the run completes normally. TeX stops at
	// this point with "No room for a new \count"; this engine carries on, which
	// is a deliberate choice (TestNewcounterExhaustion) — but a choice whose cost
	// was invisible until now.
	//
	// Measured 2026-11-15: loading the real tikz and calc leaves 86 of 256
	// `\count` registers and 230 of 256 `\box` (#788). A package-heavy paper
	// spends 86 quickly, so this is reached by real documents and not only by a
	// probe.
	RegistersExhausted map[string]int

	// RegistersOutOfRange counts register accesses whose index cannot exist in
	// any pool — negative, or at least registerPoolSize (eTeX's 32768) — keyed
	// by kind (`\count`, `\dimen`, `\skip`, `\box`).
	//
	// ⛔ EACH OF THESE USED TO BE A PANIC, NOT A TALLY. Measured at 39da8fe,
	// `\the\count300` took the process down with "index out of range [300] with
	// length 256": the bound lived as a literal at the write sites and was simply
	// absent from the reads. 300 is now an ordinary register, so what remains
	// here is a genuinely impossible index, which TeX answers with "Bad register
	// code" and refuses outright.
	//
	// A register inside the pool that nothing has written is not counted: it
	// holds its zero value legitimately, and counting it would report every
	// `\the\count` of a fresh register.
	RegistersOutOfRange map[string]int
}

// Diagnostics returns the compile's Diagnostics (see the type). Internal markers
// (the page-cap tally and the like) are lifted out of Skipped into their own flags.
func (e *Engine) Diagnostics() Diagnostics {
	skipped := map[string]int{}
	for k, v := range e.skippedCS {
		if strings.HasPrefix(k, "gotex@") {
			continue // internal markers, surfaced as flags instead of fake commands
		}
		if _, isMath := e.mathDropped[k]; isMath {
			continue // math drops are surfaced under MathDropped, not conflated here
		}
		if strings.HasPrefix(k, extraBracePrefix) {
			continue // a recovery, surfaced under ExtraBrace — see the field
		}
		skipped[k] = v
	}
	var extraBrace map[string]int
	for k, v := range e.skippedCS {
		if !strings.HasPrefix(k, extraBracePrefix) {
			continue
		}
		if extraBrace == nil {
			extraBrace = map[string]int{}
		}
		// Store what the reader needs to look at: the macro and the line, without
		// the sentence that was only ever there to be printed.
		extraBrace[strings.Replace(strings.TrimPrefix(k, extraBracePrefix), " has an extra }", "", 1)] = v
	}
	undefinedEnvs := map[string]int{}
	for k, v := range e.undefinedEnvs {
		undefinedEnvs[k] = v
	}
	var filesMissing map[string]int
	if len(e.filesMissing) > 0 {
		filesMissing = make(map[string]int, len(e.filesMissing))
		for k, v := range e.filesMissing {
			filesMissing[k] = v
		}
	}
	var figuresDropped map[string]int
	if len(e.figuresDropped) > 0 {
		figuresDropped = make(map[string]int, len(e.figuresDropped))
		for k, v := range e.figuresDropped {
			figuresDropped[k] = v
		}
	}
	var mathDropped map[string]int
	if len(e.mathDropped) > 0 {
		mathDropped = make(map[string]int, len(e.mathDropped))
		for k, v := range e.mathDropped {
			mathDropped[k] = v
		}
	}
	var regExhausted map[string]int
	if len(e.regExhausted) > 0 {
		regExhausted = make(map[string]int, len(e.regExhausted))
		for k, v := range e.regExhausted {
			regExhausted[k] = v
		}
	}
	var regBadIndex map[string]int
	if len(e.regBadIndex) > 0 {
		regBadIndex = make(map[string]int, len(e.regBadIndex))
		for k, v := range e.regBadIndex {
			regBadIndex[k] = v
		}
	}
	var alignAbandoned map[string]int
	if len(e.alignAbandoned) > 0 {
		alignAbandoned = make(map[string]int, len(e.alignAbandoned))
		for k, v := range e.alignAbandoned {
			alignAbandoned[k] = v
		}
	}
	return Diagnostics{
		Skipped:          skipped,
		FilesMissing:     filesMissing,
		Runaway:          e.runaway,
		OpenGroups:       len(e.groups),
		PageCapHit:       e.skippedCS["gotex@pagelimit"] > 0,
		OverfullLines:    e.badBox.overfull,
		UnderfullLines:   e.badBox.underfull,
		WorstOverfull:    e.badBox.worst,
		Messages:         e.out.String(),
		Shows:            e.shows.String(),
		RunawayArgs:      e.runawayArgs,
		RunawayMacros:    e.runawayMacros,
		UndefinedEnvs:    undefinedEnvs,
		MathDropped:      mathDropped,
		FontsSubstituted: e.fontSubst,
		FiguresDropped:   figuresDropped,
		ExtraBrace:       extraBrace,
		FontErrors:       slices.Clone(e.fontErrors),

		PackagesWithoutSty: slices.Sorted(maps.Keys(e.pkgNoSty)),
		ReadsOutsideTree:   e.readsOutside,

		AlignmentsAbandoned: alignAbandoned,

		ExpansionSteps:  e.steps,
		NoProgressPeak:  max(e.noProgPeak, e.noProgSteps),
		ChurnPeak:       max(e.churnPeak, e.popped-e.churnBase),
		KerningIsAFloor: e.kerningIsAFloor,

		RegistersExhausted:  regExhausted,
		RegistersOutOfRange: regBadIndex,
	}
}

// stepOverrun tallies one expansion step and reports whether the runaway guard
// should trip. Two independent conditions fire it: the absolute ceiling
// (stepLimit — a coarse backstop) and the tight-loop guard. The latter measures
// TeX-style forward progress by watching e.bpos, the mouth's position in the base
// input: every step taken with e.bpos unmoved bumps noProgSteps, and any advance
// of e.bpos resets it. A non-terminating expansion churns the input stack without
// reading new base input, so noProgSteps climbs to tightLimit in a fraction of a
// second; a legitimate document keeps consuming base input, which resets the
// counter long before it reaches tightLimit, so it never false-trips.
func (e *Engine) stepOverrun() bool {
	e.steps++
	if e.bpos > e.progBpos { // the mouth consumed new base input: real forward progress
		e.progBpos = e.bpos
		if e.noProgSteps > e.noProgPeak {
			e.noProgPeak = e.noProgSteps
		}
		e.noProgSteps = 0
		e.traceHead = e.traceHead[:0] // the loop, if one starts, starts after here
	} else {
		e.noProgSteps++
	}
	// ⛔ WHICH ceiling fired is the whole diagnosis, and reporting both the same
	// way cost seven weeks once: go-tex/engine#360 read "possible infinite loop"
	// on a document that had no loop at all, concluded the pgf path layer failed
	// to advance, and raised the no-progress ceiling tenfold — the ceiling that
	// was never the binding one. Measured on 2405.11065: at twenty times the
	// no-progress ceiling the compile stops at the SAME byte with the same seven
	// pages; raising the ABSOLUTE one instead renders all eighteen with no trip.
	//
	// The no-progress test comes first because it is the specific one: it means
	// the input stopped moving, which is what a loop looks like. Exhausting the
	// absolute ceiling while the input kept advancing is a document that needs
	// more budget than it was given, which is not the same failure and must not
	// be reported as one.
	switch {
	case e.noProgSteps > e.tightLimit:
		e.tripCeiling = "no-progress"
		return true
	case e.steps > e.stepLimit:
		e.tripCeiling = "absolute"
		return true
	}
	return false
}

// churnPerStep sizes the token-churn ceiling from the no-progress one: a run of
// tokens read from pending lists with no token read from a character buffer
// trips at tightLimit × churnPerStep. Deriving it keeps the two ceilings in
// step, so a caller that raises NoProgressLimit (NoProgressLimitHeavy) raises
// this one by the same factor, and a test that lowers tightLimit lowers it.
//
// The count is of WORK, not of distinct tokens: a token put back with e.back and
// read again is counted again, and so is every token of a list a scanner backs
// out. The factor below was set from peaks measured with that same counting.
const churnPerStep = 50

// contextPollTokens is how many list tokens pass between two polls of
// Options.Context. ctx.Err() is a mutex and a load, far too dear per token; one
// poll per 4096 keeps a cancelled compile's latency in microseconds.
const contextPollTokens = 4096

// churnCheckpoint is called when e.popped reaches e.nextCheck. It trips the
// churn ceiling, or stops the compile when Options.Context is done, and
// otherwise sets the next value of e.popped to call it at. Returning true means
// the input has been discarded and getNextRaw must report the end.
//
// The value is a single number so the hot path stays one compare. It may come
// round EARLY — a turn to the buffer (scan) moves churnBase forward without moving
// nextCheck — and then it only recomputes; it can never come round late,
// because nothing moves churnBase backward.
func (e *Engine) churnCheckpoint() bool {
	limit := int64(math.MaxInt64)
	if t := int64(e.tightLimit); t > 0 && t <= math.MaxInt64/churnPerStep {
		limit = t * churnPerStep
	}
	if e.popped-e.churnBase > limit {
		e.tripCeiling = "token churn"
		e.tripRunaway()
		return true
	}
	next := int64(math.MaxInt64)
	if e.churnBase <= math.MaxInt64-limit-1 {
		next = e.churnBase + limit + 1
	}
	if e.ctx != nil {
		if err := e.ctx.Err(); err != nil {
			e.stopForContext(err)
			return true
		}
		next = min(next, e.popped+contextPollTokens)
	}
	e.nextCheck = next
	return false
}

// stopForContext ends the compile because Options.Context is done.
//
// ⛔ IT STOPS EVEN IN LENIENT MODE, like tripCapacity and unlike tripRunaway:
// the caller who set a deadline asked for the compile to END, and a lenient
// render that carried on would be the one thing the deadline exists to prevent.
// The error wraps the context's own, so errors.Is(err, context.DeadlineExceeded)
// holds; an error already recorded is kept beside it rather than lost.
//
// A caller that restores a saved input state after a nested read (ifthen.go,
// image.go, format.go) can bring tokens back after the stop; the next poll
// stops again, and the error is then recorded only once.
func (e *Engine) stopForContext(cause error) {
	e.haltInput()
	if errors.Is(e.err, cause) {
		return
	}
	err := fmt.Errorf("texengine: compile stopped at line %d: %w", e.curSrcLine, cause)
	if e.err == nil {
		e.err = err
	} else {
		e.err = errors.Join(e.err, err)
	}
}

// printTrace prints a trace with runs collapsed: a loop repeats one macro
// thousands of times, and one line each would push the CALLER — the interesting
// line — out of the report.
func printTrace(names []string) {
	for i := 0; i < len(names); {
		j := i
		for j < len(names) && names[j] == names[i] {
			j++
		}
		if j-i > 1 {
			fmt.Fprintf(traceOut, "    \\%s  x%d\n", names[i], j-i)
		} else {
			fmt.Fprintf(traceOut, "    \\%s\n", names[i])
		}
		i = j
	}
}

// traceRunaway turns on the report below. A runaway is the hardest failure this
// engine produces to read: the error names the line the document DIED on, which is
// almost never the line at fault (a pgf module that loops says "\end{document}").
// With GOTEX_TRACE=1 the last expansions are printed instead, and the loop names
// itself — the macro that repeats is the one at the top of the report.
var traceRunaway = os.Getenv("GOTEX_TRACE") != ""

// traceOut is where that report goes. A variable so a test can read it back.
var traceOut io.Writer = os.Stderr

const traceDepth = 400

// tripRunaway halts expansion when the step/depth guard fires: it discards the
// pending input so the loop unwinds, and (in strict mode only) records the error.
// In tolerant mode the partial document built so far is still rendered.
func (e *Engine) tripRunaway() {
	if traceRunaway {
		fmt.Fprintf(traceOut, "gotex: runaway at %d:%d\n", e.curSrcLine, e.curSrcCol)
		fmt.Fprintf(traceOut, "  FIRST expansions after the input last moved forward:\n")
		printTrace(e.traceHead)
		fmt.Fprintf(traceOut, "  LAST expansions:\n")
		printTrace(e.trace)
		e.printInputStack()
	}
	e.runaway = true
	e.haltInput()
	if !e.tolerant() {
		e.fail(e.runawayReason())
	}
}

// runawayReason reports the EVIDENCE and names both readings of it, rather than
// choosing between them.
//
// ⛔ TWO THINGS THIS MUST NOT DO, each learned from a measurement.
//
// It must not report only "possible infinite loop". That message sent
// go-tex/engine#360 after the pgf path layer for seven weeks on arXiv 2405.11065,
// which has no loop: raising the no-progress ceiling twentyfold stops the compile
// at the same byte with the same 7 pages of 18, while raising the ABSOLUTE
// ceiling renders all 18 and trips nothing. The counters are in the message
// because without them there is nothing to reason from.
//
// And it must not announce WHICH failure it is from which ceiling fired. A real
// loop trips the absolute ceiling first whenever that ceiling is set lower than
// the no-progress one — which is what every test that lowers stepLimit does, and
// TestRunawayGuardStrict (a genuine \def\lx{\lx}\lx) caught exactly that claim
// being false. Nor do the counters settle it: a single tikzDevice \path of
// thousands of coordinates spends tens of millions of steps reading no new input,
// which is also what a loop looks like. The engine cannot tell them apart, so it
// says what it saw and names the knob that does tell them apart.
func (e *Engine) runawayReason() string {
	return fmt.Sprintf("runaway expansion: stopped after %d expansion steps, %d of them since the input last advanced, "+
		"and %d tokens replayed since a source token was last read "+
		"(ceiling reached: %s). Either a non-terminating expansion, or a document that needs more than the budget it was "+
		"given — one large tikzDevice picture does this. Raising Options.StepLimit and Options.NoProgressLimit "+
		"(StepLimitHeavy, NoProgressLimitHeavy) tells the two apart: a loop stops at the same place however high they go",
		e.steps, e.noProgSteps, e.popped-e.churnBase, e.tripCeiling)
}

// tripCapacity ends the run because one paragraph grew past maxParNodes.
//
// ⛔ IT STOPS EVEN IN LENIENT MODE, which the runaway guard does not. Lenient is
// "recover and carry on", and that is right for a missing macro: the document
// still has content to typeset. It is wrong for a capacity blow-up, because the
// thing that overflowed is still there to overflow again — measured, the engine
// trips, clears its input, refills and trips again, so memory stays bounded by
// the ceiling while the RUN never ends. At 200_000 nodes it used 89 MB and still
// had to be killed at 90 seconds; at 5_000_000, 1.6 GB and the same.
//
// The reference does the same thing: TeX raises "capacity exceeded" and halts.
func (e *Engine) tripCapacity() {
	e.runaway = true
	e.haltInput()
	e.fail(fmt.Sprintf("capacity exceeded: one paragraph grew past %d nodes "+
		"(a macro that expands exponentially, or a runaway that produces text)", maxParNodes))
}

// maxInOpen is the reference's limit on files open at once: TeX Live's
// texmf.cnf sets max_in_open = 15 ("simultaneous input files and error
// insertions"), and TeX halts with "text input levels=15" past it.
//
// ⛔ NO OTHER CEILING SEES A FILE THAT \input S ITSELF. Opening a level costs no
// expansion step, resets the no-progress counter (pushInputLevelKind) and turns
// the mouth to a new buffer, which closes the churn run; maxInputDepth counts
// token lists, not files. Measured before this limit (go-tex/engine#1115
// review): `\input x ` in x.tex ran with 0 steps and a no-progress peak of 0
// while the heap grew ~37 MB/s, and only Options.Context ended it.
const maxInOpen = 15

// tripInputLevels ends the run because a file was opened past maxInOpen. It
// stops even in lenient mode for the reason tripCapacity does: what overflowed
// is still there to overflow again.
func (e *Engine) tripInputLevels() {
	e.runaway = true
	e.haltInput()
	e.fail(fmt.Sprintf("capacity exceeded: text input levels=%d "+
		"(a file that reads itself in, directly or through others)", maxInOpen))
}

// tripTokenCapacity ends the run because one replacement text grew past
// maxTokenList. It stops even in lenient mode for the reason tripCapacity does:
// what overflowed is still there to overflow again.
func (e *Engine) tripTokenCapacity() {
	e.runaway = true
	e.haltInput()
	e.fail(fmt.Sprintf("capacity exceeded: one replacement text grew past %d tokens "+
		"(a macro that expands exponentially inside \\edef, \\message or \\write)", maxTokenList))
}

// tripNameCapacity ends the run because the document asked for more control
// sequences than maxControlSequences. It stops even in lenient mode for the
// reason tripCapacity does: what overflowed is still there to overflow again,
// and here that is the \csname loop itself, which would keep asking.
func (e *Engine) tripNameCapacity() {
	e.runaway = true
	e.haltInput()
	e.fail(fmt.Sprintf("capacity exceeded: the document asked for more than %d control sequences "+
		"(a loop defining one per turn, as \\expandafter\\def\\csname …\\endcsname does)", maxControlSequences))
}

// printInputStack prints what the mouth was about to READ when the guard fired.
//
// The expansion trace says which macros were spinning; it does not say what they
// were spinning ON, and a loop in a lookahead like \pgfutil@ifnextchar is decided
// entirely by the token in front of it. Reading the stack named the site of a
// corpus truncation in one run: the top frame held pgfmath's unit test, the frame
// below it three pending \fi, and the base buffer sat on the space before
// \tapeblock inside a TikZ \matrix — which is the construct to look at
// (go-tex/engine#410). Nothing in the expansion list said any of that.
//
// Each frame prints its length and its first tokens, deepest (innermost) first,
// with the base buffer last because that is where a scan that never advances
// leaves the reader.
func (e *Engine) printInputStack() {
	fmt.Fprintf(traceOut, "  INPUT the mouth was about to read (depth %d):\n", len(e.lists))
	const frames, toks = 5, 12
	for i := len(e.lists) - 1; i >= 0 && i > len(e.lists)-1-frames; i-- {
		l := e.lists[i]
		n := len(l)
		if n > toks {
			n = toks
		}
		fmt.Fprintf(traceOut, "    [%d] %d token(s): %s\n", i, len(l), e.toksToString(l[:n]))
	}
	if len(e.lists) > frames {
		fmt.Fprintf(traceOut, "    … %d deeper frame(s)\n", len(e.lists)-frames)
	}
	b := e.bpos
	if b < 0 {
		b = 0
	}
	if b > len(e.base) {
		b = len(e.base)
	}
	end := b + 60
	if end > len(e.base) {
		end = len(e.base)
	}
	fmt.Fprintf(traceOut, "    source at %d: %q\n", b, string(e.base[b:end]))
}

func (e *Engine) fail(msg string) {
	if e.err == nil {
		e.err = SourceError{Line: e.curSrcLine, Col: e.curSrcCol, Msg: msg}
	}
}

// ── scanning helpers used by primitives ─────────────────────────────────────

// scanInt scans an optional-signed integer (decimal, or \count register, or
// `\char, or a \chardef'd cs).
func (e *Engine) scanInt() int {
	e.skipOptSpace()
	sign := 1
	for {
		t, ok := e.getXToken()
		if !ok {
			return 0
		}
		if t.is('+', catOther) {
			continue
		}
		if t.is('-', catOther) {
			sign = -sign
			continue
		}
		if t.is(' ', catSpace) {
			continue
		}
		// \count register?
		if t.cs_ {
			if m := e.eq[t.cs]; m != nil {
				if m.kind == mCharDef {
					return sign * m.code
				}
				// A box-register handle from \newbox is a register *number*: TeX
				// allocates it with \chardef, so \box\mybox, \wd\mybox and
				// \setbox\mybox all read it as the integer it stands for.
				if m.kind == mBoxRef {
					return sign * m.code
				}
				if m.kind == mCountRef {
					return sign * e.getCount(m.code)
				}
				if m.kind == mPrim && m.name == "count" {
					return sign * e.getCount(e.scanInt())
				}
				// TeX coerces an internal dimension (or glue) to an integer: its
				// value in scaled points. \number\pgf@x and \ifnum\wd0>0 both
				// rely on it, and a package that computes with lengths uses it
				// constantly.
				if e.isInternalDimen(t) && m.name != "dimexpr" {
					e.back(t)
					v, _ := e.scanDimenValue(false)
					return sign * v
				}
				if m.kind == mPrim && m.name == "catcode" {
					return sign * e.catValue(e.scanInt())
				}
				if m.kind == mPrim && m.name == "sfcode" {
					return sign * e.sfcodeOf(rune(e.scanInt()))
				}
				if m.kind == mPrim && m.name == "spacefactor" {
					return sign * e.spaceFactor
				}
				if m.kind == mPrim && m.name == "lastpenalty" {
					return sign * e.lastPenalty()
				}
				if m.kind == mPrim && m.name == "hyphenchar" {
					return sign * e.scanHyphenChar()
				}
				if m.kind == mPrim {
					if v, ok := e.groupQuery(m.name); ok {
						return sign * v
					}
				}
				if m.kind == mPrim && m.name == "numexpr" {
					return sign * e.scanExpr(false)
				}
				if m.kind == mPrim && m.name == "dimexpr" {
					// A dimension used where an integer is wanted coerces to its
					// value in scaled points, as TeX's <internal dimen> does.
					return sign * e.scanExpr(true)
				}
			}
		}
		// TeX's alphabetic constant: `<character> or `<single-character control
		// sequence> is that character's code. It is how a source names a character
		// it cannot write as a number — \catcode`\%=14, \lccode`\a=`\A,
		// \chardef\bslash=`\\ — so a package that sets any catcode needs it.
		if t.is('`', catOther) {
			return sign * e.scanCharCode()
		}
		// TeX's HEXADECIMAL and OCTAL constants (tex.web §445): "<hex digits> and
		// '<octal digits>. A hexadecimal digit is 0-9 or an UPPERCASE A-F; TeX stops at
		// anything else and leaves it in the stream, which is why "1f reads as 1 and
		// then typesets an f — checked against tectonic, where that lowercase f is what
		// produces "Missing \begin{document}".
		//
		// ⛔ Without these the scanner returned 0 AND left the constant in the stream, so
		// the digits were typeset as prose: 2603.18955 writes
		// \mathchardef\emptyset="001F in its preamble and the string "001F came out on
		// page 1, ahead of the title. Measured on 999 papers: 296 hexadecimal constants
		// over 51 papers and 18 octal ones over 2 — 52 papers in all — and they sit on
		// the primitives a symbol setup is made of: \mathchardef 95, \mathcode 24,
		// \chardef 9.
		if t.is('"', catOther) {
			return sign * e.scanRadixDigits(16)
		}
		if t.is('\'', catOther) {
			return sign * e.scanRadixDigits(8)
		}
		if !t.cs_ && t.ch >= '0' && t.ch <= '9' {
			n := int(t.ch - '0')
			for {
				u, uk := e.peekXToken()
				if uk && !u.cs_ && u.ch >= '0' && u.ch <= '9' {
					n = n*10 + int(u.ch-'0')
					continue
				}
				if uk && !(u.cat == catSpace) {
					e.back(u)
				}
				break
			}
			return sign * n
		}
		e.back(t)
		return 0
	}
}

// scanRadixDigits reads the digits of a hexadecimal or octal constant, TeX's way: it
// consumes digits of the radix and stops at the first token that is not one, putting that
// token back unless it is the single optional space a constant may be followed by
// (tex.web §445). An empty run is the number zero, as TeX's "Missing number" recovery is.
func (e *Engine) scanRadixDigits(radix int) int {
	n := 0
	for {
		u, ok := e.peekXToken()
		if !ok {
			return n
		}
		d, isDigit := radixDigit(u, radix)
		if !isDigit {
			if u.cat != catSpace {
				e.back(u)
			}
			return n
		}
		n = n*radix + d
	}
}

// radixDigit reports the value of a token used as a digit of the given radix. Only a
// character token counts, and only an UPPERCASE letter serves as a hexadecimal digit —
// TeX's <hexadecimal digit> is 0-9 or A-F, so "1f is the number 1 followed by a letter f.
func radixDigit(t tok, radix int) (int, bool) {
	if t.cs_ {
		return 0, false
	}
	switch {
	case t.ch >= '0' && t.ch <= '9':
		if d := int(t.ch - '0'); d < radix {
			return d, true
		}
	case radix == 16 && t.ch >= 'A' && t.ch <= 'F':
		return int(t.ch-'A') + 10, true
	}
	return 0, false
}

// assignmentPrims are the primitives that perform an assignment, after which a
// token saved by \afterassignment is inserted (TeX §1269). A register alias
// (\pgf@x=…) assigns too and is handled by kind, not by name.
var assignmentPrims = map[string]bool{
	"def": true, "gdef": true, "edef": true, "xdef": true, "let": true,
	"futurelet": true, "global": true, "chardef": true, "countdef": true,
	"dimendef": true, "skipdef": true, "toksdef": true, "newcount": true,
	"newdimen": true, "newskip": true, "newtoks": true, "newbox": true,
	"count": true, "dimen": true, "skip": true, "toks": true, "catcode": true,
	"advance": true, "multiply": true, "divide": true, "setbox": true,
	"font": true, "hsize": true, "vsize": true, "parindent": true,
	"baselineskip": true, "leftskip": true, "rightskip": true, "sfcode": true,
	"hskip": true, "vskip": true, "wd": true, "ht": true, "dp": true,
	"columnsep": true, "columnseprule": true,
}

// flushAfterAssignment inserts the token \afterassignment saved, once the
// assignment it was waiting for has been performed. TeX keeps exactly one such
// token, and it is inserted after the assignment, not before — which is what
// lets a macro see the value that was just assigned (pgf uses it to resume a
// scanner right after \let\next= has swallowed a token).
func (e *Engine) flushAfterAssignment(m *meaning) {
	if e.afterToken == nil {
		return
	}
	switch m.kind {
	case mCountRef, mDimenRef, mSkipRef, mToksRef, mFont:
	case mPrim:
		if !assignmentPrims[m.name] {
			return
		}
	default:
		return
	}
	t := *e.afterToken
	e.afterToken = nil
	e.back(t)
}

// scanCharCode reads the character after a ` : a character token gives its own
// code, and a control sequence gives the code of its single character (TeX reads
// this token unexpanded, so `\a is the letter a even when \a is a macro). A
// multi-letter control sequence is not a character constant and yields zero.
func (e *Engine) scanCharCode() int {
	t, ok := e.getNext()
	if !ok {
		return 0
	}
	code := 0
	if t.cs_ {
		r := []rune(t.cs)
		if len(r) != 1 {
			return 0
		}
		code = int(r[0])
	} else {
		code = int(t.ch)
	}
	e.skipOneOptSpace()
	return code
}

// unitRatio maps a physical unit keyword to TeX's exact (num, denom) ratio to
// points (§458 set_conversion). pt/sp are handled specially in scanDimen.
var unitRatio = map[string][2]int{
	"in": {7227, 100},
	"pc": {12, 1},
	"cm": {7227, 254},
	"mm": {7227, 2540},
	"bp": {7227, 7200},
	"dd": {1238, 1157},
	"cc": {14856, 1157},
}

const unity = 65536 // scaled points per point

// scanSign consumes optional leading spaces and +/- signs, returning the net sign.
func (e *Engine) scanSign() int {
	sign := 1
	for {
		t, ok := e.getXToken()
		if !ok {
			return sign
		}
		if t.is('+', catOther) {
			continue
		}
		if t.is('-', catOther) {
			sign = -sign
			continue
		}
		if t.is(' ', catSpace) {
			continue
		}
		e.back(t)
		return sign
	}
}

// spaceGlueOf is the interword glue for one face: the face's own advance, with any
// \fontdimen 2/3/4 a document assigned to it taking precedence. TeX keeps these in
// the font's parameter array and reads the glue from it (tex.web §433: the space
// factor path uses font_info[2..4]), so an assignment is not advice — it IS the
// glue from that point on.
func (e *Engine) spaceGlueOf(f fontFace) glueSpec {
	g := f.spaceSP()
	if v, ok := e.fontDimens[f][2]; ok {
		g.width = v
	}
	if v, ok := e.fontDimens[f][3]; ok {
		g.stretch = v
	}
	if v, ok := e.fontDimens[f][4]; ok {
		g.shrink = v
	}
	return g
}

// spaceGlue is spaceGlueOf for the current font.
func (e *Engine) spaceGlue() glueSpec { return e.spaceGlueOf(e.curFont) }

// setFontDimen records \fontdimen<n><font>=<dimen> for a face.
func (e *Engine) setFontDimen(f fontFace, n, v int) {
	if f == nil {
		return
	}
	if e.fontDimens == nil {
		e.fontDimens = map[fontFace]map[int]int{}
	}
	if e.fontDimens[f] == nil {
		e.fontDimens[f] = map[int]int{}
	}
	e.fontDimens[f][n] = v
}

// scanDimen scans an optional-signed dimension and returns scaled points. It
// accepts a decimal factor plus a unit (pt, pc, in, bp, cm, mm, dd, cc, sp), a
// \dimen register, or a \dimendef'd alias — using TeX's exact sp arithmetic.
func (e *Engine) scanDimen() int {
	e.skipOptSpace()
	sign := e.scanSign()
	v, _ := e.scanDimenValue(false)
	return sign * v
}

// scanDimenValue reads one (unsigned) dimension value, returning its scaled-point
// size and glue order (0 = finite pt; 1/2/3 = fil/fill/filll when inf is true).
func (e *Engine) scanDimenValue(inf bool) (int, int) {
	t, ok := e.getXToken()
	if !ok {
		return 0, 0
	}
	if t.cs_ {
		if m := e.eq[t.cs]; m != nil {
			switch {
			case m.kind == mDimenRef:
				return e.getDimen(m.code), 0
			// A skip register / LaTeX length used where a rigid <dimen> is wanted
			// coerces to its natural width component (TeX's glue→dimen coercion),
			// so \parbox{\len}, \framebox[\len] and \setlength{\x}{\len} all work.
			case m.kind == mSkipRef:
				return e.getSkip(m.code).width, 0
			case m.kind == mPrim && m.name == "skip":
				return e.getSkip(e.scanInt()).width, 0
			case m.kind == mPrim && m.name == "dimexpr":
				return e.scanExpr(true), 0
			case m.kind == mPrim && m.name == "numexpr":
				// An integer expression used as a dimension is a number of scaled
				// points, matching \dimexpr <number>sp.
				return e.scanExpr(false), 0
			case m.kind == mPrim && m.name == "dimen":
				return e.getDimen(e.scanInt()), 0
			case m.kind == mPrim && isFontCharDim(m.name):
				return e.fontCharDim(m.name), 0
			case m.kind == mPrim && m.name == "fontdimen":
				return e.scanFontDimen(), 0
			case m.kind == mPrim && m.name == "wd":
				return e.boxDim('w'), 0
			case m.kind == mPrim && m.name == "ht":
				return e.boxDim('h'), 0
			case m.kind == mPrim && m.name == "dp":
				return e.boxDim('d'), 0
			case m.kind == mPrim && m.name == "hsize":
				return e.hsize, 0
			case m.kind == mPrim && m.name == "textwidth":
				return e.fullWidth(), 0
			case m.kind == mPrim && m.name == "columnwidth":
				return e.columnWidthValue(), 0
			case m.kind == mPrim && m.name == "linewidth":
				return e.lineWidthValue(), 0
			case m.kind == mPrim && m.name == "vsize":
				return e.vsize, 0
			case m.kind == mPrim && m.name == "parindent":
				return e.parindent, 0
			// The glue engine-parameters coerce to their natural width when read as
			// a rigid <dimen> — TeX's glue→dimen coercion. Without this a bare
			// \baselineskip where a dimension is wanted (the divisor of
			// \divide\@tempdima\baselineskip, or \setlength\x{\baselineskip}) reads
			// as zero and is left in the input to run as a spurious assignment: the
			// standard classes compute \textheight as a whole number of
			// \baselineskip that way, so the miss both zeroed \baselineskip and
			// broke the page-height arithmetic. Mirrors coerceInternalDimen.
			case m.kind == mPrim && m.name == "baselineskip":
				return e.baselineskip, 0
			case m.kind == mPrim && m.name == "leftskip":
				return e.leftskip.width, 0
			case m.kind == mPrim && m.name == "rightskip":
				return e.rightskip.width, 0
			case m.kind == mPrim && m.name == "lastskip":
				return e.lastSkip().width, 0
			}
			// An internal INTEGER here is the FACTOR of the dimension, not the
			// dimension itself: TeX's <dimen> is <factor><unit of measure>, and the
			// factor may be a count register or a \chardef'd constant, with the unit
			// following it — \dimen0=\count0\dimen1 is count0 times dimen1, and
			// \setlength\textheight{\@tempcnta\baselineskip} is how a class states
			// a height in lines.
			//
			// The unit must itself be a dimension for the factor to be read: TeX
			// also accepts a spelled-out one (\dimen0=\count0 pt is five points
			// when count0 is five), but taking that here disturbs a class file's
			// own parse in a way not yet understood, and every source that relies
			// on this writes the dimension form. When no dimension follows, the
			// input is put back untouched and the caller sees what it would have
			// seen before.
			if e.isInternalInteger(t) {
				e.back(t)
				mark := e.markInput()
				n := e.scanInt()
				if e.upcomingInternalDimen() {
					return e.applyUnit(n, 0), 0
				}
				e.restoreInput(mark)
				return 0, 0
			}
		}
		e.back(t)
		return 0, 0
	}
	if (t.ch >= '0' && t.ch <= '9') || t.ch == '.' || t.ch == ',' {
		e.back(t)
		intPart, f := e.scanDecimalSP() // integer part, 16-bit fraction
		if inf {
			if order := e.scanFil(); order > 0 {
				e.skipOneOptSpace()
				return intPart*unity + f, order
			}
		}
		return e.applyUnit(intPart, f), 0
	}
	e.back(t)
	return 0, 0
}

// isInternalInteger reports whether a control sequence denotes an integer, so it
// can serve as the factor of a dimension.
func (e *Engine) isInternalInteger(t tok) bool {
	m := e.eq[t.cs]
	if m == nil {
		return false
	}
	switch m.kind {
	case mCountRef, mCharDef:
		return true
	case mPrim:
		switch m.name {
		case "count", "numexpr", "catcode", "lccode", "uccode":
			return true
		case "currentgrouplevel", "currentgrouptype":
			return true
		}
	}
	return false
}

// upcomingInternalDimen reports whether the input begins with a control sequence
// that denotes a dimension, without consuming anything. That is the unit a factor
// taken from an integer register is measured in — \setlength\textheight{\@tempcnta
// \baselineskip}, \pgfmath@ya=\c@pgfmath@counta\pgfmath@y — and restricting the
// factor form to it keeps every other reading of an integer untouched.
func (e *Engine) upcomingInternalDimen() bool {
	e.skipOptSpace()
	t, ok := e.getXToken()
	if !ok {
		return false
	}
	e.back(t)
	return t.cs_ && e.isInternalDimen(t)
}

// inputMark is a position in the input: where the mouth stands in the base text
// and what is stacked above it.
type inputMark struct {
	bpos  int
	lists [][]tok
}

// markInput records where the input stands, so a scanner can read ahead and then
// put back exactly what it read. Only the stack of pending lists is copied — the
// lists themselves are never written to, only sliced down as they are read.
func (e *Engine) markInput() inputMark {
	return inputMark{bpos: e.bpos, lists: append([][]tok(nil), e.lists...)}
}

// restoreInput returns the input to a recorded position.
func (e *Engine) restoreInput(m inputMark) {
	e.bpos = m.bpos
	e.lists = m.lists
}

// scanFil matches a "fil", "fill", or "filll" infinite-glue unit, returning its
// order (1/2/3) or 0 if the upcoming tokens are not such a keyword (backed out).
func (e *Engine) scanFil() int {
	e.skipOptSpace()
	var buf []tok
	backOut := func() int {
		for k := len(buf) - 1; k >= 0; k-- {
			e.back(buf[k])
		}
		return 0
	}
	for _, w := range []rune{'f', 'i', 'l'} {
		t, ok := e.getXToken()
		if !ok {
			return backOut()
		}
		buf = append(buf, t)
		if t.cs_ || lower(t.ch) != w {
			return backOut()
		}
	}
	order := 1
	for order < 3 {
		t, ok := e.getXToken()
		if ok && !t.cs_ && lower(t.ch) == 'l' {
			order++
			buf = append(buf, t)
			continue
		}
		if ok {
			e.back(t)
		}
		break
	}
	return order
}

// scanDecimalSP reads a non-negative decimal and returns its integer part and the
// fractional part as a 16-bit value (TeX round_decimals: 0.d1d2… × 65536 rounded).
func (e *Engine) scanDecimalSP() (int, int) {
	intPart := 0
	var digs []int
	seenDot := false
	for {
		t, ok := e.getXToken()
		if !ok {
			break
		}
		if !t.cs_ && (t.ch == '.' || t.ch == ',') && !seenDot {
			seenDot = true
			continue
		}
		if !t.cs_ && t.ch >= '0' && t.ch <= '9' {
			if seenDot {
				if len(digs) < 17 { // TeX keeps at most 17 fraction digits
					digs = append(digs, int(t.ch-'0'))
				}
			} else {
				intPart = intPart*10 + int(t.ch-'0')
			}
			continue
		}
		e.back(t)
		break
	}
	return intPart, roundDecimals(digs)
}

// roundDecimals converts fraction digits to a 16-bit value (TeX §102).
func roundDecimals(digs []int) int {
	a := 0
	for k := len(digs) - 1; k >= 0; k-- {
		a = (a + digs[k]*(2*unity)) / 10
	}
	return (a + 1) / 2
}

// applyUnit converts an integer part + 16-bit fraction to scaled points given the
// unit keyword that follows (TeX §453–458). Defaults to pt if none is recognised.
func (e *Engine) applyUnit(intPart, f int) int {
	e.skipOptSpace()
	// Optional "true" prefix (TeX's magnification-independent units, e.g. .5truein).
	// The engine has no \mag, so a true<unit> length equals the plain <unit>; consume
	// the keyword and fall through to the ordinary unit scan. TeX scans the unit with
	// its own scan_keyword calls, each of which skips leading spaces, so a space
	// between "true" and the unit (e.g. "9.0 true in", common in class files like
	// tmlr.sty) must be skipped here too — otherwise the space is misread as the unit
	// and the length silently defaults to pt, wrecking the page geometry.
	if e.scanKeyword("true") {
		e.skipOptSpace()
	}
	a, ok := e.getXToken()
	if !ok {
		return intPart*unity + f // bare number ⇒ pt
	}
	if a.cs_ {
		// <factor><internal dimen>, e.g. 6\p@ = 6×1pt. The internal dimen provides
		// the unit; the factor (intPart.f) scales it. Common throughout real class
		// files (\@plus 1.5\p@, \leftmargini 2.5em stored as \p@ multiples).
		e.back(a)
		if v, isDimen := e.coerceInternalDimen(); isDimen {
			e.skipOneOptSpace()
			return int((int64(intPart)*int64(v)*unity + int64(f)*int64(v)) / unity)
		}
		e.back(a)
		return intPart*unity + f // a real cs that is not a dimen ⇒ bare number is pt
	}
	b, ok := e.getXToken()
	if !ok || b.cs_ {
		if ok {
			e.back(b)
		}
		e.back(a)
		return intPart*unity + f
	}
	key := string([]rune{lower(a.ch), lower(b.ch)})
	switch {
	case key == "pt":
		e.skipOneOptSpace()
		return intPart*unity + f
	case key == "sp":
		e.skipOneOptSpace()
		return intPart // sp is already scaled; fraction is dropped
	case key == "em" || key == "ex" || key == "mu":
		// Font-relative units: 1em is the font's quad (\fontdimen6), 1ex its
		// X-HEIGHT (\fontdimen5, tex.web §455 "The x-height for cur_font" and
		// §10675: "param[5]=x_height is the size of one ex in the font"), and
		// 18mu = 1em (TeXbook ch. 18 — the math unit, taken from family 2).
		//
		// ⛔⛔ 1ex WAS HALF THE FONT SIZE, and that is 16% too big. Measured
		// against the reference at 10pt, Latin Modern:
		//
		//	        ours    reference
		//	1ex     5.0pt     4.31pt
		//	1em    10.0pt    10.0pt
		//	3.5ex  17.5pt    15.085pt
		//	2.3ex  11.5pt     9.913pt
		//
		// Every dimension a class states in ex was out by that much, and
		// \@startsection states both of a heading's skips that way: article's
		// \section is {-3.5ex plus -1ex minus -.2ex}{2.3ex plus .2ex}, so each
		// heading took 4.00pt MORE vertical space than the reference gives it.
		//
		// ⭐ That error was hiding another one of the opposite sign. Our \@gxhead
		// ended the heading's paragraph OUTSIDE the style group, worth −5.978pt per
		// heading, so the two together left a visible symptom of only −1.99pt — see
		// classprims.go and go-tex/engine#620. Fixing either one alone makes
		// headings worse; both together land on the reference.
		//
		// TeX admits mu only in math glue and reports "Illegal unit of measure
		// (mu inserted)" elsewhere (tex.web §8987); left unrecognised here the two
		// letters went BACK into the input and were typeset. A class that sets
		// \thinmuskip = 3mu / \medmuskip = 4mu / \thickmuskip = 5mu in its
		// preamble (oupau.cls:101-103) therefore printed "mu mu mu" on the title
		// page of every document using it.
		e.skipOneOptSpace()
		size := 10.0
		if e.curFont != nil {
			size = e.curFont.sizePt()
		}
		coeff := intPart*unity + f // the decimal coefficient × unity
		switch key {
		case "ex":
			// coeff is in units of 1/unity, so the product is scaled back by it.
			// Truncating is what TeX does (§455 goes through xn_over_d, which
			// drops the remainder).
			q, _ := xnOverD(coeff, e.exHeightSP(), unity)
			return q
		case "mu":
			// Truncating, as the "ex" arm above does and for the same reason: TeX
			// takes these through xn_over_d (§455), which drops the remainder.
			return int(float64(coeff) * size / 18)
		}
		return int(float64(coeff) * size)
	default:
		if r, isUnit := unitRatio[key]; isUnit {
			e.skipOneOptSpace()
			num, den := r[0], r[1]
			q, rem := xnOverD(intPart, num, den)
			f = (num*f + unity*rem) / den
			return q*unity + f
		}
	}
	e.back(b)
	e.back(a)
	return intPart*unity + f
}

// xnOverD returns the quotient and remainder of x*n/d (TeX §107, for x ≥ 0 and
// values within int64 — sufficient for dimension scanning).
func xnOverD(x, n, d int) (int, int) {
	xn := int64(x) * int64(n)
	return int(xn / int64(d)), int(xn % int64(d))
}

// glueSpec is a TeX glue quantity: a natural width plus stretch and shrink, each
// with an order (0 = finite pt, 1/2/3 = fil/fill/filll). All sizes are in sp.
type glueSpec struct {
	width, stretch, shrink    int
	stretchOrder, shrinkOrder int
}

// scanGlue scans a glue: <dimen> [plus <dimen or fil>] [minus <dimen or fil>], or
// an internal glue register / \skipdef'd alias copied whole.
func (e *Engine) scanGlue() glueSpec {
	e.skipOptSpace()
	// An internal glue quantity (\skip register or \skipdef alias) is copied whole.
	if t, ok := e.getXToken(); ok {
		if t.cs_ {
			if m := e.eq[t.cs]; m != nil {
				switch {
				case m.kind == mSkipRef:
					return e.getSkip(m.code)
				case m.kind == mPrim && m.name == "skip":
					return e.getSkip(e.scanInt())
				}
			}
		}
		e.back(t)
	}
	sign := e.scanSign()
	w, _ := e.scanDimenValue(false)
	// A \skip register or \skipdef'd alias used directly as a glue value.
	g := glueSpec{width: sign * w}
	if e.scanKeyword("plus") {
		s := e.scanSign()
		v, o := e.scanDimenValue(true)
		g.stretch, g.stretchOrder = s*v, o
	}
	if e.scanKeyword("minus") {
		s := e.scanSign()
		v, o := e.scanDimenValue(true)
		g.shrink, g.shrinkOrder = s*v, o
	}
	return g
}

// coerceInternalDimen reads a control sequence that denotes an internal dimension
// (a \newdimen register or dimen parameter, a \newskip register coerced to its
// width, or a \dimen/\skip/\wd/\ht/\dp primitive) and returns its value in sp. On a
// non-dimen (or non-cs) token it backs out and returns ok=false, so a caller can
// fall back. It is the unit half of TeX's <factor><internal dimen> (e.g. 6\p@).
func (e *Engine) coerceInternalDimen() (int, bool) {
	t, ok := e.getXToken()
	if !ok {
		return 0, false
	}
	if t.cs_ {
		if m := e.eq[t.cs]; m != nil {
			switch {
			case m.kind == mDimenRef:
				return e.getDimen(m.code), true
			case m.kind == mSkipRef:
				return e.getSkip(m.code).width, true
			case m.kind == mPrim && m.name == "dimen":
				return e.getDimen(e.scanInt()), true
			case m.kind == mPrim && m.name == "skip":
				return e.getSkip(e.scanInt()).width, true
			case m.kind == mPrim && m.name == "wd":
				return e.boxDim('w'), true
			case m.kind == mPrim && m.name == "ht":
				return e.boxDim('h'), true
			case m.kind == mPrim && m.name == "dp":
				return e.boxDim('d'), true
			case m.kind == mPrim && m.name == "fontdimen":
				return e.scanFontDimen(), true
			case m.kind == mPrim && m.name == "hsize":
				return e.hsize, true
			case m.kind == mPrim && m.name == "textwidth":
				return e.fullWidth(), true
			case m.kind == mPrim && m.name == "columnwidth":
				return e.columnWidthValue(), true
			case m.kind == mPrim && m.name == "linewidth":
				return e.lineWidthValue(), true
			case m.kind == mPrim && m.name == "vsize":
				return e.vsize, true
			case m.kind == mPrim && m.name == "parindent":
				return e.parindent, true
			case m.kind == mPrim && m.name == "baselineskip":
				return e.baselineskip, true
			case m.kind == mPrim && m.name == "leftskip":
				return e.leftskip.width, true
			case m.kind == mPrim && m.name == "rightskip":
				return e.rightskip.width, true
			case m.kind == mPrim && m.name == "lastskip":
				return e.lastSkip().width, true
			case m.kind == mPrim && m.name == "dimexpr":
				return e.scanExpr(true), true
			}
		}
	}
	e.back(t)
	return 0, false
}

// scanKeyword tries to match the literal word (case-insensitively) after optional
// spaces, consuming it on success and backing out every token on failure.
func (e *Engine) scanKeyword(word string) bool {
	e.skipOptSpace()
	var buf []tok
	restore := func() bool {
		for k := len(buf) - 1; k >= 0; k-- {
			e.back(buf[k])
		}
		return false
	}
	// Match with expansion (as TeX does), so a keyword produced by a macro is seen:
	// LaTeX's \@plus expands to " plus" and \@minus to " minus". Skip a leading
	// space that such an expansion introduces before the first letter.
	leading := true
	for _, w := range word {
		t, ok := e.peekXToken()
		for leading && ok && t.cat == catSpace && !t.cs_ {
			buf = append(buf, t)
			t, ok = e.peekXToken()
		}
		leading = false
		if !ok {
			return restore()
		}
		buf = append(buf, t)
		if t.cs_ || lower(t.ch) != w {
			return restore()
		}
	}
	return true
}

// skipOneOptSpace consumes a single optional trailing space (TeX eats one space
// after a unit keyword).
func (e *Engine) skipOneOptSpace() {
	t, ok := e.getNext()
	if ok && !(t.cat == catSpace && !t.cs_) {
		e.back(t)
	}
}

func lower(r rune) rune {
	if r >= 'A' && r <= 'Z' {
		return r + 32
	}
	return r
}

// scanCSName reads the next token and returns the name to define (\def\foo → foo).
// An active character (catcode 13, e.g. ~) is a legal definition target in TeX —
// \def~{…} and \let~=\cs both work — so it maps to the same eq key that meaningOf
// looks it up under; without this an active char scanned here returned "", so the
// LaTeX kernel's `\let~=\nobreakspace` (the interword tie) defined nothing and ~
// produced no space at all.
func (e *Engine) scanCSName() string {
	t, ok := e.getNext()
	if !ok {
		return ""
	}
	if t.cs_ {
		return t.cs
	}
	if t.cat == catActive {
		return activeName(t.ch)
	}
	return ""
}

// activeName is the eq-table key under which an active character's meaning lives.
// meaningOf reads it and scanCSName writes it, so they must agree.
func activeName(ch rune) string { return "~active~" + string(ch) }

// scanEquals consumes an optional '='.
func (e *Engine) scanEquals() {
	e.skipOptSpace()
	t, ok := e.getXToken()
	if ok && !t.is('=', catOther) {
		e.back(t)
	}
}

// scanDefText reads a macro's parameter text (up to the opening brace) and its
// body (the balanced group).
func (e *Engine) scanDefText() (params, body []tok) {
	for {
		t, ok := e.getNext()
		if !ok {
			return
		}
		if t.cat == catBegin && !t.cs_ {
			break
		}
		if t.cat == catParam && !t.cs_ {
			n, ok := e.getNext()
			if !ok {
				continue
			}
			if n.cat == catBegin && !n.cs_ {
				// TeX's "#{": a parameter text ending in # is delimited by the
				// opening brace, which the macro does NOT consume — it is left in
				// the input, where it also opens the macro's own body. LaTeX's
				// \@yargd@f builds an n-argument definition this way, so without
				// it \newcommand's kernel path (and everything etoolbox defines on
				// top of it) silently defines nothing.
				params = append(params, tok{ch: '{', cat: catParam})
				body = e.scanBody()
				return
			}
			params = append(params, tok{ch: n.ch, cat: catParam})
			continue
		}
		params = append(params, t)
	}
	body = e.scanBody()
	return
}

// scanBody reads a macro replacement text (the balanced group), converting
// #<digit> into a parameter marker and ## into a literal #.
func (e *Engine) scanBody() []tok {
	depth := 1
	var g []tok
	for {
		t, ok := e.getNext()
		if !ok {
			return g
		}
		switch {
		case t.cat == catBegin && !t.cs_:
			depth++
		case t.cat == catEnd && !t.cs_:
			depth--
			if depth == 0 {
				return g
			}
		case t.cat == catParam && !t.cs_:
			n, ok := e.getNext()
			if !ok {
				return g
			}
			switch {
			case n.cat == catParam && !n.cs_:
				// ## → a single #, kept as a PARAMETER character (catParam), not catOther:
				// TeX's halving preserves the #'s parameter-ness so a nested definition
				// scanned from this body (amsart's \def\@andlistc##1{…##1…} inside
				// \newcommand\nxandlist) still sees #1 as a parameter. A stray # that
				// reaches the stomach is typeset as '#' by stepToken / the box builder.
				g = append(g, tok{ch: '#', cat: catParam}) // ## → #
			case !n.cs_ && n.ch >= '1' && n.ch <= '9':
				g = append(g, tok{ch: n.ch, cat: catParam}) // #digit → parameter
			default:
				// Neither ## nor a parameter number. TeX reports "Illegal parameter
				// number in definition of \x", BACKS THE TOKEN UP (back_error) and
				// keeps the # itself (tex.web §479). Consuming it instead is how a
				// single # ate a document: in
				//
				//	\edef\r{\take#}
				//
				// the } was swallowed as if it were a parameter number, the body scan
				// ran past the end of the group, and everything after it was absorbed
				// into the definition. That line is pgf's, verbatim — the parser
				// module reads # the same way it reads any other token — so the whole
				// module was lost with the rest of the file.
				e.back(n)
				g = append(g, t)
			}
			continue
		}
		g = append(g, t)
	}
}

// toksToString renders a token list to a string (for \message, \the, …).
func (e *Engine) toksToString(ts []tok) string {
	var b strings.Builder
	for _, t := range ts {
		switch {
		case t.cs_:
			b.WriteString("\\" + t.cs)
			if isWord(t.cs) {
				b.WriteByte(' ')
			}
		case t.cat == catParam:
			b.WriteByte('#')
			b.WriteRune(t.ch)
		default:
			b.WriteRune(t.ch)
		}
	}
	return b.String()
}

func isWord(s string) bool {
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')) {
			return false
		}
	}
	return s != ""
}

// keepsProtectedPrefix reports whether a primitive may stand between \protected
// and the definition it applies to: the other prefixes, in any order, and the
// four definition forms that consume it.
func keepsProtectedPrefix(name string) bool {
	switch name {
	case "protected", "long", "outer", "global", "def", "edef", "gdef", "xdef":
		return true
	}
	return false
}

// recordMissingFile tallies a file the document named and that is not there.
//
// The command is not the problem: \input, \bibliography and \putbib are all
// defined here and all RAN — they simply found nothing to read. Recorded in
// skippedCS, as they were, the report printed them under "undefined command(s)
// skipped", so a census of the 154-paper corpus listed "\input, 9 papers, 9
// occurrences" among the commands the engine lacks. It does not lack \input.
// Strict mode already said the right thing ("input file not found: …"); this is
// the lenient tally saying it too.
func (e *Engine) recordMissingFile(cmd string) {
	if e.filesMissing == nil {
		e.filesMissing = map[string]int{}
	}
	e.filesMissing[cmd]++
}
