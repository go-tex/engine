// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"fmt"
	"strings"
)

// This file exports the document's STRUCTURE, as the engine sees it after macro
// expansion, to a caller-supplied sink — so a converter (go-richdoc/latex) can
// build a document tree from what the engine really ran instead of re-parsing a
// subset of LaTeX itself. A heading a document reaches through its own macro
// (\newcommand\mysec[1]{\section{#1}}) arrives as a heading, because the event is
// raised where the kernel records it, not where the source names it.
//
// The events are raised at the points where the engine ALREADY records the
// construct for its own needs — the contents list (toc.go) and the bibliography
// (bibtex.go) — plus the \citation record a package writes to the .aux when it
// redefines the cite commands (citationWritten). What a contents list sets again
// raises nothing.
//
// ⛔ Passes. A document with cross-references runs two or more times (compile in
// api.go), and every pass raises every event. Delivering them as they occur would
// repeat each heading once per pass, so each engine BUFFERS its own events and
// compile hands the sink only those of the engine it returns: one pass, in
// document order. An engine built with NewDocument has no passes — its caller
// drives Run — and delivers each event as it is raised.
//
// What this first version raises, and what it does not yet:
//   - StructHeading: every unstarred sectioning command (the \@tocentry route,
//     with an empty Number beyond secnumdepth), and every
//     \addcontentsline{toc}{<level> or appendix}{…} — so \part, \chapter, and a
//     starred section the document adds to the contents by hand. A \section* is
//     raised only where the class lists it (amsart does, article does not).
//   - StructCaption: every \caption that reaches a list of floats.
//   - StructCite: \cite, \citep, \citet, \citeauthor, \citenum and \nocite, the
//     engine's own and natbib's.
//
// Paragraphs, lists, emphasis, math, labels and references are later events.
// Citations set inside maths and the captions of listings are not raised.

// StructureKind is the kind of a StructureEvent.
type StructureKind uint8

const (
	// StructHeading is a sectioning command: Level, Number and Text are set.
	StructHeading StructureKind = iota + 1
	// StructCaption is a float's caption: Float, Number and Text are set.
	StructCaption
	// StructCite is a citation: Keys is set, and Nocite when it came from \nocite.
	StructCite
)

// String names the kind, for diagnostics and test failures.
func (k StructureKind) String() string {
	switch k {
	case StructHeading:
		return "heading"
	case StructCaption:
		return "caption"
	case StructCite:
		return "cite"
	}
	return "unknown"
}

// StructureEvent is one structural construct, raised in document order.
type StructureEvent struct {
	Kind StructureKind

	// Level nests a heading the way the contents list does: -1 \part, 0 \chapter,
	// 1 \section, 2 \subsection, 3 \subsubsection, 4 \paragraph, 5 \subparagraph.
	Level int

	// Number is the fully expanded number the document prints ("2.1"), empty for
	// an unnumbered entry.
	Number string

	// Text is the heading's or caption's text with markup and accents resolved to
	// plain Unicode — the same string the PDF bookmark carries.
	Text string

	// Float is the float type a caption belongs to: "figure", "table",
	// "subfigure", "algorithm", or whatever \newfloat declared.
	Float string

	// Keys are the citation keys in the order written. \nocite{*} gives "*".
	Keys []string

	// Nocite marks keys that were only added to the bibliography (\nocite), with
	// nothing typeset in the text.
	Nocite bool
}

// StructureSink receives the structural events of a compile. Set it in
// Options.Structure; nil (the default) disables the export, at the cost of one
// nil test per recorded construct.
type StructureSink interface {
	Structure(ev StructureEvent)
}

// maxStructureBytes bounds what one engine buffers for its sink. A loop over
// \nocite can raise events without typesetting anything, so nothing else limits
// them. A real paper stays far below it.
var maxStructureBytes = 32 << 20

// emitStructure raises ev: buffered for compile to deliver from the final pass,
// or delivered at once for an engine driven through NewDocument.
func (e *Engine) emitStructure(ev StructureEvent) {
	if e.structure == nil || e.structureMuted > 0 {
		return
	}
	if e.structureDirect {
		e.structure.Structure(ev)
		return
	}
	// 128 for the event itself, 16 per key header, plus the bytes held.
	n := 128 + len(ev.Number) + len(ev.Text)
	for _, k := range ev.Keys {
		n += 16 + len(k)
	}
	if e.structureBytes += n; e.structureBytes > maxStructureBytes {
		e.tripStructureCapacity()
		return
	}
	e.structureEvents = append(e.structureEvents, ev)
}

// tripStructureCapacity ends the run, as tripCapacity does: the loop that raised
// the events is still there to raise more.
func (e *Engine) tripStructureCapacity() {
	e.runaway = true
	e.lists = nil
	e.noBase = true
	e.structureEvents = nil
	e.fail(fmt.Sprintf("capacity exceeded: the structure export grew past %d bytes "+
		"(a loop of citations or headings)", maxStructureBytes))
}

// citationWritten raises the event for a \write of \citation{keys}, the .aux
// record BibTeX reads. It is how a package that redefines the cite commands is
// still seen: natbib writes one per cite command (\NAT@sort@cites) and one per
// key of its \nocite, which alone writes the loop variable \@citeb.
func (e *Engine) citationWritten(toks []tok) {
	if len(toks) < 3 || !toks[0].cs_ || toks[0].cs != "string" || !toks[1].cs_ || toks[1].cs != "citation" {
		return
	}
	nocite := false
	if e.eq["NAT@sort@cites"] != nil {
		for _, t := range toks[2:] {
			nocite = nocite || (t.cs_ && t.cs == "@citeb")
		}
	}
	keys := splitComma(strings.Trim(e.toksToString(e.expandList(toks[2:])), "{}"))
	if len(keys) > 0 {
		e.emitStructure(StructureEvent{Kind: StructCite, Keys: keys, Nocite: nocite})
	}
}

// flushStructure hands the buffered events of this engine — the one compile
// returns — to its sink, once. It never calls through a nil sink, whatever the
// buffer holds; that the buffer stays empty without one is emitStructure's job.
func (e *Engine) flushStructure() {
	if s := e.structure; s != nil {
		for _, ev := range e.structureEvents {
			s.Structure(ev)
		}
	}
	e.structureEvents = nil
	e.structureBytes = 0
}

// emitTOCStructure raises the event for a contents-list entry just recorded by
// \@tocentry or \addcontentsline: a heading for the "toc" list, a caption for
// the figure and table lists. It builds the event without allocating, so the
// nil-sink refusal is emitStructure's alone.
func (e *Engine) emitTOCStructure(en tocEntry) {
	if en.kind == "toc" {
		number := en.number
		if number == "" {
			number = en.classNumber
		}
		e.emitStructure(StructureEvent{Kind: StructHeading, Level: en.level, Number: number, Text: en.plainTitle})
		return
	}
	e.emitStructure(StructureEvent{Kind: StructCaption, Float: en.kind, Number: en.number, Text: en.plainTitle})
}

// emitCiteStructure raises the event for keys recordCites just took in.
func (e *Engine) emitCiteStructure(keys []string) {
	if e.structure == nil || len(keys) == 0 {
		return
	}
	e.emitStructure(StructureEvent{Kind: StructCite, Keys: append([]string(nil), keys...), Nocite: e.structureNocite})
}

// doNociteStructure is \nocite with its keys marked as not typeset: the same
// recordCites route as \cite, so the flag is how the event tells them apart.
func (e *Engine) doNociteStructure() {
	e.structureNocite = true
	e.doNocite()
	e.structureNocite = false
}
