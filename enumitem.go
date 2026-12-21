// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strconv"
	"strings"
)

// This file implements a pragmatic subset of the enumitem package: the optional
// [key=value] argument accepted by \begin{itemize}, \begin{enumerate} and
// \begin{description}. The kernel list environments (see latex.go) call the Go
// primitive \@enumitemopt{<kind>} at the end of their body; that primitive reads
// the optional bracket (if any) and reconfigures the current list group. When no
// bracket follows, nothing is touched and the plain environment behaves exactly
// as before.
//
// Supported keys (unknown keys are accepted and ignored):
//
//   label=<spec>      Override the item marker. For enumerate, the counter
//                     commands \arabic* \alph* \Alph* \roman* \Roman* (the "*"
//                     stands for the list counter) are mapped to this level's
//                     \labelenumN, so "label=\alph*)" yields "a)", "b)", … and
//                     "label=(\roman*)" yields "(i)", "(ii)", …. Surrounding
//                     literals (parentheses, dots, …) are kept verbatim. For
//                     itemize the spec is used verbatim as \labelitemN, so
//                     "label=--" or "label=$\star$" replaces the bullet.
//   start=<n>         Begin an enumerate at <n> (sets the counter to n-1 so the
//                     first \item is <n>). Ignored by itemize/description.
//   resume            Continue an enumerate from the last value reached by the
//                     previous list at the same nesting level, rather than
//                     resetting to 0. Ignored by itemize/description.
//   leftmargin=<dim>  Set the list indentation (\leftskip) to <dim> (absolute).
//   itemsep=<dim>     Vertical glue inserted before each item (inter-item space).
//   noitemsep         Zero inter-item glue.
//   nosep             Zero inter-item glue and cancel the list's top \smallskip.
//
// Documented limitations of this subset: leftmargin sets \leftskip absolutely
// (it does not stack on an enclosing list's indent); label on description is
// ignored (its terms come from \item[term]); start/resume are enumerate-only;
// nosep cancels the leading \smallskip but not the trailing one; and dimensions
// are whatever \leftskip / \vskip accept (pt, and the other units the dimen
// scanner supports).

// counterValue returns the value of a \countdef'd control sequence (given by its
// full name, e.g. "c@enumdepth"), or 0 when it is not a count register.
func (e *Engine) counterValue(name string) int {
	if m := e.eq[name]; m != nil && m.kind == mCountRef {
		return e.count[m.code]
	}
	return 0
}

// romanSuffix maps a 1-based list depth to the kernel's per-level suffix
// (i, ii, iii, iv), clamped to the range the kernel defines.
func romanSuffix(depth int) string {
	if depth < 1 {
		depth = 1
	}
	if depth > 4 {
		depth = 4
	}
	return roman(depth)
}

// intToks renders a possibly-negative integer as a token list (a leading "-"
// for negatives, then decimal digits).
func intToks(n int) []tok {
	if n < 0 {
		return append([]tok{chTok('-', catOther)}, digitToks(-n)...)
	}
	return digitToks(n)
}

// eiEntry is one parsed key[=value] pair from the option list.
type eiEntry struct {
	key    string
	val    []tok
	hasVal bool
}

// splitTopLevel splits a token list on an "other"-category separator rune, but
// only at brace depth 0 (so a comma inside {…} does not split).
func splitTopLevel(ts []tok, sep rune) [][]tok {
	var out [][]tok
	var cur []tok
	depth := 0
	for _, t := range ts {
		switch {
		case !t.cs_ && t.cat == catBegin:
			depth++
		case !t.cs_ && t.cat == catEnd && depth > 0:
			depth--
		case depth == 0 && !t.cs_ && t.cat == catOther && t.ch == sep:
			out = append(out, cur)
			cur = nil
			continue
		}
		cur = append(cur, t)
	}
	out = append(out, cur)
	return out
}

