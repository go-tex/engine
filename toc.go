// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

// This file implements LaTeX's \tableofcontents (and \listoffigures /
// \listoftables) through the same two-pass, .aux-style mechanism the engine
// already uses for \label/\ref (see crossref.go and api.go). On the first
// (auxiliary) pass every numbered \section/\subsection and every \caption runs
// the \@tocentry primitive, which records a tocEntry (kind, level, number,
// title, and the main-vertical-list index where the material landed). After the
// aux pass the page each entry falls on is computed from the assembled pages
// (finalizeTOCPages), and the entry table is carried into the render pass —
// exactly as the label table is — where \tableofcontents typesets it.
//
// Page numbers are the classic multi-pass approximation LaTeX also lives with:
// they are the pages the sections occupied on the AUXILIARY pass, which did not
// yet contain the (space-consuming) contents list itself. A contents list long
// enough to spill onto extra pages can therefore shift later sections by a page
// relative to the numbers printed — the same instability real LaTeX resolves by
// running two or three times. The numbers are never invented: an entry that
// could not be placed reports page 0 (printed blank), not a fabricated value.

import (
	"strconv"
	"strings"
)

// tocEntry is one recorded contents line. kind selects the list it belongs to:
// "toc" for \tableofcontents (sections/subsections), "figure" for
// \listoffigures, "table" for \listoftables. level nests the entry (1 = section,
// 2 = subsection); number is the fully-expanded label (e.g. "2" or "2.1");
// title is the heading/caption text. marker is the len(mvl) at the moment the
// entry was recorded, from which page is derived after the aux pass.
type tocEntry struct {
	kind   string
	level  int
	number string
	title  string // detokenized, re-typeset for the on-page contents list
	// plainTitle is title with markup and accents resolved to clean Unicode text,
	// for a PDF bookmark /Title (a detokenized title would show literal \name and
	// accent commands as mojibake; see pdfstring.go).
	plainTitle string
	// classNumber is the number a class wrote into the entry itself, without
	// \numberline (amsart, \part). The list sets it as part of title; the
	// structure export reads it here.
	classNumber string
	// bookmarkLead is that number as hyperref writes it ahead of the title in a
	// bookmark ("1. ", "Appendix A. ", "I "). plainTitle stays the title alone.
	bookmarkLead string
	marker       int
	page         int
	// list is the \l@<list> that shapes an entry whose name is not a sectioning
	// level ("appendix"); empty for every other entry.
	list string
	// beyondDepth marks a heading deeper than tocdepth where it stood: hyperref,
	// whose bookmarksdepth defaults to tocdepth, writes no bookmark for it.
	beyondDepth bool
}

// bookmarkTitle is the string the PDF outline shows for the entry.
func (te tocEntry) bookmarkTitle() string { return trimSpaces(te.bookmarkLead + te.plainTitle) }

// doTOCEntry implements \@tocentry{kind}{level}{number}{title}: it appends a
// tocEntry recording where in the main vertical list the sectioning/caption
// material begins, so the two-pass machinery can later typeset it with a page
// number. It is emitted by the (redefined) \@nsection/\@nsubsection/\caption
// macros — only their NUMBERED forms, so \section* never reaches here, matching
// LaTeX (starred sections are absent from the contents list).
func (e *Engine) doTOCEntry() {
	kind := e.readBraceGroupString()
	level, _ := strconv.Atoi(trimSpaces(e.readBraceGroupString()))
	number := e.readBraceGroupString()
	title, plain := e.readTitleGroupBoth()
	if kind == "toc" && e.tocShort != nil {
		title, plain = e.tocShort.title, e.tocShort.plainTitle
		e.tocShort = nil
	}
	e.tocEntries = append(e.tocEntries, tocEntry{
		kind:        kind,
		level:       level,
		number:      number,
		title:       title,
		plainTitle:  plain,
		marker:      len(e.mvl),
		beyondDepth: kind == "toc" && level > e.counterValue("c@tocdepth"),
	})
	e.emitTOCStructure(e.tocEntries[len(e.tocEntries)-1])
}

// doTOCShort implements \gotex@tocshort{Short}: the optional argument of the base
// \section/\subsection (latex.go, \gotex@secopt) is what the contents list and the
// bookmark show, while the mandatory one is what is typeset. The next toc \@tocentry
// takes it in place of its own title, and \gotex@tocshortclear drops one a heading
// that records nothing left behind.
func (e *Engine) doTOCShort() {
	title, plain := e.readTitleGroupBoth()
	if !e.tocLongOnly {
		e.tocShort = &tocEntry{title: title, plainTitle: plain}
	}
}

