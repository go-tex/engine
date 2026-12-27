// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

// This file implements a pragmatic BibTeX-style bibliography for the mini-LaTeX
// layer. It is deliberately not a byte-perfect reimplementation of BibTeX and its
// .bst styles; it models the common case well enough for real documents.
//
// Pipeline
//
//	\cite{key} / \citep{key} / \citet{key}   record key as "cited"
//	\nocite{key}   records key without typesetting; \nocite{*} means "all entries"
//	\bibliographystyle{plain}   decides the order only (sorted, or citation order)
//	\bibliography{refs}   reads refs.bib, parses it, keeps the cited (or all, for
//	                      \nocite{*}) entries, sorts them plain-style (alphabetical
//	                      by first author, then year, then key), and splices a
//	                      \begin{thebibliography}…\end{thebibliography} block back
//	                      into the input so it renders through the existing
//	                      hanging-indent numbered list (see latex.go). \bibitem
//	                      numbers each entry and stores that number under its key,
//	                      so a \cite anywhere resolves to "[n]" on the second pass —
//	                      exactly the .aux forward-reference mechanism (see api.go).
//
// Supported .bib subset (documented limitations)
//
//   - Entry types: @article, @book, @inproceedings, @incollection, @techreport,
//     @phdthesis, @mastersthesis, @misc, and any other type (formatted generically).
//   - @string{k = "v"} definitions are collected and expanded when a bare word in a
//     later value matches; @comment and @preamble are skipped. Case-insensitive
//     entry-type and field names.
//   - Field values may be {braced} (nested braces balanced), "quoted" (nested
//     braces balanced), or a bare word/number; pieces joined with '#' are
//     concatenated (BibTeX string concatenation).
//   - Unknown fields are ignored. A malformed entry (unbalanced brace, junk) is
//     skipped without a panic; parsing resumes at the next '@'.
//   - Author names: "Last, First" is reordered to "First Last"; multiple authors
//     are joined with ", " and a final " and ". No von/Jr particle handling and no
//     initials abbreviation (a plain, readable approximation, not bst-exact).
//   - Ordering: the style's .bst is interpreted (bstinterp.go) as far as the
//     sort.key$ strings: READ, the ITERATE/REVERSE passes (presort), then SORT
//     (bibtex.web 4814-4950). plain/abbrv sort by author, unsrt-like styles keep
//     citation order, and a style that sorts by a sequence number (unsrtnat) too.
//     A .bst the interpreter cannot run falls back to "SORT present" (read as
//     bibtex.web 3476-3578 reads commands), then to the style name.
//     alpha's label sort is not modelled (it sorts like plain, labels stay numbers).
//   - Field values are emitted as LaTeX source, so \'e, {LaTeX}, ~ etc. work; a
//     value must be valid LaTeX (as in real BibTeX).
//   - No filesystem in a wasm build: \bibliography needs a real file (server/CLI),
//     exactly like \input. Passing .bib content inline is out of scope.

import (
	"fmt"
	"sort"
	"strings"
)

// bibEntry is one parsed .bib record. typ and field names are lowercased.
type bibEntry struct {
	typ    string            // entry type without '@', e.g. "article"
	key    string            // citation key
	fields map[string]string // field name → value
}

// field returns the value of a field (already lowercased name), or "" if absent.
func (b bibEntry) field(name string) string { return b.fields[name] }

// ── parser ──────────────────────────────────────────────────────────────────

// bibParser walks a .bib source with a rune cursor, tolerant of malformed input.
type bibParser struct {
	src     []rune
	pos     int
	strings map[string]string // @string definitions, for bare-word expansion
}

// parseBib parses .bib source into entries in file order. It never panics on
// malformed input: a bad entry is skipped and parsing resumes at the next '@'.
func parseBib(src string) []bibEntry {
	p := &bibParser{src: []rune(src), strings: map[string]string{}}
	var out []bibEntry
	for {
		if !p.seekAt() {
			break
		}
		e, ok := p.parseEntry()
		if ok && e.key != "" {
			out = append(out, e)
		}
	}
	return out
}