// parseEnumitemOpts turns the raw bracket tokens into ordered key/value entries.
func parseEnumitemOpts(e *Engine, ts []tok) []eiEntry {
	var entries []eiEntry
	for _, seg := range splitTopLevel(ts, ',') {
		seg = trimSpaceToks(seg)
		if len(seg) == 0 {
			continue
		}
		parts := splitTopLevel(seg, '=')
		keyToks := trimSpaceToks(parts[0])
		key := strings.TrimSpace(e.toksToString(keyToks))
		ent := eiEntry{key: key}
		if len(parts) > 1 {
			ent.hasVal = true
			// Re-join any '=' beyond the first into the value.
			var valToks []tok
			for i := 1; i < len(parts); i++ {
				if i > 1 {
					valToks = append(valToks, chTok('=', catOther))
				}
				valToks = append(valToks, parts[i]...)
			}
			ent.val = trimSpaceToks(valToks)
		}
		entries = append(entries, ent)
	}
	return entries
}

// enumLabelBody maps an enumerate label spec to a \theenumN body: the counter
// commands become this level's register, everything else is copied verbatim.
func enumLabelBody(val []tok, suffix string) []tok {
	reg := "c@enum" + suffix
	var body []tok
	for i := 0; i < len(val); i++ {
		t := val[i]
		if t.cs_ {
			var op string
			switch t.cs {
			case "arabic":
				op = "the"
			case "alph":
				op = "@alph"
			case "Alph":
				op = "@Alph"
			case "roman":
				op = "romannumeral"
			case "Roman":
				op = "@Roman"
			}
			if op != "" {
				body = append(body, csTok(op), csTok(reg))
				// Consume an immediately-following "*" (the counter placeholder).
				if i+1 < len(val) && !val[i+1].cs_ && val[i+1].ch == '*' {
					i++
				}
				continue
			}
		}
		body = append(body, t)
	}
	return body
}

// defToks builds "\def\<name>{<body>}".
func defToks(name string, body []tok) []tok {
	out := []tok{csTok("def"), csTok(name), chTok('{', catBegin)}
	out = append(out, body...)
	return append(out, chTok('}', catEnd))
}

// assignToks builds "\<reg>=<value>\relax".
func assignToks(reg string, value []tok) []tok {
	out := []tok{csTok(reg), chTok('=', catOther)}
	out = append(out, value...)
	return append(out, csTok("relax"))
}

