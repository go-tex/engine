// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

// This file implements the longtable environment: a tabular that may run over
// several pages. Undefined, \begin{longtable} was an unknown environment whose body
// lenient mode set as running text — over the 157-paper arXiv corpus the 9 papers
// that use one carry 43 pages of page-count error between them.
//
// What is reproduced is the TABLE, not its pagination: the rows are assembled into
// one tabular box through the machinery tabular/tabularx already use, so column
// specs, rules, \\, &, \multicolumn and booktabs behave as they do there. A
// longtable that fits a page is then identical to the real one; a longer one is a
// single tall box the page builder splits like any other oversized box.
//
// It depends on readColumnWidth (tabular.go): Pandoc, which generates most of the
// corpus's longtables, writes computed column widths that must be consumed whole or
// the spec unbalances and the table is swallowed.

// longtableMarks are the row-group terminators longtable adds to tabular's syntax:
//
//	first head rows \endfirsthead   — the head shown on the FIRST page
//	repeat head rows \endhead       — the head repeated on every LATER page
//	foot rows        \endfoot       — the foot on every page but the last
//	last foot rows   \endlastfoot   — the foot on the LAST page
var longtableMarks = map[string]bool{
	"endfirsthead": true, "endhead": true, "endfoot": true, "endlastfoot": true,
}

// doLongtable typesets \begin{longtable}[pos]{spec} … \end{longtable}. The optional
// [pos] is a whole-box placement the engine does not model, scanned and discarded as
// doTabular does with [t]/[b]/[c].
func (e *Engine) doLongtable() {
	e.scanOptBracketToks()
	aligns, pwidths, vrules := e.scanColSpec()
	items := e.collectTabularBody("longtable")
	// A longtable carries its own \caption, and it is a TABLE's. The real package
	// is a float-like environment that sets \@captype (longtable.sty's
	// \LT@array does \let\@captype\LT@captype with "table"); here the body is
	// collected and typeset as cells, so nothing had set it and
	// \csname the\@captype\endcsname froze over an UNDEFINED \@captype — the
	// literal text "\the@captype" reached the page and every \ref to that table
	// printed it: "more details in Table \the@captype". Five corpus papers write
	// a longtable, eight in all, and 2303.18017 printed it six times.
	//
	// Scoped, so a longtable inside a figure cannot leave "table" behind.
	e.beginGroup()
	e.define("@captype", &meaning{kind: mMacro, body: stringToToks("table")}, false)
	// The caption is taken from the rows that survive longtableRows: a \caption in
	// a dropped duplicate \endhead / \endfoot group is not printed.
	items, capToks := longtableCaption(longtableRows(items))
	if capToks != nil {
		e.endParagraph()
		e.execToks(e.longtableCaptionToks(capToks))
	}
	box := e.buildTabularBox(aligns, pwidths, vrules, items)
	e.endGroup()
	e.placeSplit(box)
}

// longtableCaption takes a leading \caption row out of a longtable body and
// returns the body without it, with the caption's tokens (nil when the first row
// is not a caption). Left in the body the caption is a cell of column 1, set on
// one unwrapped line as wide as the text; longtable.sty never does that.
func longtableCaption(items []tabItem) ([]tabItem, []tok) {
	for i, it := range items {
		if it.ltmark != "" || it.hline || it.cline || it.brule || it.bcmid || it.noalign {
			continue
		}
		if len(it.cells) == 0 {
			return items, nil
		}
		cell := it.cells[0]
		for len(cell) > 0 && !cell[0].cs_ && cell[0].cat == catSpace {
			cell = cell[1:]
		}
		if len(cell) == 0 || !cell[0].cs_ || cell[0].cs != "caption" {
			return items, nil
		}
		for _, c := range it.cells[1:] {
			if len(c) > 0 {
				return items, nil
			}
		}
		out := append(append([]tabItem(nil), items[:i]...), items[i+1:]...)
		return out, cell
	}
	return items, nil
}

