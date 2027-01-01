// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import "strings"

// \MakeUppercase and \MakeLowercase are latex.ltx's \text_uppercase:n and
// \text_lowercase:n: they change the words and leave maths and the arguments of
// \label, \ref and \cite as written (expl3 \l_text_case_exclude_arg_tl and
// \l_text_math_delims_tl). The \uppercase primitive changes every character, so
// a heading style ending in \MakeUppercase, which receives the whole title,
// turned the keys into ones nobody had defined.

// doTextCase is \gotex@textuppercase and \gotex@textlowercase: \uppercase and
// \lowercase over the next {group}, except for maths and keys.
func (e *Engine) doTextCase(up bool) {
	e.skipOptSpace()
	t, ok := e.getXToken()
	if !ok || !(t.cat == catBegin && !t.cs_) {
		return
	}
	g := e.grabGroup()
	math := false
	for i := 0; i < len(g); i++ {
		switch x := g[i]; {
		case x.cs_ && x.cs == "begin":
			i = skipBegin(g, i+1) - 1
		case x.cs_ && x.cs == "end": // the name only: what follows is text
			i = skipArguments(g, i+1) - 1
		case x.cs_ && keepsCase(x.cs):
			i = skipArguments(g, i+1) - 1
		case x.cs_ && x.cs == "(":
			math = true
		case x.cs_ && x.cs == ")":
			math = false
		case x.cs_:
		case x.cat == catMath:
			math = !math
		case !math:
			g[i].ch = e.caseOf(x.ch, up)
		}
	}
	e.push(g)
}

// keepsCase reports whether the argument of the command named cs is left as
// written: a key or a formula. A robust command reaches here as \cs<space>,
// which is what \protected@edef leaves of it. \label is a macro here, so the
// expansion leaves its \gotex@rawlabel{key}; \ensuremath is one too, and is only
// seen when the argument writes \protect before it.
func keepsCase(cs string) bool {
	cs = strings.TrimSuffix(cs, " ")
	if mathRefArity[cs] {
		return true
	}
	switch cs {
	case "gotex@rawlabel", "ensuremath",
		"citenum", "citeyearpar", "citefullauthor", "Citealt", "Citealp", "Citeauthor":
		return true
	}
	return false
}

// skipBegin returns the index past what a case shift leaves of \begin, whose
// arguments start at g[i]. LaTeX keeps the environment's name. An alignment
// keeps its column specification here too: LaTeX shifts it, and then {C} or {x}
// is an illegal preamble that it reports and still prints, while the engine
// drops the cells of a column it does not know.
func skipBegin(g []tok, i int) int {
	j := skipArguments(g, i)
	var name strings.Builder
	for _, t := range g[i:j] {
		if !t.cs_ && t.cat != catBegin && t.cat != catEnd && t.cat != catSpace {
			name.WriteRune(t.ch)
		}
	}
	switch name.String() {
	case "tabular", "array", "longtable": // [pos]{columns}
		return skipArguments(g, j)
	case "tabular*", "tabularx", "tabulary": // {width}[pos]{columns}
		return skipArguments(g, skipArguments(g, j))
	}
	return j
}

// skipArguments returns the index past the arguments that start at g[i]: an
// optional star, any [notes], then one {group} or single token.
func skipArguments(g []tok, i int) int {
	is := func(r rune) bool { return i < len(g) && !g[i].cs_ && g[i].ch == r }
	spaces := func() {
		for i < len(g) && !g[i].cs_ && g[i].cat == catSpace {
			i++
		}
	}
	if is('*') {
		i++
	}
	for spaces(); is('['); spaces() {
		for depth := 0; i < len(g) && !(depth == 0 && is(']')); i++ {
			depth += braceStep(g[i])
		}
		i++
	}
	for depth := 0; i < len(g); {
		depth += braceStep(g[i])
		i++
		if depth == 0 {
			break
		}
	}
	return i
}

// braceStep is what t does to the brace depth of a token list.
func braceStep(t tok) int {
	switch {
	case t.cs_:
		return 0
	case t.cat == catBegin:
		return 1
	case t.cat == catEnd:
		return -1
	}
	return 0
}