// doEnumitemOpt implements \@enumitemopt{<kind>}: read the optional [key=value]
// list that follows the environment and reconfigure the current list group.
func (e *Engine) doEnumitemOpt() {
	kind := strings.TrimSpace(e.toksToString(e.grabUndelimited()))
	var suffix string
	level := 0
	switch kind {
	case "enumerate":
		level = e.counterValue("c@enumdepth")
		suffix = romanSuffix(level)
	case "itemize":
		level = e.counterValue("c@itemdepth")
		suffix = romanSuffix(level)
	default:
		level = e.counterValue("@listdepth")
	}
	// \setlist defaults come first, from the most general to the most specific,
	// then the list's own [..]: a later key wins, as in enumitem.
	opts := e.setlistDefaults(kind, level)
	if local, ok := e.readEnumitemBracket(); ok {
		if len(opts) > 0 {
			opts = append(opts, chTok(',', catOther))
		}
		opts = append(opts, local...)
	}
	if len(opts) == 0 {
		return // plain \begin{env}, no \setlist: leave everything untouched.
	}
	entries := parseEnumitemOpts(e, opts)
	if len(entries) == 0 {
		return
	}
	labelStar := false

	var out []tok
	// Spacing state, resolved after scanning every key so the last one wins.
	spacingSet := false
	zeroParsep := false
	var parsepToks, topsepToks []tok
	nosep := false
	var sepToks []tok

	for _, ent := range entries {
		switch ent.key {
		case "label":
			if !ent.hasVal {
				break
			}
			switch kind {
			case "enumerate":
				// ⛔ \labelenumN, not \theenumN — the LABEL, exactly as the
				// itemize line below writes \labelitemN. It wrote the counter,
				// which is the same confusion this file's two neighbours had
				// (#845): \theenumN is what \ref prints, so "label=\alph*)" put
				// the closing parenthesis inside every cross-reference to an
				// item, and once \labelenumN carried its own decoration the two
				// stacked ("a)." where the spec says "a)"). Real enumitem puts
				// label= on the label and keeps ref= for the counter.
				out = append(out, defToks("labelenum"+suffix, enumLabelBody(ent.val, suffix))...)
			case "itemize":
				out = append(out, defToks("labelitem"+suffix, append([]tok(nil), ent.val...))...)
			}
		case "start":
			if kind != "enumerate" || !ent.hasVal {
				break
			}
			if n, err := strconv.Atoi(strings.TrimSpace(e.toksToString(ent.val))); err == nil {
				out = append(out, assignToks("c@enum"+suffix, intToks(n-1))...)
			}
		case "resume":
			if kind != "enumerate" {
				break
			}
			saved := 0
			if e.enumitemLast != nil {
				saved = e.enumitemLast[suffix]
			}
			out = append(out, assignToks("c@enum"+suffix, intToks(saved))...)
		case "leftmargin":
			if !ent.hasVal {
				break
			}
			if len(ent.val) == 1 && ent.val[0].is('*', catOther) {
				// leftmargin=* (enumitem.sty \enit@calcleft): the margin is the
				// label's width plus \labelsep, so the label starts at the outer
				// margin. Resolved after every key, so a later label= counts.
				labelStar = true
				break
			}
			labelStar = false
			out = append(out, assignToks("leftskip", append([]tok(nil), ent.val...))...)
		case "itemsep":
			if ent.hasVal {
				spacingSet = true
				nosep = false
				sepToks = append([]tok(nil), ent.val...)
			}
		case "parsep":
			// enumitem.sty sets \parsep like any list register; keys apply in order,
			// so a later noitemsep/nosep clears it (below).
			if ent.hasVal {
				parsepToks = append([]tok(nil), ent.val...)
			}
		case "topsep":
			// Like parsep: applied after the keys, and a later nosep clears it.
			if ent.hasVal {
				topsepToks = append([]tok(nil), ent.val...)
			}
		case "noitemsep":
			parsepToks = nil
			spacingSet = true
			zeroParsep = true
			nosep = false
			sepToks = stringToToks("0pt")
		case "nosep", "nolistsep":
			// nolistsep is the deprecated spelling: enumitem.sty gives it the same
			// four zeroes (\partopsep, \topsep, \itemsep, \parsep).
			parsepToks = nil
			topsepToks = nil
			spacingSet = true
			zeroParsep = true
			nosep = true
			sepToks = stringToToks("0pt")
		default:
			// Unknown key (widest, align, font, …): accepted and ignored.
		}
	}

	if spacingSet {
		if nosep {
			// nosep drops the list's top space: cancel the \addvspace\@topsepadd the
			// opener emitted (\topsep + \partopsep, its current value), then zero the
			// four registers enumitem.sty zeroes — \partopsep, \topsep, \itemsep and
			// \parsep (enumitem.sty l.725-729). \partopsep matters now that the list
			// openers add it, as latex.ltx's \@trivlist does.
			out = append(out, csTok("vskip"), chTok('-', catOther), csTok("@topsepadd"), csTok("relax"))
		}
		// Set the \itemsep register the list machinery's \@iteminterspace reads, rather
		// than wrapping \item (which would double the inter-item glue).
		out = append(out, assignToks("itemsep", sepToks)...)
		// \parsep goes with it: enumitem.sty zeroes BOTH for noitemsep (l.731-733) and
		// for nosep (l.725-729), and \@iteminterspace now adds \parsep as the list's
		// \parskip, so leaving it alone made noitemsep keep a paragraph skip enumitem
		// removes.
		// An explicit itemsep=<dim> sets only \itemsep (enumitem.sty l.247-248).
		if zeroParsep {
			out = append(out, assignToks("parsep", stringToToks("0pt"))...)
			// \list sets \parskip to \parsep after the options (latex.ltx:14238);
			// the openers set it BEFORE this primitive, so it follows \parsep here.
			out = append(out, assignToks("parskip", stringToToks("0pt"))...)
		}
		if nosep {
			out = append(out, assignToks("partopsep", stringToToks("0pt"))...)
			out = append(out, assignToks("topsep", stringToToks("0pt"))...)
			// \@topsepadd is spent at BOTH ends: enumitem zeroes the registers
			// before \@trivlist computes it, so it closes with nothing too.
			out = append(out, assignToks("@topsepadd", stringToToks("0pt"))...)
		}
	}

	if parsepToks != nil {
		// An explicit parsep= comes after the zeroing of a preceding noitemsep/nosep
		// (which clears it above), and \parskip follows it as after \list (latex.ltx:14238).
		out = append(out, assignToks("parsep", parsepToks)...)
		out = append(out, assignToks("parskip", append([]tok(nil), parsepToks...))...)
	}

	if topsepToks != nil {
		// The opener already emitted \addvspace\@topsepadd with \@topsepadd =
		// \topsep (+ \partopsep), and closes with \@topsepadd too (latex.go,
		// \gotex@listtopsp): swap the old \topsep for the new one in both.
		minus := chTok('-', catOther)
		out = append(out, csTok("vskip"), minus, csTok("topsep"), csTok("relax"))
		out = append(out, csTok("advance"), csTok("@topsepadd"), minus, csTok("topsep"))
		out = append(out, assignToks("topsep", topsepToks)...)
		out = append(out, csTok("advance"), csTok("@topsepadd"), csTok("topsep"))
		out = append(out, csTok("vskip"), csTok("topsep"), csTok("relax"))
	}

	if labelStar && (kind == "itemize" || kind == "enumerate") {
		out = append(out, e.labelStarToks(kind, suffix)...)
	}

	e.push(out)
}