// seekAt advances the cursor to just past the next '@', returning false at EOF.
func (p *bibParser) seekAt() bool {
	for p.pos < len(p.src) {
		if p.src[p.pos] == '@' {
			p.pos++
			return true
		}
		p.pos++
	}
	return false
}

// parseEntry parses one @type{...} record whose '@' has already been consumed. It
// handles @string / @comment / @preamble specially. ok is false when the record
// is malformed (the caller then resumes at the next '@').
func (p *bibParser) parseEntry() (bibEntry, bool) {
	typ := strings.ToLower(p.readName())
	if typ == "" {
		return bibEntry{}, false
	}
	p.skipSpace()
	if p.pos >= len(p.src) {
		return bibEntry{}, false
	}
	open := p.peek()
	if open != '{' && open != '(' {
		return bibEntry{}, false
	}
	close := byte('}')
	if open == '(' {
		close = ')'
	}
	p.pos++ // consume the opening delimiter
	switch typ {
	case "comment", "preamble":
		p.skipBalanced(rune(close))
		return bibEntry{}, false
	case "string":
		p.parseString(rune(close))
		return bibEntry{}, false
	}
	// A regular entry: key up to the first comma or the closing delimiter.
	key := strings.TrimSpace(p.readUntil(',', rune(close)))
	e := bibEntry{typ: typ, key: key, fields: map[string]string{}}
	for {
		p.skipSpace()
		if p.pos >= len(p.src) {
			return e, key != "" // tolerate a truncated (unclosed) entry
		}
		if p.peek() == rune(close) {
			p.pos++
			break
		}
		name := strings.ToLower(strings.TrimSpace(p.readName()))
		p.skipSpace()
		if p.peek() != '=' {
			// Junk we can't interpret: skip to the next comma or the closing brace.
			p.readUntil(',', rune(close))
			if p.pos < len(p.src) && p.peek() == ',' {
				p.pos++
			}
			continue
		}
		p.pos++ // consume '='
		val := p.readValue(rune(close))
		if name != "" {
			e.fields[name] = val
		}
		p.skipSpace()
		if p.pos < len(p.src) && p.peek() == ',' {
			p.pos++
		}
	}
	return e, key != ""
}

// parseString parses a @string{ name = "value" } definition into p.strings.
func (p *bibParser) parseString(close rune) {
	p.skipSpace()
	name := strings.ToLower(strings.TrimSpace(p.readName()))
	p.skipSpace()
	if p.peek() == '=' {
		p.pos++
		val := p.readValue(close)
		if name != "" {
			p.strings[name] = val
		}
	}
	p.skipBalanced(close)
}

// readValue reads one field value: a {braced} group, a "quoted" string, or a bare
// word (a number, or a @string macro name that is expanded). Pieces joined by '#'
// are concatenated.
func (p *bibParser) readValue(close rune) string {
	var b strings.Builder
	for {
		p.skipSpace()
		b.WriteString(p.readValuePiece(close))
		p.skipSpace()
		if p.pos < len(p.src) && p.peek() == '#' {
			p.pos++
			continue
		}
		return b.String()
	}
}

// readValuePiece reads a single value piece (no concatenation).
func (p *bibParser) readValuePiece(close rune) string {
	if p.pos >= len(p.src) {
		return ""
	}
	switch p.peek() {
	case '{':
		p.pos++
		return p.readBraced()
	case '"':
		p.pos++
		return p.readQuoted()
	default:
		word := p.readBareWord(close)
		if v, ok := p.strings[strings.ToLower(word)]; ok {
			return v
		}
		return word
	}
}