// tocAddLevels are the only names \addcontentsline records, and the levels they
// take. \chapter and \part are not \@startsection-based in any class — they call
// \addcontentsline themselves (book.cls:318,359) — so nothing else records them,
// and a book's contents list came out with no chapters in it at all.
//
// The sectioning names are recorded too (an unnumbered section a document adds to
// the contents by hand, \section*{…}\addcontentsline{toc}{section}{…}, was missing),
// but a numbered section already reaches the table by its own route (\@gxnum in
// classprims.go), so an entry that repeats the previous one at the same place is
// dropped. Captions are not recorded here at all: the redefined \caption has them.
var tocAddLevels = map[string]int{
	"part": -1, "chapter": 0,
	"section": 1, "subsection": 2, "subsubsection": 3, "paragraph": 4, "subparagraph": 5,
}

// "appendix" is recorded too. No standard class defines \l@appendix, but
// \addcontentsline writes the line whatever the name, and hyperref bookmarks it at
// level 0 (measured with mutool on tectonic's output); the outline here does not,
// as for every level-0 entry (pdfkit.AddOutlineItem takes levels from 1). See
// tocList.

// numberlineEnd is what \numberline{N} leaves after the number (classkernel.go),
// so the recorder can tell the entry's number from its title. A class writes the
// two as one argument: "\numberline{3}The Third Chapter".
const numberlineEnd = `\csname gotex@numberlineend\endcsname`

// doAddContentsLine implements \addcontentsline{kind}{name}{text} for the names
// in tocAddLevels. The number, when the class supplied one, arrives inside the
// text wrapped in \numberline and is split back out here, so it lands in its own
// box in the contents list instead of running into the title.
func (e *Engine) doAddContentsLine() {
	kind := trimSpaces(e.readBraceGroupString())
	name := trimSpaces(e.readBraceGroupString())
	toks := e.readTitleGroup()
	text, plain := titleToString(toks), e.plainTitle(toks)
	level, ok := tocAddLevels[name]
	list := ""
	if name == "appendix" {
		level, ok, list = 0, true, name
	}
	if kind != "toc" || !ok {
		return
	}
	classNumber, bookmarkLead := "", ""
	if num, rest, lead, ok := e.splitClassNumber(name, toks); ok {
		classNumber, bookmarkLead, plain = e.plainTitle(num), lead, e.plainTitle(rest)
	}
	number, title := splitNumberline(text)
	// A numbered section already reached the table by its own route (\@gxnum), so a
	// class that ALSO calls \addcontentsline for it, at the same place with the same
	// title, must not list it twice. What this records for a section is what nothing
	// else does: the entry a document writes by hand after \section*, and the ones a
	// class's own sectioning commands write.
	if level >= 1 && len(e.tocEntries) > 0 {
		if last := e.tocEntries[len(e.tocEntries)-1]; last.marker == len(e.mvl) && last.title == title {
			return
		}
	}
	// The plain rendering (for a PDF bookmark) drops control sequences, so the
	// marker is not in it and the number is simply glued to the front: "1One".
	// Take it off by the number the detokenized text yielded.
	plainTitle := trimSpaces(strings.TrimPrefix(trimSpaces(plain), number))
	e.tocEntries = append(e.tocEntries, tocEntry{
		kind:         "toc",
		level:        level,
		number:       number,
		title:        title,
		plainTitle:   plainTitle,
		classNumber:  classNumber,
		bookmarkLead: bookmarkLead,
		marker:       len(e.mvl),
		list:         list,
		beyondDepth:  level > e.counterValue("c@tocdepth"),
	})
	e.emitTOCStructure(e.tocEntries[len(e.tocEntries)-1])
}

// amsartTOCCommands are what amsart.cls (\@tocwriteb) wraps an entry in:
// \toc<name>{Name}{number}{title}.
var amsartTOCCommands = map[string]bool{
	"tocpart": true, "tocchapter": true, "tocappendix": true, "tocsection": true,
	"tocsubsection": true, "tocsubsubsection": true, "tocparagraph": true,
	"tocsubparagraph": true,
}