// labelStarToks gives leftmargin=* for itemize and enumerate: the opener added
// its fixed indent to \leftskip; take it back and add the width of this level's
// label (an enumerate label at value 1, measured in a group so the counter is
// left alone) plus \labelsep, as enumitem's \enit@calcleft does with
// labelindent=0.
func (e *Engine) labelStarToks(kind, suffix string) []tok {
	var label []tok
	if kind == "enumerate" {
		label = append(assignToks("c@enum"+suffix, stringToToks("1")), csTok("labelenum"+suffix))
	} else {
		label = []tok{csTok("labelitem" + suffix)}
	}
	out := []tok{csTok("advance"), csTok("leftskip"), chTok('-', catOther)}
	out = append(out, stringToToks(listIndent)...)
	out = append(out, csTok("relax"), csTok("setbox"), csTok("@tempboxa"), csTok("hbox"), chTok('{', catBegin))
	out = append(out, label...)
	out = append(out, chTok('}', catEnd))
	out = append(out, csTok("advance"), csTok("leftskip"), csTok("wd"), csTok("@tempboxa"))
	return append(out, csTok("advance"), csTok("leftskip"), csTok("labelsep"))
}

// listIndent is the indent the itemize and enumerate openers add to \leftskip
// (latex.go, \advance\leftskip by24pt).
const listIndent = "24pt"

// setlistDefaults returns the \setlist options stored for a list of this kind at
// this level, most general first: all lists, all lists at the level, the kind,
// the kind at the level. Each is a macro \gotex@sl@<kind>@<level> defined by
// \@enumitemset, so a \setlist inside a group ends with it.
func (e *Engine) setlistDefaults(kind string, level int) []tok {
	lv := strconv.Itoa(level)
	var out []tok
	for _, k := range [][2]string{{"", ""}, {"", lv}, {kind, ""}, {kind, lv}} {
		m := e.eq[setlistMacro(k[0], k[1])]
		if m == nil || m.kind != mMacro || len(m.body) == 0 {
			continue
		}
		if len(out) > 0 {
			out = append(out, chTok(',', catOther))
		}
		out = append(out, m.body...)
	}
	return out
}