// readBraced reads to the matching '}' (its opening '{' already consumed),
// balancing nested braces, and returns the inner text.
func (p *bibParser) readBraced() string {
	depth := 1
	start := p.pos
	for p.pos < len(p.src) {
		switch p.src[p.pos] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				s := string(p.src[start:p.pos])
				p.pos++
				return s
			}
		}
		p.pos++
	}
	return string(p.src[start:p.pos]) // unbalanced: return what we have
}

// readQuoted reads to the closing '"' (its opening quote already consumed) at
// brace depth 0, so a quote inside {…} does not terminate the value.
func (p *bibParser) readQuoted() string {
	depth := 0
	start := p.pos
	for p.pos < len(p.src) {
		switch p.src[p.pos] {
		case '{':
			depth++
		case '}':
			if depth > 0 {
				depth--
			}
		case '"':
			if depth == 0 {
				s := string(p.src[start:p.pos])
				p.pos++
				return s
			}
		}
		p.pos++
	}
	return string(p.src[start:p.pos]) // unterminated: return what we have
}

// readBareWord reads an unquoted value (number or macro name), stopping at a
// space, '#', ',' or the closing delimiter.
func (p *bibParser) readBareWord(close rune) string {
	start := p.pos
	for p.pos < len(p.src) {
		r := p.src[p.pos]
		if r == '#' || r == ',' || r == close || isBibSpace(r) {
			break
		}
		p.pos++
	}
	return strings.TrimSpace(string(p.src[start:p.pos]))
}

// readName reads an identifier (entry type, field name, or key): any run that is
// not a space or a BibTeX delimiter.
func (p *bibParser) readName() string {
	start := p.pos
	for p.pos < len(p.src) {
		r := p.src[p.pos]
		if isBibSpace(r) || r == '{' || r == '}' || r == '(' || r == ')' ||
			r == '=' || r == ',' || r == '#' || r == '"' || r == '@' {
			break
		}
		p.pos++
	}
	return string(p.src[start:p.pos])
}

// readUntil reads up to (not past) the first of the given stop runes.
func (p *bibParser) readUntil(stops ...rune) string {
	start := p.pos
	for p.pos < len(p.src) {
		r := p.src[p.pos]
		for _, s := range stops {
			if r == s {
				return string(p.src[start:p.pos])
			}
		}
		p.pos++
	}
	return string(p.src[start:p.pos])
}

// skipBalanced consumes runes until the given close delimiter at brace depth 0.
func (p *bibParser) skipBalanced(close rune) {
	depth := 0
	for p.pos < len(p.src) {
		r := p.src[p.pos]
		switch r {
		case '{':
			depth++
		case '}':
			if depth > 0 {
				depth--
			}
		}
		if depth == 0 && r == close {
			p.pos++
			return
		}
		p.pos++
	}
}

// skipSpace advances over ASCII whitespace.
func (p *bibParser) skipSpace() {
	for p.pos < len(p.src) && isBibSpace(p.src[p.pos]) {
		p.pos++
	}
}

// peek returns the current rune (call sites guard p.pos < len).
func (p *bibParser) peek() rune { return p.src[p.pos] }

func isBibSpace(r rune) bool { return r == ' ' || r == '\t' || r == '\n' || r == '\r' }

// ── name & entry formatting (plain style) ────────────────────────────────────

