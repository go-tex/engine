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
//   leftmargin=<dim>  This level's indent, added to the enclosing list's.
//   leftmargin=*      The widest label plus \labelsep.
//   itemsep= parsep= topsep= partopsep=
//                     The list register of that name.
//   noitemsep         \itemsep and \parsep zero.
//   nosep, nolistsep  \topsep, \partopsep, \itemsep and \parsep zero.
//
// Documented limitations of this subset: label on description is ignored (its
// terms come from \item[term]); start/resume are enumerate-only; and dimensions
// are whatever the dimen scanner accepts.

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

// doEnumitemOpt implements \@enumitemopt{<kind>}<body>: read the optional
// [key=value] list that follows the environment, then hand the list over to its
// body macro as
//
//	<PRE> <body>{<POST>}
//
// as enumitem.sty does with \list's second argument: the spacing keys set their
// registers BEFORE the list computes its opening space (PRE, ahead of
// \gotex@listtopsp in the body), and the keys that depend on this level's
// counter or indent come after the body set them (POST, its argument). The
// opener runs \gotex@listlevel first, so \@listdepth is already this list's
// level among all lists; a kind's own level is its depth counter plus one.
func (e *Engine) doEnumitemOpt() {
	kind := strings.TrimSpace(e.toksToString(e.grabUndelimited()))
	body, ok := e.getNext()
	if !ok {
		return
	}
	level := e.counterValue("@listdepth")
	// The body steps the kind's own depth after this primitive.
	var kindLevel int
	var suffix string
	switch kind {
	case "enumerate":
		kindLevel = e.counterValue("c@enumdepth") + 1
		suffix = romanSuffix(kindLevel)
	case "itemize":
		kindLevel = e.counterValue("c@itemdepth") + 1
		suffix = romanSuffix(kindLevel)
	case "description":
		kindLevel = e.counterValue("enitdp@description") + 1
	}
	// \setlist defaults come first, from the most general to the most specific,
	// then the list's own [..]: a later key wins, as in enumitem.
	opts := e.setlistDefaults(kind, level, kindLevel)
	if local, ok := e.readEnumitemBracket(); ok {
		if len(opts) > 0 {
			opts = append(opts, chTok(',', catOther))
		}
		opts = append(opts, local...)
	}
	pre, post := e.enumitemKeys(kind, suffix, parseEnumitemOpts(e, opts))
	out := make([]tok, 0, len(pre)+len(post)+3)
	out = append(out, pre...)
	out = append(out, body, chTok('{', catBegin))
	out = append(out, post...)
	e.push(append(out, chTok('}', catEnd)))
}

// enumitemKeys turns the option entries into the PRE and POST token lists of
// doEnumitemOpt. Every key is applied in order, one register each, as
// enumitem.sty's keys are; a key read later overrides an earlier one.
func (e *Engine) enumitemKeys(kind, suffix string, entries []eiEntry) (pre, post []tok) {
	labelStar := false
	var leftmargin []tok
	out := post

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
			leftmargin = ent.val
		case "itemsep", "parsep", "topsep", "partopsep":
			// One register each (enumitem.sty l.247-252), set before the list
			// computes its opening space and its item glue.
			if ent.hasVal {
				pre = append(pre, assignToks(ent.key, ent.val)...)
			}
		case "noitemsep":
			// enumitem.sty l.731-733: \itemsep and \parsep.
			pre = append(pre, zeroToks("itemsep", "parsep")...)
		case "nosep", "nolistsep":
			// enumitem.sty l.725-729 (nolistsep is the deprecated spelling): the
			// four list registers, before \@trivlist reads \topsep+\partopsep, so
			// the list opens AND closes with nothing.
			pre = append(pre, zeroToks("partopsep", "topsep", "itemsep", "parsep")...)
		default:
			// Unknown key (widest, align, font, …): accepted and ignored.
		}
	}
	post = out

	switch {
	case labelStar && (kind == "itemize" || kind == "enumerate"):
		post = append(post, e.labelStarToks(kind, suffix)...)
	case leftmargin != nil:
		// \leftmargin is added to the enclosing list's indent (latex.ltx \list,
		// \advance\@totalleftmargin\leftmargin): replace this level's step.
		post = append(post, csTok("advance"), csTok("leftskip"), chTok('-', catOther))
		post = append(post, stringToToks(listIndent)...)
		post = append(post, csTok("relax"), csTok("advance"), csTok("leftskip"))
		post = append(post, leftmargin...)
		post = append(post, csTok("relax"))
	}
	return pre, post
}

// widestDefs switches the counter conversions to their widest values for the
// rest of the group (\gotex@widest, latex.go).
var widestDefs = []tok{csTok("gotex@widest")}

// zeroToks builds "\<reg>=0pt\relax" for each register.
func zeroToks(regs ...string) []tok {
	var out []tok
	for _, r := range regs {
		out = append(out, assignToks(r, []tok{chTok('0', catOther), chTok('p', catLetter), chTok('t', catLetter)})...)
	}
	return out
}

// labelStarToks gives leftmargin=* for itemize and enumerate: the body added
// its fixed indent to \leftskip; take it back and add the width of this level's
// widest label plus \labelsep, as enumitem's \enit@calcleft does with
// labelindent=0. The widest values are enumitem's defaults (enumitem.sty
// l.584-588): 0 for \arabic, m for \alph, viii for \roman, and their capitals;
// the label is measured in a group, so the counter and the conversions are
// left alone.
func (e *Engine) labelStarToks(kind, suffix string) []tok {
	var label []tok
	if kind == "enumerate" {
		label = append(label, widestDefs...)
		label = append(label, assignToks("c@enum"+suffix, stringToToks("0"))...)
		label = append(label, csTok("labelenum"+suffix))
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
//
// The two levels differ (enumitem.sty \enit@preset, l.957-960): a target
// without a kind ("[2]") is looked up by \@listdepth, the depth among all lists;
// a kind's target ("[enumerate,2]") by that kind's own depth (\@enumdepth,
// \@itemdepth, \enitdp@description), so an enumerate inside an itemize is
// enumerate level 1 and list level 2.
func (e *Engine) setlistDefaults(kind string, listLevel, kindLevel int) []tok {
	lv, kv := strconv.Itoa(listLevel), strconv.Itoa(kindLevel)
	var out []tok
	for _, k := range [][2]string{{"", ""}, {"", lv}, {kind, ""}, {kind, kv}} {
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
	// Every target gets its own copy of the options, so the output is
	// kinds x levels x options: a short \setlist with many names is quadratic in
	// its input. Count it before building it, and refuse past maxTokenList as
	// any other replacement text would be (\setlist* also grows the stored body
	// on each call, and is counted here with it).
	var total int64
	for _, k := range kinds {
		for _, l := range levels {
			n := int64(len(opts)) + 4 // \def \name { … }
			if m := e.eq[setlistMacro(k, l)]; appendTo && m != nil && m.kind == mMacro {
				n += int64(len(m.body)) + 1
			}
			if total += n; total > maxTokenList {
				e.tripTokenCapacity()
				return
			}
		}
	}
	out := make([]tok, 0, total)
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