// longtableCaptionToks is longtable.sty's \LT@makecaption (longtable.dtx, read
// from latex3/latex2e required/tools):
//
//	\LT@mcol\LT@cols c{\hbox to\z@{\hss\parbox[t]\LTcapwidth{%
//	  \reset@font \sbox\@tempboxa{#1{#2: }#3}%
//	  \ifdim\wd\@tempboxa>\hsize #1{#2: }#3\else
//	    \hbox to\hsize{\hfil\box\@tempboxa\hfil}\fi
//	  \endgraf\vskip\baselineskip}\hss}}
//
// with \newdimen\LTcapwidth \LTcapwidth=4in. The caption is a [t] parbox of
// \LTcapwidth, centred on the table, followed by one \baselineskip. The engine's
// own \caption supplies the "Table N: " and the centring of a short one.
func (e *Engine) longtableCaptionToks(capToks []tok) []tok {
	var ts []tok
	word := func(s string) {
		for _, r := range s {
			c := catLetter
			if r == '=' || r == '[' || r == ']' {
				c = catOther
			}
			ts = append(ts, chTok(r, c))
		}
	}
	if m := e.meaningOf(csTok("LTcapwidth")); m == nil {
		ts = append(ts, csTok("newdimen"), csTok("LTcapwidth"),
			csTok("global"), csTok("LTcapwidth"))
		word("=4in")
		ts = append(ts, chTok(' ', catSpace))
	}
	// With the caption package loaded (subcaption loads it), ltcaption.dtx's
	// \caption@LT@make sets the caption in \parbox[t]\linewidth. (Review of this
	// change, citing caption.sty:1185: a document-set \LTcapwidth IS honoured
	// there; not read here, so this sets the text width unconditionally.)
	// 2303.18017 loads subcaption and its reference sets Table 3's caption 370pt
	// wide, the text width, in 9 lines; a 4in box gave 12.
	width := "LTcapwidth"
	if e.pkgRequested["caption"] || e.pkgRequested["subcaption"] {
		width = "linewidth"
	}
	ts = append(ts, csTok("hbox"))
	word("to")
	ts = append(ts, csTok("hsize"), chTok('{', catBegin), csTok("hfil"),
		csTok("parbox"), chTok('[', catOther), chTok('t', catOther), chTok(']', catOther),
		chTok('{', catBegin), csTok(width), chTok('}', catEnd), chTok('{', catBegin))
	// \LT@makecaption has no \abovecaptionskip and no \belowcaptionskip (neither
	// word occurs in longtable.dtx), but the engine's \caption adds both: zero them
	// inside the parbox.
	ts = append(ts, csTok("abovecaptionskip"))
	word("=0pt")
	ts = append(ts, chTok(' ', catSpace), csTok("belowcaptionskip"))
	word("=0pt")
	ts = append(ts, chTok(' ', catSpace))
	ts = append(ts, capToks...)
	ts = append(ts, csTok("par"), csTok("vskip"), csTok("baselineskip"),
		chTok('}', catEnd), csTok("hfil"), chTok('}', catEnd))
	return ts
}

// longtableRows reduces a collected longtable body to the rows a single-page
// rendering shows. It KEEPS every row except the two that are provably duplicates:
// the \endhead group when an \endfirsthead group also exists, and the \endfoot group
// when an \endlastfoot group also exists — set as one table there is exactly one
// first page and one last page, so emitting both would print the header twice.
//
// Dropping only proven duplicates is deliberate. An earlier version assumed the
// marker groups always precede the body — which is how longtable is normally written
// — and treated every run before a marker as a head or foot; on a paper whose
// markers do not sit at the front that threw away body rows. A table that loses rows
// is worse than a table set as running text, so the rule is subtractive and
// order-independent.
func longtableRows(items []tabItem) []tabItem {
	var hasFirstHead, hasLastFoot bool
	for _, it := range items {
		switch it.ltmark {
		case "endfirsthead":
			hasFirstHead = true
		case "endlastfoot":
			hasLastFoot = true
		}
	}
	out := make([]tabItem, 0, len(items))
	var run []tabItem
	for _, it := range items {
		if it.ltmark == "" {
			run = append(run, it)
			continue
		}
		dup := (it.ltmark == "endhead" && hasFirstHead) || (it.ltmark == "endfoot" && hasLastFoot)
		if !dup {
			out = append(out, run...)
		}
		run = nil
	}
	return append(out, run...) // rows after the last marker: the body
}