// formatAuthors turns a BibTeX "and"-separated author field into a readable list,
// e.g. `Knuth, Donald E. and Lamport, Leslie` → "Donald E. Knuth and Leslie Lamport".
func formatAuthors(field string) string {
	names := splitAuthors(field)
	for i, n := range names {
		names[i] = formatName(n)
	}
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// splitAuthors splits on the delimiter " and " (case-insensitive), trimming each.
func splitAuthors(field string) []string {
	var out []string
	for _, part := range splitAndSep(field) {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// splitAndSep splits on a whitespace-delimited "and" token (BibTeX's separator).
func splitAndSep(field string) []string {
	words := strings.Fields(field)
	var parts []string
	var cur []string
	for _, w := range words {
		if strings.EqualFold(w, "and") {
			parts = append(parts, strings.Join(cur, " "))
			cur = nil
			continue
		}
		cur = append(cur, w)
	}
	parts = append(parts, strings.Join(cur, " "))
	return parts
}

// formatName reorders a single "Last, First" name to "First Last"; a name without
// a comma is returned unchanged.
func formatName(name string) string {
	if i := strings.IndexByte(name, ','); i >= 0 {
		last := strings.TrimSpace(name[:i])
		first := strings.TrimSpace(name[i+1:])
		if first == "" {
			return last
		}
		return first + " " + last
	}
	return strings.TrimSpace(name)
}

// surname returns the family name of the first author, used for sorting and for
// \citet's author label. "Last, First" → "Last"; "First Last" → "Last".
func surname(authorField string) string {
	names := splitAuthors(authorField)
	if len(names) == 0 {
		return ""
	}
	n := names[0]
	if i := strings.IndexByte(n, ','); i >= 0 {
		return strings.TrimSpace(n[:i])
	}
	fields := strings.Fields(n) // names[0] is a trimmed non-empty run ⇒ at least one field
	return fields[len(fields)-1]
}

// shortAuthor is \citet's inline author label: the first author's surname, with
// "et al." appended when there is more than one author.
func shortAuthor(authorField string) string {
	s := surname(authorField)
	if s == "" {
		return ""
	}
	if len(splitAuthors(authorField)) > 1 {
		return s + " et al."
	}
	return s
}

// formatEntry renders a plain-style reference for one entry. Missing fields are
// skipped; the result always ends with a period.
func formatEntry(b bibEntry) string {
	var parts []string
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			parts = append(parts, s)
		}
	}
	add(formatAuthors(b.field("author")))
	add(b.field("title"))
	switch b.typ {
	case "book":
		add(joinNonEmpty(", ", b.field("publisher"), b.field("year")))
	case "inproceedings", "incollection":
		bt := b.field("booktitle")
		if bt != "" {
			bt = "In " + bt
		}
		add(joinNonEmpty(", ", bt, b.field("publisher"), b.field("year")))
	case "techreport":
		add(joinNonEmpty(", ", b.field("institution"), b.field("number"), b.field("year")))
	case "phdthesis", "mastersthesis":
		add(joinNonEmpty(", ", b.field("school"), b.field("year")))
	case "article":
		vol := b.field("journal")
		if v := b.field("volume"); v != "" {
			vol = joinNonEmpty(" ", vol, v)
		}
		add(joinNonEmpty(", ", vol, b.field("pages"), b.field("year")))
	default:
		add(joinNonEmpty(", ", b.field("howpublished"), b.field("year")))
	}
	if b.field("note") != "" {
		add(b.field("note"))
	}
	out := strings.Join(parts, ". ")
	if out == "" {
		return ""
	}
	if !strings.HasSuffix(out, ".") {
		out += "."
	}
	return out
}

// joinNonEmpty joins the non-empty pieces with sep.
func joinNonEmpty(sep string, pieces ...string) string {
	var kept []string
	for _, s := range pieces {
		if s = strings.TrimSpace(s); s != "" {
			kept = append(kept, s)
		}
	}
	return strings.Join(kept, sep)
}

// ── engine integration ───────────────────────────────────────────────────────

// recordCites marks keys as cited so \bibliography emits them. It is called by
// \cite, \citep, \citet and \nocite, and raises their structure event.
func (e *Engine) recordCites(keys []string) {
	e.emitCiteStructure(keys) // structure.go
	e.markCited(keys)
}

// markCited is recordCites without the structure event: for keys the document
// did not cite at this point, such as those carried over from the last pass.
func (e *Engine) markCited(keys []string) {
	if e.citedKeys == nil {
		e.citedKeys = map[string]bool{}
	}
	for _, k := range keys {
		if k == "*" {
			e.nociteAll = true
			continue
		}
		if !e.citedKeys[k] {
			e.citeOrder = append(e.citeOrder, k)
		}
		e.citedKeys[k] = true
	}
}

// carryCites hands this pass every key the previous pass saw cited, anywhere in
// the document. BibTeX selects its entries from the \citation lines of the PREVIOUS
// run's .aux, which LaTeX wrote for every \cite and \nocite of the whole document,
// so a \bibliography placed before the last citations (an appendix, a rebuttal)
// still lists them. Without it \bibliography only knew the cites made above it,
// dropping entries and shifting every citation number.
func (e *Engine) carryCites(prev *Engine) {
	if len(prev.citeOrder) > 0 {
		e.markCited(prev.citeOrder) // not a citation of this pass: no structure event
	}
	if prev.nociteAll {
		e.nociteAll = true
	}
}

// doNocite implements \nocite{k1,k2} and \nocite{*}: it records the keys (so they
// appear in the bibliography) without typesetting anything.
func (e *Engine) doNocite() { e.recordCites(splitComma(e.readBraceName())) }

// doBibliographyStyle accepts \bibliographystyle{name}. Only a plain-ish style is
// modelled; the name is recorded but does not change the output.
//
// It also does what LaTeX's \bibliographystyle does, which is to write
// \bibstyle{name} to the .aux (latex.ltx \bibliographystyle). That line is the ONLY
// way natbib learns the style: its \bibstyle@plainnat sets square brackets, and the
// next pass replays the line before \begin{document} (natbib.sty:232, 288). Without
// it every \citep of a plainnat document printed round brackets, shifting the line
// breaks and so the pagination of 2204.01369 from page 4 on.
func (e *Engine) doBibliographyStyle() {
	e.bibStyle = e.readBraceName()
	// \csname, not \@auxout: pushString tokenises at the CURRENT catcodes, where @
	// is not a letter in a document body.
	e.pushTeX(`\immediate\write\csname @auxout\endcsname{\string\bibstyle{` + e.bibStyle + `}}`)
}

// doCitep implements natbib's \citep{k}: a bracketed, comma-joined number list —
// identical output to \cite in this numeric model.
// ⛔ The STAR is consumed here and not in doCite: LaTeX's own \cite has no starred
// form, and giving it one would silently swallow a * that belongs to the document.
// natbib adds it to \citep and \citet only.
func (e *Engine) doCitep() {
	if e.peekStar() {
		e.recordSkippedLength("natbib:full-author-list")
	}
	e.doCite() // the one or two optional notes, then the keys
}

// doCitet implements natbib's \citet{k1,k2}: "Author [n]" per key, comma-joined,
// where Author is the first-author surname (plus "et al." for multiple authors),
// carried from the aux pass so a \citet before the bibliography resolves.
func (e *Engine) doCitet() {
	pre, post := e.readNatbibArgs()
	keys := splitComma(e.readBraceName())
	e.recordCites(keys)
	var parts []string
	for _, k := range keys {
		author := e.bibAuthor[k]
		num := e.refText(k)
		if author != "" {
			parts = append(parts, author+" ["+num+"]")
		} else {
			parts = append(parts, "["+num+"]")
		}
	}
	s := joinComma(parts)
	if pre != "" {
		s = pre + " " + s
	}
	if post != "" {
		s += ", " + post
	}
	e.pushString(s)
}

// readNatbibArgs reads the STAR and the one or two optional notes every natbib
// citation command takes, in that order.
//
// natbib's manual (natbib.pdf, "Basic commands"): "There also exist the starred
// versions \citet* and \citep* that print the full author list, and not just the
// abbreviated one. All of these may take one or two optional arguments to add some
// text before and after the citation."
//
// ⛔ Neither was read, so both ended up on the page: the probe in
// go-tex/engine#636 showed \citet*{k} setting "*k" as text, and \citet[chap. 2]{k}
// takes the same route — readBraceName meets "[" instead of "{", returns nothing,
// and the note AND the key list are typeset. 1870 papers of the arXiv pool write
// \citet[ or \citep[.
//
// ⚠ The star's own meaning — the FULL author list rather than the abbreviated one
// — is NOT implemented, and cannot be from what is carried here: e.bibAuthor holds
// one surname plus "et al.", and natbib itself says "the starred versions can only
// list the full authors if the .bst file supports it". The star is consumed so it
// stops reaching the page; the distinction it asks for is recorded as missing
// rather than silently ignored.
func (e *Engine) readNatbibArgs() (pre, post string) {
	if e.peekStar() {
		e.recordSkippedLength("natbib:full-author-list")
	}
	return e.readCiteNotes()
}

// doCiteauthor implements natbib's \citeauthor{k}: the author label ALONE, with no
// number and no brackets. It is the same label \citet prints, from the same aux
// pass, so the two agree within a document — including on natbib's "et al.", which
// this engine uses from two authors where natbib prints "A and B".
//
// It is prose, not apparatus: a sentence reads "as \citeauthor{jones} showed", and
// a skipped \citeauthor leaves "as showed". 4 papers and 14 uses of the fidelity
// corpus wrote it into a sentence that way.
func (e *Engine) doCiteauthor() {
	e.readNatbibArgs() // the star and the notes — see readNatbibArgs
	keys := splitComma(e.readBraceName())
	e.recordCites(keys)
	var parts []string
	for _, k := range keys {
		if author := e.bibAuthor[k]; author != "" {
			parts = append(parts, author)
		}
	}
	// Every key unresolved: say nothing rather than emit a stray separator. The
	// reference prints its own placeholder here, which we have no equivalent of.
	e.pushString(joinComma(parts))
}

// doCitenum implements natbib's \citenum{k}: the number alone, unbracketed, which
// is what a document writes when it builds its own brackets — "[\citenum{a},
// \citenum{b}]" or a superscript.
func (e *Engine) doCitenum() {
	keys := splitComma(e.readBraceName())
	e.recordCites(keys)
	var parts []string
	for _, k := range keys {
		parts = append(parts, e.refText(k))
	}
	e.pushString(joinComma(parts))
}

// readJobBBL reads \jobname.bbl, the formatted bibliography BibTeX writes and
// LaTeX inputs. It answers false when the job has no name (a source compiled from
// memory) or no .bbl sits beside it, which is when the .bib path takes over.
func (e *Engine) readJobBBL() ([]byte, bool) {
	if e.jobName == "" {
		return nil, false
	}
	data, err := readDocFile(e.jobName + ".bbl")
	if err != nil {
		return nil, false
	}
	return data, true
}

// doBibliography implements \bibliography{base}: it reads base.bib, parses it,
// keeps the cited (or all, for \nocite{*}) entries, sorts them plain-style, and
// splices a \begin{thebibliography}…\end{thebibliography} block into the input so
// the existing bibitem rendering (latex.go) typesets it. Numbers are assigned in
// the emitted order and stored under each key (via \bibitem's \label), so \cite
// resolves on the second pass.
func (e *Engine) doBibliography() {
	base := e.readBraceName()
	if base == "" {
		return
	}
	// LaTeX's own \bibliography does not read the .bib at all: BibTeX has already
	// turned it into \jobname.bbl, a ready \begin{thebibliography} block, and
	// \bibliography inputs THAT. An arXiv submission always carries its .bbl —
	// arXiv runs no BibTeX — and 165 of the 200 papers in the reference corpus
	// ship one while 131 ship a .bib. Reading it is both the faithful path and the
	// only one for a paper whose .bib was never submitted.
	if data, ok := e.readJobBBL(); ok {
		e.pushInputLevel(normalizeEOL(string(data)) + "\\gotexendinput ")
		return
	}
	file := base
	if !strings.HasSuffix(strings.ToLower(file), ".bib") {
		file += ".bib"
	}
	e.noteRead(file)
	data, err := readDocFile(file)
	if err != nil {
		if e.tolerant() {
			e.recordMissingFile("bibliography")
			return // best-effort: skip a \bibliography whose .bib isn't shipped
		}
		e.fail("bibliography file not found: " + file)
		return
	}
	entries := parseBib(string(data))
	included := e.selectEntries(entries)
	if len(included) == 0 {
		return
	}
	included = e.orderBibliography(included)
	if e.bibAuthor == nil {
		e.bibAuthor = map[string]string{}
	}
	e.emitBibliography(included)
}

// emitBibliography turns entries into the \begin{thebibliography} block the rest
// of the engine already typesets, and splices it. Shared by \bibliography (from a
// .bib) and \printbibliography (from biber's data .bbl), so the two cannot drift.
func (e *Engine) emitBibliography(included []bibEntry) {
	if e.bibAuthor == nil {
		e.bibAuthor = map[string]string{}
	}
	var b strings.Builder
	b.WriteString(`\begin{thebibliography}{99}`)
	for _, en := range included {
		e.bibAuthor[en.key] = shortAuthor(en.field("author"))
		b.WriteString(`\bibitem{`)
		b.WriteString(en.key)
		b.WriteString(`}`)
		b.WriteString(formatEntry(en))
	}
	b.WriteString(`\end{thebibliography}`)
	e.spliceSource(b.String())
}

// doPrintBibliography implements biblatex's \printbibliography.
//
// biblatex does not ship a ready thebibliography block the way BibTeX does — biber
// writes a DATA file and the package formats it at run time — so there is nothing
// to splice and the command cannot be served the way \bibliography is. Undefined,
// it took the whole reference list with it: seven of the 154 corpus papers use it.
//
// A .bbl that is NOT biber's is passed to the ordinary path, since \printbibliography
// in a document whose .bbl came from BibTeX is just \bibliography by another name.
func (e *Engine) doPrintBibliography() {
	e.scanBracketList() // [heading=…, title=…, keyword=…]: accepted, not acted on
	data, ok := e.readJobBBL()
	if !ok {
		if e.tolerant() {
			e.recordMissingFile("printbibliography")
			return
		}
		e.fail("printbibliography: no .bbl was shipped")
		return
	}
	src := string(data)
	if !isBiblatexBBL(src) {
		e.spliceInputFile(data)
		return
	}
	entries := parseBiblatexBBL(src)
	if len(entries) == 0 {
		return
	}
	e.emitBibliography(entries)
}

// doPutbib implements the bibunits package's \putbib: the low-level bibliography
// typesetter. A document that splits its references into per-part bibliographies
// wraps each in \begin{bibunit}…\putbib[db]…\end{bibunit}; bibtex writes one .bbl
// per unit, named bu1.bbl, bu2.bbl, … in document order, and \putbib \input's the
// one for the current unit. The [db] optional argument (the .bib database) is
// already consumed by the \putbib macro (latex.go) — the pre-generated .bbl is
// what carries the formatted entries. Each .bbl is an ordinary
// \begin{thebibliography}…\bibitem…\end{thebibliography} block, so once spliced it
// typesets through the same path as \bibliography's. Without this the whole
// bibliography of a bibunits document was silently dropped (\putbib undefined).
func (e *Engine) doPutbib() {
	e.bibUnitSeq++
	file := fmt.Sprintf("bu%d.bbl", e.bibUnitSeq)
	data, err := e.readInput(file)
	if err != nil {
		if e.tolerant() {
			e.recordMissingFile("putbib")
			return // best-effort: the unit's .bbl was not shipped (bibtex not run)
		}
		e.fail("bibliography unit file not found: " + file)
		return
	}
	e.spliceInputFile(data)
}

// selectEntries returns the entries to print: all of them under \nocite{*},
// otherwise only those a \cite/\nocite named, preserving parse (sortable) order.
func (e *Engine) selectEntries(entries []bibEntry) []bibEntry {
	if e.nociteAll {
		return entries
	}
	var out []bibEntry
	for _, en := range entries {
		if e.citedKeys[en.key] {
			out = append(out, en)
		}
	}
	return out
}

// citationOrderStyles names the styles that keep citation order when their .bst
// cannot be found: they carry no SORT command. Measured with BibTeX 0.99d on
// four entries cited in the order zeta, mid, alpha, alpha2: unsrt and ieeetr list
// them as cited, plain, abbrv, acm, siam and apalike alphabetically.
var citationOrderStyles = map[string]bool{
	"unsrt": true, "unsrtnat": true, "ieeetr": true, "ieeetran": true,
	"elsarticle-num": true, "elsarticle-num-names": true,
}

// orderBibliography lists the entries as the \bibliographystyle in force would.
// The style's own .bst decides when it is on the search path (a paper often
// ships one: spmpsci.bst, icml2026.bst): it is interpreted over the cited
// entries (bstOrder), because the order is what its SORT commands leave, not
// whether one exists (unsrtnat.bst has SORT and ends in citation order). A .bst
// the interpreter cannot follow falls back to "has a SORT command, so
// alphabetical" (bstHasSort), and a style whose .bst is absent to the name
// table above. No \bibliographystyle, or an unknown style, sorts as plain.
func (e *Engine) orderBibliography(included []bibEntry) []bibEntry {
	// \bibliographystyle takes a list; BibTeX reads only the first name.
	name := strings.TrimSpace(strings.Split(e.bibStyle, ",")[0])
	cited := inCitationOrder(included, e.citeOrder)
	keep := false
	switch {
	case name == "":
	default:
		if data, _, ok := e.findTeXFile(name, []string{".bst"}); ok {
			src := string(data)
			if out, ok := bstOrder(src, cited); ok {
				return out
			}
			keep = !bstHasSort(src)
		} else {
			keep = citationOrderStyles[strings.ToLower(name)]
		}
	}
	if keep {
		return cited
	}
	sortEntriesPlain(cited)
	return cited
}

// inCitationOrder lists entries as the document first cited them; entries only
// \nocite{*} reached follow, in database order.
func inCitationOrder(entries []bibEntry, order []string) []bibEntry {
	rank := make(map[string]int, len(order))
	for i, k := range order {
		rank[k] = i
	}
	// Uncited entries rank after every cited one; the sort is stable, so they
	// keep database order.
	r := func(en bibEntry) int {
		if i, ok := rank[en.key]; ok {
			return i
		}
		return len(order)
	}
	out := append([]bibEntry(nil), entries...)
	sort.SliceStable(out, func(i, j int) bool { return r(out[i]) < r(out[j]) })
	return out
}

// sortEntriesPlain orders entries alphabetically by first-author surname, then by
// year, then by key — the "plain" bst ordering.
func sortEntriesPlain(entries []bibEntry) {
	sort.SliceStable(entries, func(i, j int) bool {
		si := strings.ToLower(surname(entries[i].field("author")))
		sj := strings.ToLower(surname(entries[j].field("author")))
		if si != sj {
			return si < sj
		}
		if yi, yj := entries[i].field("year"), entries[j].field("year"); yi != yj {
			return yi < yj
		}
		return entries[i].key < entries[j].key
	})
}

// spliceSource inserts s into the base input at the current position, so it is
// tokenized next with the live category codes — the same mechanism as \input.
func (e *Engine) spliceSource(s string) {
	insert := []rune(s + " ") // TeX appends a space at end of an inserted file
	tail := append(insert, e.base[e.bpos:]...)
	e.base = append(e.base[:e.bpos:e.bpos], tail...)
	e.buildLineStarts()
}