// splitClassNumber separates the number from the title in an entry a class wrote
// without \numberline: amsart's \toc<name>{Name}{number}{title}, and the
// \thepart\hspace{1em}title of \@part (classes.dtx).
//
// lead is what hyperref's bookmark puts in front of that title: for amsart,
// \HyPsd@tocsection (hyperref.dtx) is
// `\if @#2@\else\if @#1@\else#1 \fi#2. \fi #3`; for a part, \HyPsd@hspacetest
// turns the positive \hspace into \space.
func (e *Engine) splitClassNumber(name string, toks []tok) (number, title []tok, lead string, ok bool) {
	for i, t := range toks {
		switch {
		case !t.cs_:
			continue
		case amsartTOCCommands[t.cs]:
			var args [3][]tok
			j := i + 1
			for k := range args {
				end := skipOneGroup(toks, j)
				if end == j {
					return nil, nil, "", false
				}
				args[k], j = groupBody(toks, j, end), end
			}
			if num := e.plainTitle(args[1]); num != "" {
				lead = num + ". "
				if word := e.plainTitle(args[0]); word != "" {
					lead = word + " " + lead
				}
			}
			return args[1], args[2], lead, true
		case t.cs == "hspace" && name == "part":
			end := skipOneGroup(toks, i+1)
			// Only the part's own number: a hand-written \hspace is spacing.
			thepart := e.toksToString(e.expandList([]tok{{cs_: true, cs: "thepart"}}))
			if e.plainTitle(toks[:i]) != thepart || e.toksToString(toks[i+1:end]) != "{1em}" {
				return nil, nil, "", false
			}
			return toks[:i], toks[end:], thepart + " ", true
		}
	}
	return nil, nil, "", false
}

// plainTitle is the bookmark rendering of a title's tokens.
func (e *Engine) plainTitle(toks []tok) string {
	return e.tokensToPlainText(e.expandForBookmark(toks))
}

// splitNumberline separates "<number>\gotex@numberlineend<title>" into its two
// halves. Text with no marker is all title and carries no number, which is what
// an unnumbered chapter (\frontmatter, or \c@secnumdepth below zero) produces.
func splitNumberline(s string) (number, title string) {
	i := strings.Index(s, numberlineEnd)
	if i < 0 {
		return "", trimSpaces(s)
	}
	return trimSpaces(s[:i]), trimSpaces(s[i+len(numberlineEnd):])
}

// readTitleGroupBoth reads a {…} title group once and returns it two ways: the
// detokenized string the on-page contents list re-typesets (like
// readBraceGroupString), and a clean plain-text rendering for a PDF bookmark
// (see pdfstring.go). Reading once keeps the two in step and consumes the group
// exactly once.
func (e *Engine) readTitleGroupBoth() (detok, plain string) {
	toks := e.readTitleGroup()
	return titleToString(toks), e.plainTitle(toks)
}

// readTitleGroup reads a {…} title group, expanded as a moving argument.
func (e *Engine) readTitleGroup() []tok {
	e.skipOptSpace()
	t, ok := e.getNext()
	if !ok || !(t.cat == catBegin && !t.cs_) {
		if ok {
			e.back(t)
		}
		return nil
	}
	// Twice: a \label written in the title is dropped before expansion; one that a
	// macro brings in (\ml{} = \label{a}) only shows up after it, as \gotex@rawlabel.
	return dropLabels(e.expandMoving(dropLabels(e.grabGroup())))
}