func setlistMacro(kind, level string) string { return "gotex@sl@" + kind + "@" + level }

// doEnumitemSet implements \@enumitemset{<star>}{<targets>}{<options>}, the body
// of \setlist[<targets>]{<options>} (star = "*" for \setlist*, which appends).
// Targets are list names and levels, comma separated; no name means every list
// and no level every level, as in enumitem.
func (e *Engine) doEnumitemSet() {
	appendTo := strings.TrimSpace(e.toksToString(e.grabUndelimited())) == "*"
	targets := e.grabUndelimited()
	opts := e.grabUndelimited()
	var kinds, levels []string
	for _, seg := range splitTopLevel(targets, ',') {
		s := strings.TrimSpace(e.toksToString(trimSpaceToks(seg)))
		if s == "" {
			continue
		}
		if _, err := strconv.Atoi(s); err == nil {
			levels = append(levels, s)
		} else {
			kinds = append(kinds, s)
		}
	}
	if len(kinds) == 0 {
		kinds = []string{""}
	}
	if len(levels) == 0 {
		levels = []string{""}
	}
	var out []tok
	for _, k := range kinds {
		for _, l := range levels {
			name := setlistMacro(k, l)
			body := append([]tok(nil), opts...)
			if m := e.eq[name]; appendTo && m != nil && m.kind == mMacro && len(m.body) > 0 {
				body = append(append(append([]tok(nil), m.body...), chTok(',', catOther)), opts...)
			}
			out = append(out, defToks(name, body)...)
		}
	}
	e.push(out)
}

// itemSepWrapper builds the tokens that wrap the current \item so that each item
// is preceded by a vertical glue of the given size:
//
//	\let\@enitemsaved\item \def\item{\vskip <sep>\relax\@enitemsaved}
func (e *Engine) itemSepWrapper(sep []tok) []tok {
	out := []tok{csTok("let"), csTok("@enitemsaved"), csTok("item")}
	body := []tok{csTok("vskip")}
	body = append(body, sep...)
	body = append(body, csTok("relax"), csTok("@enitemsaved"))
	return append(out, defToks("item", body)...)
}

// readEnumitemBracket peeks (without expansion) for an optional [ … ] group and
// returns its raw tokens. When the next token is not a '[', it is pushed back and
// (nil,false) is returned so the caller leaves the input untouched.
func (e *Engine) readEnumitemBracket() ([]tok, bool) {
	e.skipOptSpace()
	t, ok := e.getNext()
	if !ok {
		return nil, false
	}
	if t.cs_ || !(t.cat == catOther && t.ch == '[') {
		e.back(t)
		return nil, false
	}
	var toks []tok
	depth := 0
	for {
		u, ok := e.getNext()
		if !ok {
			return toks, true // unterminated: take what we have.
		}
		switch {
		case !u.cs_ && u.cat == catBegin:
			depth++
		case !u.cs_ && u.cat == catEnd && depth > 0:
			depth--
		case depth == 0 && !u.cs_ && u.cat == catOther && u.ch == ']':
			return toks, true
		}
		toks = append(toks, u)
	}
}

// recordEnumitemResume implements \@enumitemrec, called from \endenumerate before
// its \endgroup: it stores the counter value the just-finished list reached, so a
// later [resume] list at the same level can continue from it.
func (e *Engine) recordEnumitemResume() {
	if e.enumitemLast == nil {
		e.enumitemLast = map[string]int{}
	}
	suffix := romanSuffix(e.counterValue("c@enumdepth"))
	e.enumitemLast[suffix] = e.counterValue("c@enum" + suffix)
}
