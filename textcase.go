// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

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
		// \label is a macro here (classkernel.go), so the edef before this
		// leaves its \gotex@rawlabel{key}.
		case x.cs_ && (mathRefArity[x.cs] || x.cs == "gotex@rawlabel" || x.cs == "ensuremath"):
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