// titleToString is toksToString for a title that is retokenised later: an engine
// internal (\gotex@vspace, which a robust command expanded to) is written
// \csname…\endcsname, because the plain \name form re-reads as \gotex followed by
// "@vspace" and is undefined. That includes the numberline marker, which
// splitNumberline cuts on in this form (numberlineEnd).
//
// ONLY the engine's own names: any other @ name (natbib's \NAT@ctype, \z@) is
// written as toksToString writes it. A \csname there turns a replayed
// \let\NAT@ctype\z@ into \let\csname…, which printed five more characters than
// main on 2402.04711. Those names are LaTeX internals that only expansion of a robust
// command exposes; the cure is to keep robust commands from expanding there.
func titleToString(ts []tok) string {
	var b strings.Builder
	for _, t := range ts {
		switch {
		case t.cs_ && strings.HasPrefix(t.cs, "gotex@"):
			b.WriteString("\\csname " + t.cs + "\\endcsname ")
		case t.cs_:
			b.WriteString("\\" + t.cs)
			if isWord(strings.ReplaceAll(t.cs, "@", "")) {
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

// dropLabels removes every \label{…} from a title that is about to be written to
// the contents. pdflatex writes the title through \protected@write, where \label
// is not protected: it expands to a write of its own, which is not a write at all
// in that context, so the label is never defined and nothing of it reaches the
// .toc/.lof line (read with pdflatex: `\section[Short \label{s1} S]{Long}` leaves
// "Short  S" in the .toc and \ref{s1} undefined; likewise for \caption). Expanding
// it here instead put \gotex@rawlabel into the title string, which the list then
// retokenised as the undefined \gotex.
func dropLabels(ts []tok) []tok {
	out := make([]tok, 0, len(ts))
	for i := 0; i < len(ts); i++ {
		t := ts[i]
		if t.cs_ && (t.cs == "label" || t.cs == "gotex@rawlabel") {
			j := i + 1
			for j < len(ts) && ts[j].cat == catSpace && !ts[j].cs_ {
				j++
			}
			if j < len(ts) && ts[j].cat == catBegin && !ts[j].cs_ {
				for depth := 0; j < len(ts); j++ {
					if ts[j].cs_ {
						continue
					}
					if ts[j].cat == catBegin {
						depth++
					} else if ts[j].cat == catEnd {
						if depth--; depth == 0 {
							break
						}
					}
				}
				i = j
				continue
			}
		}
		out = append(out, t)
	}
	return out
}

// readBraceGroupString reads a {…} group and returns its content fully expanded
// to a string (like doLabel does for \@currentlabel). A missing group yields "".
func (e *Engine) readBraceGroupString() string {
	e.skipOptSpace()
	t, ok := e.getNext()
	if !ok || !(t.cat == catBegin && !t.cs_) {
		if ok {
			e.back(t)
		}
		return ""
	}
	return e.toksToString(e.expandList(e.grabGroup()))
}

// tocList returns the entries to typeset for a given list kind, preferring the
// table carried from the aux pass (tocSource, with page numbers resolved) and
// falling back to whatever the current run has collected so far. The fallback
// makes a single-engine run (no two-pass) still render whatever precedes the
// command, which is what direct callers and tests rely on.
func (e *Engine) tocList(kind string) []tocEntry {
	// A real class asks for its list by FILE name — \@starttoc{lof} for the list of
	// figures, {lot} for tables (latex.ltx: \listoffigures calls \@starttoc{lof}) —
	// while an entry records the caption type \@captype gave it. Without this
	// mapping \listoffigures and \listoftables came out as a heading with nothing
	// under it, whatever the document contained.
	switch kind {
	case "lof":
		kind = "figure"
	case "lot":
		kind = "table"
	}
	src := e.tocSource
	if src == nil {
		src = e.tocEntries
	}
	// \tocdepth keeps only the sectioning levels up to it: the class's \l@section opens
	// with \ifnum #1>\c@tocdepth \else … \fi (article.cls:529), tested when the contents
	// list is READ, so the value in force at \tableofcontents is the one that counts. Part
	// (-1) and chapter (0) always pass at the default depth; the lists of figures and
	// tables have no depth.
	depth := e.counterValue("c@tocdepth")
	var out []tocEntry
	for _, en := range src {
		level := en.level
		if en.list != "" {
			// The depth test lives inside \l@<list>: \@dottedtocline's is on its own
			// first argument, and a class with no such macro has none at all.
			level = e.dottedLevel(en.list)
		}
		if en.kind != kind || (kind == "toc" && level > depth) {
			continue
		}
		out = append(out, en)
	}
	return out
}

// dottedLevel is the level \l@<name> hands \@dottedtocline, or 0 when it is not
// one: the entry then passes at every tocdepth of 0 or more.
func (e *Engine) dottedLevel(name string) int {
	m := e.eq["l@"+name]
	if m == nil || m.kind != mMacro {
		return 0
	}
	i := indexOfCS(m.body, "@dottedtocline")
	if i < 0 {
		return 0
	}
	g, _, ok := braceGroupAt(m.body, i+1)
	if !ok {
		return 0
	}
	n, _ := strconv.Atoi(trimSpaces(e.toksToString(g)))
	return n
}

// doTableOfContents implements \tableofcontents: a "Contents" heading followed
// by one line per recorded section/subsection entry.
func (e *Engine) doTableOfContents() {
	e.emitTOCList("Contents", e.tocList("toc"))
}

// doListOfFigures implements \listoffigures.
func (e *Engine) doListOfFigures() {
	e.emitTOCList("List of Figures", e.tocList("figure"))
}

// doListOfTables implements \listoftables.
func (e *Engine) doListOfTables() {
	e.emitTOCList("List of Tables", e.tocList("table"))
}

// emitTOCList pushes the TeX token list that typesets a contents list: a
// \section*-styled heading, then, for each entry, a \noindent line of
// "number title" — indented one \quad per nesting level beyond the first —
// with a \dotfill dot leader stretching to a right-flushed page number, broken
// to \hsize by the ordinary paragraph builder. An empty list emits just the
// heading (as LaTeX does). The tokens are built with the engine's live
// catcodes, so control sequences (\Large, \dotfill, \par…) are real cs tokens,
// not literal text.
func (e *Engine) emitTOCList(heading string, entries []tocEntry) {
	var b tocTokens
	b.e = e
	// Heading, styled like \section*{heading}.
	b.cs("par")
	b.cs("medskip")
	b.cs("noindent")
	b.begin()
	b.cs("Large")
	b.cs("bf")
	b.text(heading)
	b.end()
	b.cs("par")
	b.cs("nobreak")
	b.cs("smallskip")
	e.emitTOCEntryTokens(&b, entries)
	e.pushContents(b)
}

// pushContents queues a contents list, silent to the structure export: its lines
// set stored titles again, and a \cite in one is not a second citation.
func (e *Engine) pushContents(b tocTokens) {
	if e.structure == nil {
		e.push(b.ts)
		return
	}
	var w tocTokens
	w.e = e
	w.cs("gotex@structuremute")
	w.ts = append(w.ts, b.ts...)
	w.cs("gotex@structureunmute")
	e.push(w.ts)
}

// doStartTOC implements \@starttoc{kind}: it typesets the recorded entries for that
// list (toc/lof/lot) WITHOUT a heading — a real class's \tableofcontents/
// \listoffigures already issues its own \section*{…} heading and then calls
// \@starttoc. It bridges the class's TOC command to the engine's two-pass entry
// table (see tocList), so a loaded article.cls still renders a dotted contents list.
func (e *Engine) doStartTOC() {
	kind := e.readBraceName()
	if kind == "" {
		return
	}
	var b tocTokens
	b.e = e
	e.emitTOCEntryTokens(&b, e.tocList(kind))
	e.pushContents(b)
}

// tocShape is how ONE contents entry is set: the indent it hangs at and the width
// of the box its number sits in (both em of the entry's font), whether a dot
// leader runs from the title to the page number, whether the title is bold, and
// the \addvspace that precedes the entry (em).
type tocShape struct {
	indent, numWidth float64
	dotted           bool
	bold             bool
	vspaceBefore     float64
}

// tocFallbackLadder is article.cls's contents ladder (texmf/article.cls:528-547),
// used only when NO class defines an \l@<name> for the level — the engine's own
// LaTeX emulation (latex.go's \@nsection), which has no class file to read.
// Levels past the last row reuse it, as \@dottedtocline does for an unlisted depth.
var tocFallbackLadder = []tocShape{
	{numWidth: 1.5, bold: true, vspaceBefore: 1}, // \l@section:    \@tempdima 1.5em, \bfseries, \hfil
	{indent: 1.5, numWidth: 2.3, dotted: true},   // \l@subsection: \@dottedtocline{2}{1.5em}{2.3em}
	{indent: 3.8, numWidth: 3.2, dotted: true},   // \l@subsubsection
	{indent: 7.0, numWidth: 4.1, dotted: true},   // \l@paragraph
	{indent: 10.0, numWidth: 5.0, dotted: true},  // \l@subparagraph
}

// tocLevelName names the sectioning command that recorded an entry at a given
// level. \@startsection numbers them identically in article, report and book
// (article.cls:390-410, book.cls:404-420), so the level alone picks the \l@<name>
// the loaded class defines — which is the macro that decides the entry's shape.
var tocLevelName = map[int]string{
	-1: "part", 0: "chapter", 1: "section", 2: "subsection",
	3: "subsubsection", 4: "paragraph", 5: "subparagraph",
}

// tocPnumWidth is \@pnumwidth (article.cls:499): the box the page number is set
// right-aligned in, flush with the right margin. The leader (or the \hfil of a
// section entry) stops where that box begins, which is why the dots of a real
// contents list stop short of the margin rather than running up to the number.
const tocPnumWidth = 1.55 // em

// tocDotSep is \@dotsep (article.cls:501), in mu — 18mu is one em. LaTeX's
// contents leader is \leaders\hbox{$\mkern\@dotsep mu\hbox{.}\mkern\@dotsep mu$},
// so one tile is the dot plus 2 x 4.5mu = half an em of surrounding kern.
const tocDotSep = 4.5

// tocDotCell returns the width in sp of one tile of that leader for the current
// font. It is about twice the .44em box plain TeX's \dotfill tiles, which is the
// whole point: a contents list set with \dotfill has visibly too many dots.
// Zero when no font is current, leaving the renderers on the \dotfill tile.
func (e *Engine) tocDotCell() int {
	f := e.curFont
	if f == nil {
		return 0
	}
	w, _, _ := f.charDimsSP('.')
	return w + ptToSP(2*tocDotSep/18*float64(f.sizePt()))
}

// tocShapeFor resolves how an entry is set by READING THE LOADED CLASS, not by
// assuming one. The level is not enough on its own: article's \l@section is
// hand-written (bold, \hfil, no leader) while book's and report's \l@section at
// the SAME level is \@dottedtocline{1}{1.5em}{2.3em} (book.cls:635). Keying the
// shape on the level alone set a thesis's contents list in article's shape and
// cost three pages on a real corpus paper (2402.04711, \documentclass{book}).
// A figure or table entry names its own \l@figure/\l@table, which every class
// writes as \@dottedtocline even though \caption records them at level 1.
func (e *Engine) tocShapeFor(en tocEntry) tocShape {
	name := en.kind // "figure"/"table" ARE the \l@ names
	if en.kind == "toc" {
		name = tocLevelName[en.level]
		if en.list != "" {
			name = en.list
		}
	}
	indent, numWidth, haveDims, dotted := e.dottedTocLine(name)
	fallback := tocFallbackLadder[min(max(en.level, 1), len(tocFallbackLadder))-1]
	switch {
	case dotted:
		s := tocShape{indent: fallback.indent, numWidth: fallback.numWidth, dotted: true}
		if haveDims {
			s.indent, s.numWidth = indent, numWidth
		}
		return s
	case e.eq["l@"+name] != nil:
		// A hand-written \l@… — \l@part, \l@chapter, article's \l@section — which
		// every class spells the same way: bold, \hfil instead of a leader, and a
		// blank line before. Only \l@part is set apart (article.cls:509-526).
		if name == "part" {
			return tocShape{numWidth: 3, bold: true, vspaceBefore: 2.25}
		}
		return tocShape{numWidth: 1.5, bold: true, vspaceBefore: 1}
	}
	if en.kind != "toc" {
		// No class: a list of figures still takes the \l@subsection shape, which is
		// what \l@figure is in every class that defines one.
		return tocFallbackLadder[1]
	}
	return fallback
}

// dottedTocLine reads the class's own \l@<name>: dotted reports whether it is a
// \@dottedtocline, and indent/numWidth its second and third arguments when both
// are a plain <number>em — which is how every class in the wild writes them
// (article.cls:544-547, book.cls:635-639). A \@dottedtocline whose dimensions are
// written some other way still counts as dotted; only its two lengths are lost,
// and the caller falls back to article's for that level rather than to no leader.
func (e *Engine) dottedTocLine(name string) (indent, numWidth float64, haveDims, dotted bool) {
	m := e.eq["l@"+name]
	if m == nil || m.kind != mMacro {
		return 0, 0, false, false
	}
	i := indexOfCS(m.body, "@dottedtocline")
	if i < 0 {
		return 0, 0, false, false
	}
	_, j, ok1 := braceGroupAt(m.body, i+1) // the level, which the entry already carries
	g2, k, ok2 := braceGroupAt(m.body, j)
	g3, _, ok3 := braceGroupAt(m.body, k)
	if !ok1 || !ok2 || !ok3 {
		return 0, 0, false, true
	}
	indent, okA := emOfToks(g2)
	numWidth, okB := emOfToks(g3)
	return indent, numWidth, okA && okB, true
}

// indexOfCS returns the index of the first control-sequence token named name,
// or -1.
func indexOfCS(ts []tok, name string) int {
	for i, t := range ts {
		if t.cs == name {
			return i
		}
	}
	return -1
}

// braceGroupAt reads the balanced {…} group starting at or after from, skipping
// spaces before it, and returns its contents and the index just past its '}'.
func braceGroupAt(ts []tok, from int) ([]tok, int, bool) {
	i := from
	for i < len(ts) && ts[i].cs == "" && ts[i].cat == catSpace {
		i++
	}
	if i >= len(ts) || ts[i].cs != "" || ts[i].cat != catBegin {
		return nil, from, false
	}
	depth, start := 1, i+1
	for i++; i < len(ts); i++ {
		if ts[i].cs != "" {
			continue
		}
		switch ts[i].cat {
		case catBegin:
			depth++
		case catEnd:
			if depth--; depth == 0 {
				return ts[start:i], i + 1, true
			}
		}
	}
	return nil, from, false
}

// emOfToks reads a "<number>em" dimension written as character tokens. It accepts
// only em, the unit every class writes these two lengths in; anything else is
// reported unreadable rather than silently converted at the wrong font size.
func emOfToks(ts []tok) (float64, bool) {
	var sb strings.Builder
	for _, t := range ts {
		if t.cs != "" {
			return 0, false
		}
		if t.cat != catSpace {
			sb.WriteRune(t.ch)
		}
	}
	s := sb.String()
	if !strings.HasSuffix(s, "em") {
		return 0, false
	}
	v, err := strconv.ParseFloat(strings.TrimSuffix(s, "em"), 64)
	if err != nil || v < 0 {
		return 0, false
	}
	return v, true
}

// emitTOCEntryTokens appends one line per entry to b, shaped by what the loaded
// class says about it (see tocShapeFor): an empty box for the indent, the number
// left-aligned in a box of the level's width, the title, then either a dot leader
// or plain \hfil, and last the page number right-aligned in a \@pnumwidth box.
// Shared by \tableofcontents and \@starttoc.
func (e *Engine) emitTOCEntryTokens(b *tocTokens, entries []tocEntry) {
	for _, en := range entries {
		if en.list != "" {
			if m := e.eq["l@"+en.list]; m == nil || m.kind != mMacro {
				// \contentsline{appendix} is then \csname l@appendix\endcsname, which
				// is \relax, and its arguments are set as ordinary text: tectonic
				// prints "Title3" in the running paragraph, no leader, no line of its
				// own.
				b.text(en.title)
				if en.page > 0 {
					b.text(strconv.Itoa(en.page))
				}
				continue
			}
		}
		shape := e.tocShapeFor(en)
		if shape.vspaceBefore > 0 {
			// \l@chapter opens with \vskip 1.0em and article's \l@section with
			// \addvspace{1.0em}: the top entries stand apart from the ones under them.
			// Braced: \addvspace takes ONE argument, and "1em" unbraced is "1" and an "em"
			// typeset on the page.
			b.cs("addvspace")
			b.begin()
			b.text(strconv.FormatFloat(shape.vspaceBefore, 'f', -1, 64) + "em")
			b.end()
		}
		b.cs("par")
		b.cs("noindent")
		// A group, so the bold of a top-level entry does not leak into the next one.
		b.begin()
		if shape.indent > 0 {
			// Indent with an empty hbox: unlike leading glue (\quad/\hspace), a box
			// is not discarded at the start of a broken line.
			b.boxTo(shape.indent)
			b.end()
		}
		if shape.bold {
			b.cs("bfseries")
		}
		// The number sits left-aligned in a box of the level's width. An entry with no
		// number has NO box: \numberline is what makes it (ltsect: \hb@xt@\@tempdima),
		// and \@dottedtocline's \hskip -\leftskip puts the title at the entry's
		// indent, so an unnumbered section is flush with the numbers above it, as
		// tectonic sets "Historique des versions" under "1 Le matériel".
		if en.number != "" {
			b.boxTo(shape.numWidth)
			b.text(en.number)
			b.cs("hfil")
			b.end()
		}
		b.text(en.title)
		b.cs("nobreak")
		if shape.dotted {
			b.cs("@tocdotfill")
		} else {
			// \hfill, where LaTeX writes \hfil: LaTeX also sets \parfillskip
			// -\@pnumwidth, so its \hfil is the only stretch on the line. Ours is
			// not — the paragraph's own \parfillskip (0pt plus 1fil) would share
			// the space with an \hfil and leave the page number mid-line. One
			// order higher outranks it and flushes the number to the margin.
			b.cs("hfill")
		}
		b.cs("nobreak")
		b.boxTo(tocPnumWidth)
		b.cs("hfil")
		if en.page > 0 {
			b.text(strconv.Itoa(en.page))
		}
		b.end()
		b.end()
		b.cs("par")
	}
	b.cs("par")
	b.cs("medskip")
}

// tocTokens builds a token list with the engine's live catcodes.
type tocTokens struct {
	e  *Engine
	ts []tok
}

// cs appends a control-sequence token.
func (b *tocTokens) cs(name string) { b.ts = append(b.ts, csTok(name)) }

// begin/end append a group-open/close character token.
func (b *tocTokens) begin() { b.ts = append(b.ts, chTok('{', catBegin)) }
func (b *tocTokens) end()   { b.ts = append(b.ts, chTok('}', catEnd)) }

// spacer appends an empty \hbox of the given width in points (see boxTo for why
// a box and not glue). The index uses it; the contents ladder works in em.
func (b *tocTokens) spacer(pt int) {
	b.cs("hbox")
	b.text("to " + strconv.Itoa(pt) + "pt")
	b.begin()
	b.end()
}

// boxTo opens "\hbox to <em>em{": the caller appends the box's content and closes
// it with end(). An empty one is a fixed, non-discardable horizontal space usable
// at the start of a line, where glue would be dropped by the line breaker.
func (b *tocTokens) boxTo(em float64) {
	b.cs("hbox")
	b.text("to " + strconv.FormatFloat(em, 'f', -1, 64) + "em")
	b.begin()
}

// text appends the runes of s as character tokens, each with its live catcode
// (so letters remain letters, spaces remain spaces, digits/punctuation other) —
// EXCEPT that a backslash starts a control sequence, as TeX's own tokenizer does.
//
// ⛔⛔ A BACKSLASH IS NOT A CHARACTER HERE. An entry's title is stored detokenized
// (readTitleGroupBoth), so `\section{M\'ethodes}` arrives as the seven characters
// `M\'ethodes`. Appending each rune with its catcode made the backslash a
// character token OF CATEGORY ESCAPE, which is inert once tokenizing is over: the
// `\` drew nothing, and the `'` behind it then became a right quote by the ordinary
// ligature rule. Measured against tectonic on one heading:
//
//	source      \section{M\'ethodes et \`apres et \^etre et \"ou}
//	the heading  Méthodes et àpres et être et öu        ← already right
//	the contents M’ethodes et ‘apres et etre et "ou     ← this defect
//	tectonic     Méthodes et àpres et être et öu
//
// Every accent, and every other macro a title carries, was lost on the way into the
// contents list while the heading itself set them correctly.
//
// The rule is TeX's (tex.web §354-356): after the escape character, a run of LETTER
// characters is a control WORD and swallows the spaces that follow it; anything else
// is a one-character control SYMBOL and swallows nothing. "Letter" is read through
// the live catcodes, so a class that has made @ a letter gets \@tempa as one name.
//
// ⚠ A title containing a literal backslash is now read as a control sequence. TeX's
// own \scantokens has the same ambiguity and for the same reason: a detokenized
// string cannot distinguish the two. A title with a literal backslash in it is not
// something LaTeX can carry through an .aux file either.
func (b *tocTokens) text(s string) {
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		if rs[i] != '\\' || i+1 >= len(rs) {
			b.ts = append(b.ts, chTok(rs[i], b.e.catOf(rs[i])))
			continue
		}
		j := i + 1
		// @ is a letter here whatever the live catcode: the entry is read as
		// \@starttoc reads a .toc, under \makeatletter (latex.ltx), and a robust command
		// of a package (\my@x) is written into the title by name. A run of @ alone is
		// the control symbol \@ (the sentence-space command).
		k := j
		hasLetter := false
		for k < len(rs) && (rs[k] == '@' || b.e.catOf(rs[k]) == catLetter) {
			if rs[k] != '@' {
				hasLetter = true
			}
			k++
		}
		if hasLetter {
			j = k
			b.cs(string(rs[i+1 : j]))
			for j < len(rs) && rs[j] == ' ' { // a control word eats its trailing spaces
				j++
			}
		} else {
			j++
			b.cs(string(rs[i+1 : j]))
		}
		i = j - 1
	}
}

// finalizeTOCPages fills in each recorded entry's page from the pages the
// auxiliary run assembled. It must be called after the aux Run, before the
// entries are carried into the render pass. See the file header for the
// (documented, never-fabricated) page-number approximation this represents.
func (e *Engine) finalizeTOCPages() {
	for i := range e.tocEntries {
		e.tocEntries[i].page = e.pageOfIndex(e.tocEntries[i].marker)
	}
}

// pageOfIndex returns the 1-based page number the main-vertical-list node at
// index idx falls on, using the same cost-based page breaking as Pages() so the
// numbers agree with the rendered output. An index past the last page reports
// the last page. It never returns 0 for a document with any content.
func (e *Engine) pageOfIndex(idx int) int {
	list := e.mvl
	pageNo := 0
	for start := 0; start < len(list); {
		end := e.findPageBreak(list, start)
		if len(trimTrailingGlue(list[start:end])) > 0 {
			pageNo++
		}
		if idx < end {
			if pageNo == 0 {
				pageNo = 1
			}
			return pageNo
		}
		next := skipDiscardable(list, end)
		if end > next-1 {
			next = end + 1
		}
		start = next
		if end == len(list) {
			break
		}
	}
	if pageNo == 0 {
		pageNo = 1
	}
	return pageNo
}
