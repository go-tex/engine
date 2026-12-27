// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strconv"
	"strings"
)

// formatPt renders a dimension in scaled points the way TeX's \the does, using
// print_scaled (§103): e.g. 196608 → "3.0pt", 4736287 → "72.26999pt".
func formatPt(sp int) string {
	var b strings.Builder
	if sp < 0 {
		b.WriteByte('-')
		sp = -sp
	}
	b.WriteString(strconv.Itoa(sp / unity)) // integer part
	b.WriteByte('.')
	s := 10*(sp%unity) + 5
	delta := 10
	for {
		if delta > unity {
			s += unity/2 - 50000 // round the last displayed digit
		}
		b.WriteByte(byte('0' + s/unity))
		s = 10 * (s % unity)
		delta *= 10
		if s <= delta {
			break
		}
	}
	b.WriteString("pt")
	return b.String()
}

// expandableSet lists the primitives that act in the gullet (expansion).
var expandableSet = map[string]bool{
	"expandafter": true, "csname": true, "noexpand": true, "string": true,
	"the": true, "number": true, "romannumeral": true, "jobname": true,
	// ⛔ \fontname IS A CONVERT PRIMITIVE AND CONVERT PRIMITIVES EXPAND.
	// tex.web §468-472 puts it with \string, \number and \jobname — all of
	// which are here — and a document asks for it inside \message, \edef or an
	// \ifx comparison, never as a standalone command. Registered as an ordinary
	// primitive it printed its own tokens in exactly the place it was wanted.
	"fontname": true,
	"if":       true, "ifnum": true, "ifx": true, "ifodd": true, "ifcase": true,
	"iftrue": true, "iffalse": true, "else": true, "fi": true, "or": true, "ifcat": true,
	"ifdim":   true,
	"ifmmode": true, "ifhmode": true, "ifvmode": true, "ifinner": true,
	"ifvoid": true, "ifhbox": true, "ifvbox": true,
	// xparse argument tests (see xparse.go) act in the gullet like conditionals.
	"IfNoValueTF": true, "IfNoValueT": true, "IfNoValueF": true,
	"IfValueTF": true, "IfValueT": true, "IfValueF": true,
	"IfBooleanTF": true, "IfBooleanT": true, "IfBooleanF": true,
	// \gotex@checkenv acts in the gullet exactly like \csname (into which \begin
	// feeds), so \begin keeps expanding cleanly wherever it did before.
	"gotex@checkenv": true,
	"gotex@endenv":   true,
}

func isExpandable(name string) bool { return expandableSet[name] }

// stomachInGullet lists the two expandable primitives that nevertheless change the
// STOMACH's state: \gotex@checkenv opens \begin's group and sets \@currenvir,
// \gotex@endenv closes it. In LaTeX that work is done by \begingroup, \endgroup
// and \def inside \begin's body — all unexpandable, so a lookahead expanding
// \begin stops in front of them (tex.web §380: get_x_token returns any command
// code <= max_command untouched). Ours are reached through expansion instead, so a
// scan that merely LOOKS ahead — \abovecaptionskip=40pt scanning for "plus" before
// \begin{figure} — used to open the environment's group mid-assignment, and the
// assignment was undone at \end. getXToken holds them back while e.lookahead > 0.
var stomachInGullet = map[string]bool{"gotex@checkenv": true, "gotex@endenv": true}

func isIfPrim(name string) bool {
	if etexIfPrims[name] {
		return true
	}
	switch name {
	case "if", "ifnum", "ifx", "ifodd", "ifcase", "iftrue", "iffalse", "ifcat", "ifdim",
		"ifmmode", "ifhmode", "ifvmode", "ifinner", "ifvoid", "ifhbox", "ifvbox":
		return true
	}
	return false
}

func (e *Engine) prim(name string, fn func(*Engine)) {
	e.eq[name] = &meaning{kind: mPrim, name: name, prim: fn}
}

// loadPrimitives installs the built-in control sequences.
func (e *Engine) loadPrimitives() {
	// definitions
	e.prim("def", func(e *Engine) { e.doDef(false, false) })
	e.prim("gdef", func(e *Engine) { e.doDef(true, false) })
	e.prim("edef", func(e *Engine) { e.doDef(false, true) })
	e.prim("xdef", func(e *Engine) { e.doDef(true, true) })
	e.prim("let", func(e *Engine) { e.doLet(false) })
	e.prim("futurelet", func(e *Engine) { e.doFuturelet(false) })
	// \afterassignment saves one token to be inserted once the next assignment
	// has been carried out (see flushAfterAssignment).
	e.prim("afterassignment", func(e *Engine) {
		if t, ok := e.getNext(); ok {
			e.afterToken = &t
		}
	})
	e.prim("global", func(e *Engine) { e.doGlobal() })
	e.prim("chardef", func(e *Engine) { e.doChardef(false, false) })
	e.prim("mathchardef", func(e *Engine) { e.doChardef(false, true) })
	e.prim("countdef", func(e *Engine) { e.doCountdef() })
	e.prim("newcount", func(e *Engine) { e.doNewcount() })

	// registers & arithmetic
	e.prim("count", func(e *Engine) { e.doCountAssign(false) })
	e.prim("dimen", func(e *Engine) { e.doDimenAssign(false) })
	e.prim("dimendef", func(e *Engine) { e.doDimendef() })
	e.prim("newdimen", func(e *Engine) { e.doNewdimen() })
	e.prim("skip", func(e *Engine) { e.doSkipAssign(false) })
	e.prim("skipdef", func(e *Engine) { e.doSkipdef() })
	e.prim("newskip", func(e *Engine) { e.doNewskip() })
	e.prim("advance", func(e *Engine) { e.doAdvance(false) })
	e.prim("multiply", func(e *Engine) { e.doMultiply(false) })
	e.prim("catcode", func(e *Engine) { e.doCatcode(false) })

	// grouping & misc
	e.prim("begingroup", func(e *Engine) { e.beginGroupKind(semiSimpleGroup) })
	e.prim("endgroup", func(e *Engine) { e.closeSemiSimple() })
	// \bgroup and \egroup are \let to the group-opening/closing characters, so they
	// act as an implicit { and } (TeX §1063). Real classes rely on this, e.g.
	// amsart's \setbox\abstractbox=\vtop\bgroup … \egroup — without it the box never
	// opens and its material (the abstract, and everything after) leaks/vanishes.
	e.define("bgroup", &meaning{kind: mLetChar, ch: '{', cat: catBegin}, true)
	e.define("egroup", &meaning{kind: mLetChar, ch: '}', cat: catEnd}, true)
	// \@sptoken is a SPACE token, latex.ltx:1619 —
	//
	//	\def\:{\let\@sptoken= } \:  % this makes \@sptoken a space token
	//
	// and LaTeX's own look-ahead tests against it (latex.ltx:1609, \@ifnch's
	// \ifx\@let@token\@sptoken). Left UNDEFINED, every such \ifx compares a space
	// against an undefined control sequence and takes the wrong branch, silently.
	//
	// keyval's space trimmer is built on exactly that test (keyval.sty:47-52):
	//
	//	\def\KV@@sp@d{\ifx\KV@tempa\@sptoken \expandafter\KV@@sp@b
	//	  \else\expandafter\KV@@sp@b\expandafter#1\fi}
	//
	// so \setkeys{fam}{ key = value } looked the key up as "\KV@fam@ key" and
	// reported it undefined — and a preamble writes its options with spaces. Witness,
	// through the real xkeyval: \XKV@sp@deflist\lst{ p , q } gave " p, q" where
	// tectonic gives "p,q".
	e.define("@sptoken", &meaning{kind: mLetChar, ch: ' ', cat: catSpace}, true)
	e.prim("relax", func(e *Engine) {})
	// The end-of-isolated-run marker is \relax wherever it escapes: see sentinel.
	e.eq[sentinel.cs] = &meaning{kind: mPrim, name: "relax", prim: func(e *Engine) {}}
	// \lastskip is READ-ONLY (tex.web §424): scanDimen and scanGlue answer it,
	// and executing it on its own does nothing. It is not a register.
	e.prim("lastskip", func(e *Engine) {})
	// beamer hides what an overlay has not reached by wrapping it in pgf's
	// invisibility pair (beamerbaseoverlay.sty:316, \beamer@startcovered). The pair
	// lives in a pgfsys driver this engine does not load, so without these it was
	// undefined — skipped, in lenient mode — and every step of a \pause'd frame came
	// out carrying the WHOLE frame. Covered material keeps its metrics and draws no
	// ink, which is what beamer means by covered: the page must not move as the
	// steps arrive.
	e.prim("pgfsys@begininvisible", func(e *Engine) { e.coveringDepth++ })
	e.prim("pgfsys@endinvisible", func(e *Engine) {
		if e.coveringDepth > 0 {
			e.coveringDepth--
		}
	})
	// \nullfont selects the empty font (see nullfont.go); it is a font switch, so
	// it is scoped by the enclosing group like any other.
	e.eq["nullfont"] = &meaning{kind: mFont, font: nullFont{}, name: "nullfont"}
	e.prim("message", func(e *Engine) { e.doMessage() })
	e.prim("special", func(e *Engine) { e.doSpecial() })

	// expansion
	e.prim("expandafter", func(e *Engine) { e.doExpandafter() })
	e.prim("csname", func(e *Engine) { e.doCsname() })
	e.prim("endcsname", func(e *Engine) {})
	e.prim("noexpand", func(e *Engine) { e.doNoexpand() })
	e.prim("string", func(e *Engine) { e.doString() })
	e.prim("number", func(e *Engine) { e.pushString(strconv.Itoa(e.scanInt())) })
	e.prim("the", func(e *Engine) { e.doThe() })
	// \showthe prints what \the would give and carries on (tex.web:23721-23726); see
	// showthe.go for why the operand is read by \the itself rather than re-parsed.
	e.prim("showthe", func(e *Engine) { e.doShowThe() })
	// \addvspace's body: "leave AT LEAST this much", a maximum against the skip
	// already on the list rather than a sum. See addvspace.go.
	e.prim("gotex@addvspace", func(e *Engine) { e.addVSpaceToPage(e.scanGlue()) })
	e.prim("gotex@addpenalty", func(e *Engine) { e.addPenaltyBeforeSkip(e.scanInt()) })
	e.prim("romannumeral", func(e *Engine) { e.pushString(roman(e.scanInt())) })

	// e-TeX expressions (see etex.go). Executed on their own they contribute
	// their value, as \the would print it; the scanners below read them as
	// internal quantities.
	e.prim("numexpr", func(e *Engine) { e.pushString(strconv.Itoa(e.scanExpr(false))) })
	e.prim("dimexpr", func(e *Engine) { e.pushString(formatPt(e.scanExpr(true))) })

	// conditionals
	e.prim("ifnum", func(e *Engine) { e.doIf(e.scanCond(e.evalIfnum)) })
	e.prim("ifodd", func(e *Engine) { e.doIf(e.scanCond(func() bool { return e.scanInt()%2 != 0 })) })
	e.prim("ifx", func(e *Engine) { e.doIf(e.evalIfx()) })
	e.prim("if", func(e *Engine) { e.doIf(e.scanCond(e.evalIf)) })
	e.prim("iftrue", func(e *Engine) { e.doIf(true) })
	e.prim("iffalse", func(e *Engine) { e.doIf(false) })
	e.prim("ifcase", func(e *Engine) { e.doIfcase() })
	e.prim("else", func(e *Engine) {
		if e.insertRelax("else") {
			return
		}
		e.closeCond()
		e.skipToFi()
	})
	e.prim("fi", func(e *Engine) {
		if !e.insertRelax("fi") {
			e.closeCond()
		}
	})
	e.prim("or", func(e *Engine) {
		if e.insertRelax("or") {
			return
		}
		e.closeCond()
		e.skipToFi()
	})

	// e-TeX's conditionals and expansion primitives — see etexif.go.
	e.loadETeXConditionals()
	e.loadETeXExpansion()

	// \selectfont's engine-side primitive — see font.go.
	e.loadSelectFont()
	// \fontseries, \fontshape and \selectfont with the kernel's merge rules — nfss.go.
	e.loadNFSS()

	// The xparse / LaTeX3 document-command interface — see xparse.go.
	e.loadXparse()

	// TeX's named integer/dimension/glue parameters — see texparams.go.
	e.loadTeXParams()

	// The standard colour names, in the form a colour-reading package expects
	// (see colorbridge.go).
	e.publishNamedColors()

	// siunitx subset (\num, \si, \unit, \SI/\qty, \ang) — see siunitx.go.
	e.loadSIUnitx()
}

// ── definitions ─────────────────────────────────────────────────────────────

// nativeDisplayMathEnv lists the multi-line display environments the engine
// typesets itself (doAlignEnv). A publisher class routinely copies latex.ltx's
// own definition of one of these verbatim in order to tweak its spacing — and
// that definition is built on \halign inside $$…$$, which the math renderer
// cannot run. Taking the copy therefore does not change the spacing, it loses
// the environment: arxiv.cls's \def\eqnarray put \everycr{}\halign to
// \displaywidth… through the math path, which failed and left the rest of the
// document typesetting its formulas in TEXT mode, where every math command is
// undefined and the lenient path eats its argument. Keeping ours renders the
// equations; taking theirs renders nothing and takes the surrounding prose with
// it.
var nativeDisplayMathEnv = map[string]bool{
	"eqnarray": true, "eqnarray*": true,
	"align": true, "align*": true,
	"gather": true, "gather*": true,
	"multline": true, "multline*": true,
}

// bodyUsesHalign reports whether a macro body drives \halign — the alignment
// primitive the math renderer has no way to execute.
func bodyUsesHalign(body []tok) bool {
	for _, t := range body {
		if t.cs_ && t.cs == "halign" {
			return true
		}
	}
	return false
}

func (e *Engine) doDef(global, expandBody bool) {
	name := e.scanCSName()
	params, body := e.scanDefText()
	if expandBody {
		body = e.expandList(body)
	}
	// A \halign-based redefinition of an environment we typeset natively is
	// dropped, and so is its matching \end… half, which would otherwise close an
	// environment that never opened.
	if nativeDisplayMathEnv[name] && bodyUsesHalign(body) {
		if e.keptNativeEnv == nil {
			e.keptNativeEnv = map[string]bool{}
		}
		e.keptNativeEnv[name] = true
		return
	}
	if strings.HasPrefix(name, "end") && e.keptNativeEnv[strings.TrimPrefix(name, "end")] {
		return
	}
	protected := e.pendingProtected
	long := e.pendingLong
	e.pendingProtected, e.pendingLong = false, false
	if name != "" {
		e.define(name, &meaning{kind: mMacro, params: params, body: body, protected: protected, long: long}, global)
	}
}

func (e *Engine) doLet(global bool) {
	name := e.scanCSName()
	e.skipOptSpace()
	if t, ok := e.getNext(); ok && t.is('=', catOther) {
		e.skipOptSpace0()
	} else if ok {
		e.back(t)
	}
	rhs, ok := e.getNext()
	if !ok {
		return
	}
	e.assignLetMeaning(name, rhs, global)
}

// assignLetMeaning gives the control sequence `name` the meaning carried by the
// token `rhs` — a copy of another control sequence's meaning, mUndef for an
// undefined one, or a "let character" for a character token. Shared by \let and
// \futurelet.
func (e *Engine) assignLetMeaning(name string, rhs tok, global bool) {
	if name == "" {
		return
	}
	if rhs.cs_ {
		if m := e.eq[rhs.cs]; m != nil {
			cp := *m
			e.define(name, &cp, global)
			return
		}
		e.define(name, &meaning{kind: mUndef}, global)
		return
	}
	e.define(name, &meaning{kind: mLetChar, ch: rhs.ch, cat: rhs.cat}, global)
}

// doFuturelet implements \futurelet\cs<t1><t2>: it lets \cs take the meaning of
// t2 WITHOUT consuming either token — t1 and t2 are left in the input so the
// next thing processed is t1. This is the one-token lookahead that generic
// LaTeX scanners (\@ifnextchar, elsarticle's \elem@thanksref loop, …) rely on.
func (e *Engine) doFuturelet(global bool) {
	name := e.scanCSName()
	t1, ok1 := e.getNext()
	if !ok1 {
		return
	}
	t2, ok2 := e.getNext()
	if !ok2 {
		e.assignLetMeaning(name, t1, global)
		e.back(t1)
		return
	}
	e.assignLetMeaning(name, t2, global)
	e.push([]tok{t1, t2})
}

func (e *Engine) skipOptSpace0() {
	if t, ok := e.getNext(); ok && !(t.cat == catSpace && !t.cs_) {
		e.back(t)
	}
}

func (e *Engine) doGlobal() {
	t, ok := e.getXToken()
	if !ok || !t.cs_ {
		return
	}
	m := e.eq[t.cs]
	if m == nil {
		return
	}
	// A \global-prefixed assignment through a register alias (\global\topskip42\p@,
	// \global\@tempcnta…). The engine's registers are otherwise unscoped, so the
	// global flag only matters for the \count/\dimen/\skip save stack; either way the
	// value must be consumed so it is not typeset.
	switch m.kind {
	case mCountRef:
		e.countRefAssign(m.code, true)
		return
	case mDimenRef:
		e.dimenRefAssign(m.code, true)
		return
	case mSkipRef:
		e.skipRefAssign(m.code, true)
		return
	case mToksRef:
		e.toksRefAssign(m.code)
		return
	}
	if m.kind != mPrim {
		e.back(t) // best-effort: run it locally (global scope not modelled here)
		return
	}
	switch m.name {
	case "def":
		e.doDef(true, false)
	case "edef":
		e.doDef(true, true)
	case "let":
		e.doLet(true)
	case "futurelet":
		e.doFuturelet(true)
	case "count":
		e.doCountAssign(true)
	case "dimen":
		e.doDimenAssign(true)
	case "advance":
		e.doAdvance(true)
	case "multiply":
		e.doMultiply(true)
	case "divide":
		e.doDivide(true)
	case "chardef":
		e.doChardef(true, false)
	case "mathchardef":
		e.doChardef(true, true)
	case "setbox":
		e.doSetbox(true)
	case "catcode":
		e.doCatcode(true)
	// \global in front of a LaTeX length command. In TeX a prefix applies to the
	// assignment it finds after EXPANDING what follows (tex.web §1211 takes the next
	// non-blank non-relax NON-CALL token), and \setlength is a macro there —
	// ltlength.dtx: \def\setlength#1#2{#1 #2\relax} — so \global reaches the register
	// assignment by itself. Here these are primitives, which getXToken does not
	// expand, so the prefix has to be handed to them.
	case "setlength":
		e.doSetlength(false, true)
	case "addtolength":
		e.doSetlength(true, true)
	case "settowidth":
		e.doSettodim('w', true)
	case "settoheight":
		e.doSettodim('h', true)
	case "settodepth":
		e.doSettodim('d', true)
	case "hsize", "textwidth", "columnwidth", "linewidth", "vsize", "parindent", "baselineskip":
		// \global\hsize=… : the engine's own dimension parameters are scoped like
		// registers now, so the global flag has to reach the assignment or the
		// enclosing group would put the old value back.
		_, set, _ := e.engineDimenParam(t, true)
		e.scanEquals()
		if m.name == "baselineskip" {
			set(e.scanGlue().width)
		} else {
			set(e.scanDimen())
		}
	default:
		e.back(t) // \global\setbox…, \global\toks…, etc.: run the assignment locally
	}
}

// doChardef handles \chardef\name=<n> and, with math set, \mathchardef\name=<n>.
// Both make \name a constant that reads as the integer <n> wherever a number is
// wanted (\the, \count0=\name, \ifnum, …); they differ in MEANING, so \ifx
// separates a \chardef from a \mathchardef of the same value and \meaning prints
// \char"1F4 against \mathchar"1F4 — checked against real TeX. Packages reach for
// \mathchardef purely to get an integer constant that costs no \count register
// (etoolbox's roman-numeral table, LaTeX's \@M = 10000).
func (e *Engine) doChardef(global, math bool) {
	name := e.scanCSName()
	e.scanEquals()
	code := e.scanInt()
	if name != "" {
		e.define(name, &meaning{kind: mCharDef, code: code, mathChar: math}, global)
	}
}

// doCountdef handles \countdef\name=<n>: \name becomes an alias for \count<n>.
func (e *Engine) doCountdef() {
	name := e.scanCSName()
	e.scanEquals()
	n := e.scanInt()
	if name != "" {
		e.define(name, &meaning{kind: mCountRef, code: n}, false)
	}
}

// doNewcount handles \newcount\name: allocate the next free \count register and
// \countdef \name to it (a primitive stand-in for plain.tex's allocator).
func (e *Engine) doNewcount() {
	name := e.scanCSName()
	if name == "" {
		return
	}
	if e.allocCnt >= registerPoolSize {
		e.noteRegisterExhausted(`\count`)
		return
	}
	// Allocation is GLOBAL: ltplain.dtx's \e@alloc ends with `\global#2#6\allocationnumber`,
	// so \newcount\x inside a group leaves \x a register afterwards.
	e.define(name, &meaning{kind: mCountRef, code: e.allocCnt}, true)
	e.allocCnt++
}

// countRefAssign handles an assignment to a \countdef'd register: \name=<v>.
func (e *Engine) countRefAssign(code int, global bool) {
	e.scanEquals()
	v := e.scanInt()
	e.setCount(code, v, global)
}

// countIndex reads a count-register reference for \advance/\multiply/\the: either
// the \count primitive followed by a number, or a \countdef'd control sequence.
func (e *Engine) countIndex() (int, bool) {
	t, ok := e.getXToken()
	if !ok || !t.cs_ {
		if ok {
			e.back(t)
		}
		return 0, false
	}
	m := e.eq[t.cs]
	if m == nil {
		e.back(t)
		return 0, false
	}
	if m.kind == mCountRef {
		return m.code, true
	}
	if m.kind == mPrim && m.name == "count" {
		return e.scanInt(), true
	}
	e.back(t)
	return 0, false
}

// ── registers ───────────────────────────────────────────────────────────────

func (e *Engine) doCountAssign(global bool) {
	i := e.scanInt()
	e.scanEquals()
	v := e.scanInt()
	e.setCount(i, v, global)
}

// doDimenAssign handles \dimen<n>=<dimen>.
func (e *Engine) doDimenAssign(global bool) {
	i := e.scanInt()
	e.scanEquals()
	v := e.scanDimen()
	e.setDimen(i, v, global)
}

// doDimendef handles \dimendef\name=<n>.
func (e *Engine) doDimendef() {
	name := e.scanCSName()
	e.scanEquals()
	n := e.scanInt()
	if name != "" {
		e.define(name, &meaning{kind: mDimenRef, code: n}, false)
	}
}

// doNewdimen handles \newdimen\name (allocate the next free \dimen register).
func (e *Engine) doNewdimen() {
	name := e.scanCSName()
	if name == "" {
		return
	}
	if e.allocDim >= registerPoolSize {
		e.noteRegisterExhausted(`\dimen`)
		return
	}
	e.define(name, &meaning{kind: mDimenRef, code: e.allocDim}, true) // global, see doNewcount
	e.allocDim++
}

// dimenRefAssign handles an assignment to a \dimendef'd register: \name=<dimen>.
func (e *Engine) dimenRefAssign(code int, global bool) {
	e.scanEquals()
	e.setDimen(code, e.scanDimen(), global)
}

// dimenIndex reads a dimen-register reference: the \dimen primitive followed by a
// number, or a \dimendef'd control sequence. ok=false if the next token is neither.
func (e *Engine) dimenIndex() (int, bool) {
	t, ok := e.getXToken()
	if !ok {
		return 0, false
	}
	if t.cs_ {
		if m := e.eq[t.cs]; m != nil {
			if m.kind == mDimenRef {
				return m.code, true
			}
			if m.kind == mPrim && m.name == "dimen" {
				return e.scanInt(), true
			}
		}
	}
	e.back(t)
	return 0, false
}

// doSkipAssign handles \skip<n>=<glue>.
func (e *Engine) doSkipAssign(global bool) {
	i := e.scanInt()
	e.scanEquals()
	e.setSkip(i, e.scanGlue(), global)
}

// doSkipdef handles \skipdef\name=<n>.
func (e *Engine) doSkipdef() {
	name := e.scanCSName()
	e.scanEquals()
	n := e.scanInt()
	if name != "" {
		e.define(name, &meaning{kind: mSkipRef, code: n}, false)
	}
}

// doNewskip handles \newskip\name (allocate the next free \skip register).
func (e *Engine) doNewskip() {
	name := e.scanCSName()
	if name == "" {
		return
	}
	if e.allocSkp >= registerPoolSize {
		e.noteRegisterExhausted(`\skip`)
		return
	}
	e.define(name, &meaning{kind: mSkipRef, code: e.allocSkp}, true) // global, see doNewcount
	e.allocSkp++
}

// skipRefAssign handles an assignment to a \skipdef'd register: \name=<glue>.
func (e *Engine) skipRefAssign(code int, global bool) {
	e.scanEquals()
	e.setSkip(code, e.scanGlue(), global)
}

// skipIndex reads a skip-register reference: the \skip primitive followed by a
// number, or a \skipdef'd control sequence. ok=false if the next token is neither.
func (e *Engine) skipIndex() (int, bool) {
	t, ok := e.getXToken()
	if !ok {
		return 0, false
	}
	if t.cs_ {
		if m := e.eq[t.cs]; m != nil {
			if m.kind == mSkipRef {
				return m.code, true
			}
			if m.kind == mPrim && m.name == "skip" {
				return e.scanInt(), true
			}
		}
	}
	e.back(t)
	return 0, false
}

func (e *Engine) doAdvance(global bool) {
	// \advance\leftskip / \advance\rightskip: the special per-line glue
	// parameters are primitives, not skip registers, so the register paths
	// below never match them. Handle them explicitly so nested list
	// environments can accumulate indentation with \advance\leftskip by24pt.
	if t, ok := e.getXToken(); ok {
		// The engine's own dimension parameters (\hsize and friends) are
		// primitives, not registers, so the register paths below never match them.
		if get, set, isParam := e.engineDimenParam(t, global); isParam {
			e.skipByKeyword()
			set(get() + e.scanDimen())
			return
		}
		if t.cs_ {
			if m := e.eq[t.cs]; m != nil && m.kind == mPrim && (m.name == "leftskip" || m.name == "rightskip") {
				e.skipByKeyword()
				g := e.scanGlue()
				if m.name == "leftskip" {
					if !global && len(e.groups) > 0 {
						e.save = append(e.save, saveItem{kind: 6, oldg: e.leftskip})
					}
					e.leftskip = addGlue(e.leftskip, g)
				} else {
					if !global && len(e.groups) > 0 {
						e.save = append(e.save, saveItem{kind: 7, oldg: e.rightskip})
					}
					e.rightskip = addGlue(e.rightskip, g)
				}
				return
			}
		}
		e.back(t)
	}
	if i, ok := e.countIndex(); ok {
		e.skipByKeyword()
		v := e.scanInt()
		e.setCount(i, e.getCount(i)+v, global)
		return
	}
	if i, ok := e.dimenIndex(); ok {
		e.skipByKeyword()
		v := e.scanDimen()
		e.setDimen(i, e.getDimen(i)+v, global)
		return
	}
	if i, ok := e.skipIndex(); ok {
		e.skipByKeyword()
		g := e.scanGlue()
		e.setSkip(i, addGlue(e.getSkip(i), g), global)
	}
}

// engineDimenParam matches the dimension parameters the engine models as
// primitives of its own (\hsize and friends) rather than as registers, and gives
// read/write access to the value behind the name. Arithmetic on them —
// \advance\hsize, \divide\textwidth\p@ — has to work like arithmetic on any
// other dimension: a class computes its page geometry that way (LaTeX's size
// option files round every length with \divide…\multiply), and a parameter that
// silently ignores the operation ends up holding nonsense.
func (e *Engine) engineDimenParam(t tok, global bool) (get func() int, set func(int), ok bool) {
	if !t.cs_ {
		return nil, nil, false
	}
	m := e.eq[t.cs]
	if m == nil || m.kind != mPrim {
		return nil, nil, false
	}
	switch m.name {
	case "hsize":
		return func() int { return e.hsize }, func(v int) { e.setEngineDimen(saveHsize, &e.hsize, v, global) }, true
	case "textwidth":
		return func() int { return e.fullWidth() }, func(v int) { e.setTextWidth(v, global) }, true
	case "columnwidth":
		return func() int { return e.columnWidthValue() }, func(v int) { e.setColumnWidth(v, global) }, true
	case "linewidth":
		return func() int { return e.lineWidthValue() }, func(v int) { e.setLineWidth(v, global) }, true
	case "vsize":
		return func() int { return e.vsize }, func(v int) { e.setEngineDimen(saveVsize, &e.vsize, v, global) }, true
	case "parindent":
		return func() int { return e.parindent }, func(v int) { e.setEngineDimen(saveParindent, &e.parindent, v, global) }, true
	case "baselineskip":
		return func() int { return e.baselineskip }, func(v int) { e.setEngineDimen(saveBaselineskip, &e.baselineskip, v, global) }, true
	case "lineskip":
		return func() int { return e.lineskip }, func(v int) {
			e.setEngineDimen(saveLineskip, &e.lineskip, v, global)
		}, true
	case "lineskiplimit":
		return func() int { return e.lineskiplimit }, func(v int) {
			e.setEngineDimen(saveLineskiplimit, &e.lineskiplimit, v, global)
		}, true
	case "prevdepth":
		// NOT setEngineDimen, and that is the one thing not to take by analogy with
		// the four above. tex.web §213:
		//
		//	@d aux==cur_list.aux_field {auxiliary data about the current list}
		//	@d prev_depth==aux.sc {the name of |aux| in vertical mode}
		//
		// prev_depth lives in the semantic NEST, not the save stack, so an assignment
		// inside {…} is not undone at the closing brace — it is undone when a LIST
		// ends, which the existing save/restore at list boundaries already does
		// (stomach.go buildBoxList, footnote.go, fancyhdr.go). A savePrevdepth case
		// would break \nointerlineskip the moment it appeared inside a group.
		//
		// That same @d block is why two probes of this died before measuring
		// anything: prev_depth and space_factor are the SAME field, so \the\prevdepth
		// in horizontal mode is an error and tectonic produced no PDF at all.
		return func() int { return e.prevDepth }, func(v int) { e.prevDepth = v }, true
	}
	return nil, nil, false
}

// The save-stack kinds for the engine's own dimension parameters. They are
// parameters rather than registers, so the register paths do not cover them and
// each needs its own kind (see setEngineDimen).
const (
	saveHsize        = 11
	saveVsize        = 12
	saveParindent    = 13
	saveBaselineskip = 14
	saveTextWidth    = 15
	// \f@baselineskip, the UNSTRETCHED skip the current size states, is scoped in
	// LaTeX too: \set@fontsize \edef's it inside whatever group is open
	// (latex.ltx:8537). It needs its own kind because baselineStretchFactor
	// recovers the line-spacing factor as the RATIO of the two skips, so a
	// baseBaselineskip that outlived its group would be read as a \linespread the
	// document never asked for.
	saveBaseBaselineskip = 16
	saveLineskiplimit    = 17
	saveLineskip         = 18
	// \sfcode and \spacefactor: a table and a parameter, both group-scoped like
	// \catcode and \hsize are. See spacefactor.go.
	saveSfcode      = 19
	saveSpaceFactor = 20
	// \columnwidth is its OWN \newdimen in LaTeX (latex.ltx:15020), not another name
	// for the paragraph measure. See setColumnWidth.
	saveColumnWidth = 21
	// \parshape lives at par_shape_loc in TeX's equivalents table (tex.web:4754) and
	// is assigned with eq_define, so a group restores it. See setParShape.
	saveParShape = 22
	// \linewidth is its OWN \newdimen in LaTeX (latex.ltx:11414). See setLineWidth.
	saveLineWidth = 23
	// A NAMED colour (\definecolor, \colorlet) is local to the group that defines
	// it unless \ifglobalcolors is true (xcolor.sty, \XC@definecolor's
	// \ifglobalcolors\global\fi). See setNamedColor. The item keys by name; oldi
	// is the displaced value and oldd is 1 when the name had one.
	saveColorName = 24
)

// setEngineDimen assigns one of the engine's dimension parameters, recording the
// value it displaces so the group that made the assignment undoes it.
//
// TeX restores \hsize, \vsize, \parindent and \baselineskip at the end of a group
// exactly as it restores a register: only \global outlives the group. Assigning
// them straight to the field made every such assignment permanent, so a package
// that narrows the measure inside a box — \hbox to\@tempdima{\textwidth=\@tempdima
// …}, which is how beamer's own headline and footline templates are written —
// left that width in force for the rest of the document. A beamer talk came out
// 78pt wide for exactly this reason: the template ran once with a scratch
// dimension of zero and nothing put the real width back.
func (e *Engine) setEngineDimen(kind int, field *int, v int, global bool) {
	if global {
		e.forgetSaved(kind, 0, "")
	} else if len(e.groups) > 0 {
		e.save = append(e.save, saveItem{kind: kind, oldd: *field})
	}
	*field = v
}

// scaleEngineParam performs \multiply/\divide on such a parameter, reading the
// integer operand after the optional "by".
func (e *Engine) scaleEngineParam(t tok, divide, global bool) bool {
	get, set, ok := e.engineDimenParam(t, global)
	if !ok {
		return false
	}
	e.skipByKeyword()
	v := e.scanInt()
	switch {
	case divide && v != 0:
		set(get() / v)
	case !divide:
		set(get() * v)
	}
	return true
}

func (e *Engine) doMultiply(global bool) {
	if t, ok := e.getXToken(); ok {
		if e.scaleEngineParam(t, false, global) {
			return
		}
		e.back(t)
	}
	if i, ok := e.countIndex(); ok {
		e.skipByKeyword()
		v := e.scanInt()
		e.setCount(i, e.getCount(i)*v, global)
		return
	}
	if i, ok := e.dimenIndex(); ok {
		e.skipByKeyword()
		v := e.scanInt() // \multiply scales a dimen by an integer
		e.setDimen(i, e.getDimen(i)*v, global)
		return
	}
	if i, ok := e.skipIndex(); ok {
		e.skipByKeyword()
		v := e.scanInt()
		e.setSkip(i, scaleGlue(e.getSkip(i), v), global)
	}
}

// addGlue adds two glues, combining like-order stretch/shrink (a higher order
// dominates a lower one, matching TeX's glue arithmetic).
func addGlue(a, b glueSpec) glueSpec {
	r := glueSpec{width: a.width + b.width}
	r.stretch, r.stretchOrder = addInf(a.stretch, a.stretchOrder, b.stretch, b.stretchOrder)
	r.shrink, r.shrinkOrder = addInf(a.shrink, a.shrinkOrder, b.shrink, b.shrinkOrder)
	return r
}

func addInf(av, ao, bv, bo int) (int, int) {
	switch {
	case ao == bo:
		return av + bv, ao
	case ao > bo:
		return av, ao
	default:
		return bv, bo
	}
}

// scaleGlue multiplies a glue's width and (finite and infinite) stretch/shrink by
// an integer.
func scaleGlue(g glueSpec, n int) glueSpec {
	return glueSpec{
		width: g.width * n, stretch: g.stretch * n, shrink: g.shrink * n,
		stretchOrder: g.stretchOrder, shrinkOrder: g.shrinkOrder,
	}
}

// formatGlue renders a glue the way TeX's \the does (print_glue / print_spec):
// the width in pt, then optional "plus"/"minus" components with fil orders.
func formatGlue(g glueSpec) string {
	var b strings.Builder
	b.WriteString(formatPt(g.width)) // width always carries its "pt" unit
	if g.stretch != 0 {
		b.WriteString(" plus " + glueComponent(g.stretch, g.stretchOrder))
	}
	if g.shrink != 0 {
		b.WriteString(" minus " + glueComponent(g.shrink, g.shrinkOrder))
	}
	return b.String()
}

// glueComponent renders one stretch/shrink component: finite in pt, or a fil order.
func glueComponent(v, order int) string {
	if order == 0 {
		return formatPt(v)
	}
	s := strings.TrimSuffix(formatPt(v), "pt")
	return s + "fil" + strings.Repeat("l", order-1)
}

// skipByKeyword consumes an optional "by".
func (e *Engine) skipByKeyword() {
	e.skipOptSpace()
	t, ok := e.getXToken()
	if ok && (t.is('b', catLetter) || t.is('b', catOther)) {
		u, _ := e.getXToken()
		_ = u
		return
	}
	if ok {
		e.back(t)
	}
}

func (e *Engine) doCatcode(global bool) {
	r := e.scanInt()
	e.scanEquals()
	c := e.scanInt()
	e.setCat(rune(r), cat(c), global)
}

// ── expansion primitives ────────────────────────────────────────────────────

func (e *Engine) doExpandafter() {
	t1, ok := e.getNext()
	if !ok {
		return
	}
	t2, ok := e.getNext()
	if !ok {
		e.back(t1)
		return
	}
	e.expandOnce(t2)
	e.back(t1)
}

// expandOnce expands t by one level (macro or expandable primitive), else backs it.
func (e *Engine) expandOnce(t tok) {
	if t.noexp {
		e.back(t)
		return
	}
	m := e.meaningOf(t)
	if m != nil && m.kind == mMacro {
		e.expandMacro(m)
		return
	}
	if m != nil && m.kind == mPrim && isExpandable(m.name) {
		m.prim(e)
		return
	}
	e.back(t)
}

func (e *Engine) doCsname() {
	var name []rune
	for {
		t, ok := e.getXToken()
		if !ok {
			break
		}
		if t.cs_ {
			if m := e.eq[t.cs]; m != nil && m.kind == mPrim && m.name == "endcsname" {
				break
			}
			// non-endcsname cs inside \csname: treat its name's chars? TeX errors;
			// we append its string form.
			name = append(name, []rune(t.cs)...)
			continue
		}
		name = append(name, t.ch)
	}
	s := string(name)
	if e.eq[s] == nil {
		// A name \csname brings into existence means \relax, and that definition
		// is LOCAL like any other: a package asks whether a control sequence
		// exists by expanding \csname inside a group it then closes
		// (\begingroup…\endgroup around \ifx\csname directlua\endcsname\relax),
		// so that the question leaves no trace. Defining it globally would make
		// every such test answer "yes" from then on — and pgf would take its
		// LuaTeX branch on an engine that has no Lua.
		e.define(s, &meaning{kind: mPrim, name: "relax", prim: func(e *Engine) {}}, false)
	}
	e.back(csTok(s))
}

// doCheckEnv implements \gotex@checkenv{env}, the probe \begin runs just before it
// hands the name to \csname. \begin{env} expands to \csname env\endcsname, and an
// UNDEFINED env resolves to \relax there — a silent no-op that never reaches the
// undefined-command tally. This reads the same braced name (without expanding it,
// exactly as \csname builds it from #1's literal characters) and, when \env has no
// meaning yet, records it in undefinedEnvs so Diagnostics can surface the gap. It
// produces no tokens: the following \csname env\endcsname behaves exactly as before,
// so every DEFINED environment (equation, itemize, figure, \newenvironment's, …) is
// untouched. Runs in the gullet (it is in expandableSet), like \csname itself.
func (e *Engine) doCheckEnv() {
	name := e.readBraceName()
	if name == "" {
		return // no braced argument, or an empty one: nothing meaningful to probe
	}
	e.beginGroupKind(semiSimpleGroup) // \begin{env} … \end{env} is a group
	// \begin's \begingroup\@endpefalse (ltmiscen.dtx): an environment opened
	// while an outer \@endpetrue stands must not inherit it, or its own \end
	// would run \@doendpe a second time. Done here, as a local \let, because a
	// \let written into \begin's expansion would print where \begin is only
	// expanded.
	e.assignLetMeaning("if@endpe", csTok("iffalse"), false)
	e.setCurrentEnv(name)
	if e.envUndefined(name) {
		if e.undefinedEnvs == nil {
			e.undefinedEnvs = map[string]int{}
		}
		e.undefinedEnvs[name]++
		e.undefinedEnvAsCode(name)
	}
}

// pendingHoldsEnd reports whether the pending token lists already carry the
// environment's own \end — which says the body was CAPTURED rather than still
// being in the file.
//
// undefinedEnvAsCode may only read ahead in the file. Inside a captured body (a
// minipage, a float, a beamer column) the character cursor is already past it and
// reading there would copy the document that follows — the mistake #214 fixed. The
// tell is where the \end lives: a captured body carries its own \end in the pending
// token lists, while an ordinary \begin leaves only the tail of its own expansion.
//
// The walk shares pendingScanBudget with pendingHoldsEndOf; once spent the answer
// is true, so nothing is read ahead in the file.
func (e *Engine) pendingHoldsEnd() bool {
	return e.scanPending(func(t tok, _ []tok) bool {
		if t.cs_ && t.cs == "end" {
			return true
		}
		return false
	})
}

// undefinedEnvAsCode rescues the body of an undefined environment that is plainly
// CODE, by setting it verbatim instead of executing it as prose.
//
// An undefined environment's body is typeset with the ordinary category codes,
// which is right for a prose wrapper and ruinous for a code block: a lone $ in
// "path = \"$write_dir/x\"" opens math mode, and the scan then runs past the
// environment's own \end and eats the rest of the DOCUMENT looking for the closing
// $. Measured on one arXiv paper (jlcode, a Julia listings environment the paper
// does not ship): the conclusions, the acknowledgements, the appendix bodies and
// all 71 bibliography entries vanished — half the paper, 15 pages instead of 27.
//
// The test is the imbalance itself: prose does not carry an odd number of math
// shifts, code does. When the body between here and \end{name} has one, it is read
// raw and set as a verbatim block, and the \end is consumed with it. Everything
// else keeps the behaviour it had.
func (e *Engine) undefinedEnvAsCode(name string) {
	if e.pendingHoldsEnd() {
		return
	}
	end := `\end{` + name + `}`
	rest := string(e.base[e.bpos:])
	i := strings.Index(rest, end)
	if i < 0 || strings.Count(rest[:i], "$")%2 == 0 {
		return
	}
	content, line := e.readRawEnvBody(end) // consumes the body AND its \end
	e.renderVerbatimBlock(content, line, lstOptions{})
}

// setCurrentEnv records the environment being opened in \@currenvir, as LaTeX's own
// \begin does. A package reads it to tell which SYNTAX it was invoked with: beamer's
// \frame serves both \begin{frame}…\end{frame} and the command form \frame{…}, and
// picks between them with \ifx\@currenvir\beamer@frametext. Left undefined, that test
// always failed and every \begin{frame} took the command path — which then looked for
// a braced group that was not there and swallowed the frame's body.
//
// It is set HERE, from \begin's Go-side probe, rather than with a \def in \begin's
// body, because the engine's \begin is fully EXPANDABLE and must stay so: a \def in
// its expansion would print as literal text wherever \begin is only expanded.
//
// The body is built with the CURRENT catcodes so \ifx compares equal to the class's
// own \def\beamer@frametext{frame}, whose letters are category 11.
func (e *Engine) setCurrentEnv(name string) {
	body := make([]tok, 0, len(name))
	for _, r := range name {
		// e.catOf, not e.catcode[r]: the catcode table is 256 wide and an environment
		// NAME can carry any rune, so indexing it directly PANICS. \begin{毕} — one
		// Chinese character, which an author writes in their own name — crashed the
		// engine on an index of 27605. catOf gives a rune past 255 catOther, as the
		// tokenizer already does for every other character it reads.
		body = append(body, chTok(r, e.catOf(r)))
	}
	e.define("@currenvir", &meaning{kind: mMacro, body: body}, false)
}

// doEndEnv implements \gotex@endenv{env}, the probe \end runs after \end<env>: it
// closes the group \begin opened (ltmiscen.dtx ends \end with \endgroup). Like
// \gotex@checkenv it produces no tokens and runs in the gullet, so \end stays
// expandable.
func (e *Engine) doEndEnv() {
	if e.readBraceName() == "" {
		return
	}
	e.endEnvGroup()
}

// endEnvGroup closes the group \begin{env} opened, for an environment the engine
// implements in Go and which therefore swallows its own \end{env} instead of letting
// \end run (see ltmiscen.dtx: \begin ends with \begingroup, \end with \endgroup).
// Without it such an environment leaves a group open for the rest of the document.
//
// It closes whatever the innermost group is, as \endgroup does — including, through
// closeSemiSimple's "Missing } inserted" recovery, a box. beamer DEPENDS on that: its
// frame is \global\setbox\beamer@framebox=\vbox\bgroup …, and the \end that ends the
// frame meets that box. Guarding this to refuse a box, or to close only the group its
// own \begin opened, costs 140 pages over 200 talks — both were measured.
func (e *Engine) endEnvGroup() { e.closeSemiSimple() }

// envUndefined reports whether \name is not a real environment's opening control
// sequence. It is true when \name has no meaning at all AND when it is \relax:
// \csname coerces a missing \env to \relax the FIRST time \begin{env} runs (and
// that definition persists for the rest of the group), so a second \begin{env}
// would otherwise look "defined". A genuine environment's opening cs is always a
// macro or a primitive, never \relax, so counting the \relax case gives the true
// per-occurrence tally without ever flagging a defined environment.
func (e *Engine) envUndefined(name string) bool {
	m := e.eq[name]
	return m == nil || (m.kind == mPrim && m.name == "relax")
}

func (e *Engine) doNoexpand() {
	t, ok := e.getNext()
	if !ok {
		return
	}
	t.noexp = true
	e.back(t)
}

func (e *Engine) doString() {
	t, ok := e.getNext()
	if !ok {
		return
	}
	if t.cs_ {
		e.pushString(e.escapeStr() + t.cs)
	} else {
		e.pushString(string(t.ch))
	}
}

// escapeStr is what TeX puts in front of a control-sequence NAME when it prints
// one — \string, \meaning, \message of a \the, an error report. It is the
// character \escapechar, NOT a hardwired backslash, and NOTHING AT ALL when
// \escapechar is outside 0..255 (TeX §63).
//
// The engine printed a backslash always, which is wrong wherever code sets
// \escapechar to build a string it will later COMPARE. beamer does exactly that:
//
//	\begingroup \escapechar=-1 \xdef\beamer@stopmode{\string\\mode} \endgroup
//
// It wants the six characters "\mode" to recognise that line when it reads the
// document verbatim; it got "\\mode" instead, so \beamer@processline — the reader
// that skips material outside the current mode — never recognised its stop line
// and LOOPED, eating the rest of the file and the whole document after it. That is
// why a real beamer talk rendered zero pages while the emulation rendered three.
func (e *Engine) escapeStr() string {
	c := e.escapechar()
	if c < 0 || c > 255 {
		return ""
	}
	return string(rune(c))
}

func (e *Engine) doThe() {
	t, ok := e.getXToken()
	if !ok {
		return
	}
	if t.cs_ {
		if m := e.eq[t.cs]; m != nil {
			switch {
			case m.kind == mPrim && isGroupQuery(m.name):
				v, _ := e.groupQuery(m.name)
				e.pushString(strconv.Itoa(v))
				return
			case m.kind == mPrim && m.name == "numexpr":
				e.pushString(strconv.Itoa(e.scanExpr(false)))
				return
			case m.kind == mPrim && m.name == "dimexpr":
				e.pushString(formatPt(e.scanExpr(true)))
				return
			case m.kind == mPrim && m.name == "lccode":
				e.pushString(strconv.Itoa(int(e.caseOf(rune(e.scanInt()), false))))
				return
			case m.kind == mPrim && m.name == "uccode":
				e.pushString(strconv.Itoa(int(e.caseOf(rune(e.scanInt()), true))))
				return
			case m.kind == mPrim && m.name == "catcode":
				// \the\catcode`\@ — a file that changes a character's category
				// saves the old value this way and restores it when it is done, so
				// reading a catcode matters as much as setting one.
				e.pushString(strconv.Itoa(e.catValue(e.scanInt())))
				return
			case m.kind == mPrim && m.name == "sfcode":
				// \ifnum\sfcode`\.=\@m is how LaTeX asks whether \frenchspacing is
				// in force (latex.ltx:6703), so this table is read as much as set.
				e.pushString(strconv.Itoa(e.sfcodeOf(rune(e.scanInt()))))
				return
			case m.kind == mPrim && m.name == "spacefactor":
				e.pushString(strconv.Itoa(e.spaceFactor))
				return
			case m.kind == mPrim && m.name == "lastpenalty":
				e.pushString(strconv.Itoa(e.lastPenalty()))
				return
			// \the\fontcharic\font`f inside \typeout, \edef or \write: executed, the
			// primitive pushes its value, but \the in an expansion-only context never
			// executes it, and the tokens went through unexpanded.
			case m.kind == mPrim && isFontCharDim(m.name):
				e.pushString(formatPt(e.fontCharDim(m.name)))
				return
			// ⛔ \the OF A FONT'S OWN QUANTITIES. Both were assignable and
			// neither was readable, so `\the\fontdimen2\font` produced the
			// literal tokens where tectonic answers 3.33pt (#762). tex.web
			// reaches \fontdimen through scan_something_internal §413 -> §425,
			// which is §578's scan_int-then-scan_font_ident; \hyphenchar is the
			// same shape with no number.
			case m.kind == mPrim && m.name == "fontdimen":
				e.pushString(e.doTheFontDimen())
				return
			case m.kind == mPrim && m.name == "hyphenchar":
				e.pushString(e.doTheHyphenChar())
				return
			case m.kind == mPrim && m.name == "count":
				e.pushString(strconv.Itoa(e.getCount(e.scanInt())))
				return
			case m.kind == mCountRef:
				e.pushString(strconv.Itoa(e.getCount(m.code)))
				return
			case m.kind == mPrim && m.name == "dimen":
				e.pushString(formatPt(e.getDimen(e.scanInt())))
				return
			case m.kind == mDimenRef:
				e.pushString(formatPt(e.getDimen(m.code)))
				return
			case m.kind == mPrim && m.name == "skip":
				e.pushString(formatGlue(e.getSkip(e.scanInt())))
				return
			case m.kind == mPrim && m.name == "wd":
				e.pushString(formatPt(e.boxDim('w')))
				return
			case m.kind == mPrim && m.name == "ht":
				e.pushString(formatPt(e.boxDim('h')))
				return
			case m.kind == mPrim && m.name == "dp":
				e.pushString(formatPt(e.boxDim('d')))
				return
			case m.kind == mPrim && m.name == "hsize":
				e.pushString(formatPt(e.hsize))
				return
			case m.kind == mPrim && m.name == "textwidth":
				e.pushString(formatPt(e.fullWidth()))
				return
			case m.kind == mPrim && m.name == "columnwidth":
				e.pushString(formatPt(e.columnWidthValue()))
				return
			case m.kind == mPrim && m.name == "linewidth":
				e.pushString(formatPt(e.lineWidthValue()))
				return
			case m.kind == mPrim && m.name == "vsize":
				e.pushString(formatPt(e.vsize))
				return
			case m.kind == mPrim && m.name == "parindent":
				e.pushString(formatPt(e.parindent))
				return
			case m.kind == mPrim && m.name == "baselineskip":
				e.pushString(formatPt(e.baselineskip))
				return
			case m.kind == mPrim && m.name == "leftskip":
				e.pushString(formatGlue(e.leftskip))
				return
			case m.kind == mPrim && m.name == "rightskip":
				e.pushString(formatGlue(e.rightskip))
				return
			case m.kind == mPrim && m.name == "lastskip":
				e.pushString(formatGlue(e.lastSkip()))
				return
			case m.kind == mSkipRef:
				e.pushString(formatGlue(e.getSkip(m.code)))
				return
			case m.kind == mToksRef:
				e.push(e.theToks(e.toksValue(m.code)))
				return
			case m.kind == mPrim && m.name == "toks":
				e.push(e.theToks(e.toksValue(e.scanInt())))
				return
			case m.kind == mCharDef:
				e.pushString(strconv.Itoa(m.code))
				return
			}
			// Fallback for the engine's dimension parameters, AFTER every explicit
			// case above, so none of them changes behaviour.
			//
			// This switch and engineDimenParam are two lists of the same parameters,
			// and they drift: \prevdepth was registered as a primitive and given an
			// engineDimenParam case, and \the\prevdepth still printed NOTHING —
			// doThe fell off the end of the switch and emitted nothing at all, which
			// reads as "the value is 0" rather than as a missing case. Reaching for
			// engineDimenParam here means one registration is enough for the next one.
			if get, _, isParam := e.engineDimenParam(t, false); isParam {
				e.pushString(formatPt(get()))
				return
			}
		}
	}
	e.back(t)
}

// ── conditionals ────────────────────────────────────────────────────────────

// scanCond runs a conditional's operand scan with the "insert \relax" rule armed:
// while it is running, an \else/\fi that belongs to THIS conditional (rather than
// to one opened inside the scan) ends the scan instead of expanding. See
// insertRelax.
//
// It also records how many conditionals the scan LEFT OPEN. Expanding an operand
// can run a conditional of its own — \if u\pos where \pos is itself
// \if 3\num u\else l\fi, which is how pgfplots asks which side an axis label
// goes on — and that inner one's \fi is still in the input when this conditional
// comes to skip its own false branch. Mistaking it for one's own ends the skip at
// the wrong place: the outer conditional then executes the text that follows,
// which is the true branch it had just decided against.
func (e *Engine) scanCond(f func() bool) bool {
	mark := e.condOpen
	e.condMarks = append(e.condMarks, mark)
	defer func() { e.condMarks = e.condMarks[:len(e.condMarks)-1] }()
	r := f()
	// A scan can also CLOSE a conditional that was already open, by expanding
	// a \fi that belongs to it; nothing is pending then, and max keeps the count
	// from going negative without a branch no input can reach.
	e.condPending = max(0, e.condOpen-mark)
	return r
}

func (e *Engine) doIf(cond bool) {
	// Conditionals the operand scan left open: their \fi's come before this
	// one's, and the skip below has to let them past. Read once and cleared, so
	// a conditional that scans no operand (\iftrue) is unaffected.
	pending := e.condPending
	e.condPending = 0
	// \unless (e-TeX) reverses the sense of the conditional it prefixes.
	if e.negateNextIf > 0 {
		e.negateNextIf--
		cond = !cond
	}
	if cond {
		e.condOpen++ // its \else or \fi is still to come
		return       // execute the true branch; \else/\fi handle the rest
	}
	if e.skipToElseOrFiPast(pending) == "else" {
		e.condOpen++ // the \fi that closes the else branch is still to come
		return       // execute the else branch
	}
}

// skipToElseOrFiPast skips a false branch, letting the \else/\fi of `pending`
// conditionals opened by the operand scan go by first.
func (e *Engine) skipToElseOrFiPast(pending int) string {
	depth := 0
	for {
		t, ok := e.getNext()
		if !ok {
			return "fi"
		}
		if t.cs_ && t.cs == sentinel.cs {
			// The end of an isolated expansion (expandList). A conditional opened
			// inside it cannot be closed by material OUTSIDE it: TeX would read on to
			// the end of the file, but here that file is the caller's own pending
			// input, and skipping into it consumes the document. Put the sentinel
			// back so the expansion ends where it was told to.
			e.back(t)
			return "fi"
		}
		if !t.cs_ {
			continue
		}
		m := e.eq[t.cs]
		if m == nil || m.kind != mPrim {
			continue
		}
		switch {
		case isIfPrim(m.name):
			depth++
		case m.name == "fi":
			if depth > 0 {
				depth--
				continue
			}
			if pending > 0 {
				pending--
				if e.condOpen > 0 {
					e.condOpen--
				}
				continue
			}
			return "fi"
		case m.name == "else" && depth == 0:
			if pending > 0 {
				continue // it closes an inner conditional's true branch
			}
			return "else"
		}
	}
}

// closeCond records that one conditional's \else/\fi has been reached.
func (e *Engine) closeCond() {
	if e.condOpen > 0 {
		e.condOpen--
	}
}

func (e *Engine) doIfcase() {
	var n int
	e.scanCond(func() bool { n = e.scanInt(); return false })
	for n > 0 {
		r := e.skipToElseOrFiOrOr()
		if r == "fi" {
			return
		}
		if r == "else" {
			e.condOpen++
			return
		}
		n--
	}
	e.condOpen++ // the \or/\else/\fi that ends this case is still to come
}

// insertRelax implements TeX's "insert \relax" rule (tex.web §510). While a
// conditional is still SCANNING its operands, an \else / \fi / \or belongs to
// that conditional and not to the number being read, so TeX puts a \relax in
// front of it — the \relax ends the number scan, and the \else is read again
// afterwards, when the conditional has been evaluated.
//
// The idiom that needs this is the LaTeX kernel's own date comparison,
//
//	\ifnum<a><<b>\expandafter\@secondoftwo\else\expandafter\@firstoftwo\fi
//
// with nothing between the second number and \expandafter. Without the rule the
// number scan expands \expandafter, which expands \else, and the conditional
// unravels: \@ifl@t@r answered NOTHING for two equal dates, and every package
// that asks \IfFormatAtLeastTF took neither branch.
//
// It returns true when it fired, meaning the caller must not act on the token.
func (e *Engine) insertRelax(name string) bool {
	if len(e.condMarks) == 0 || e.condOpen != e.condMarks[len(e.condMarks)-1] {
		return false // no scan in progress, or this \else closes a NESTED conditional
	}
	e.push([]tok{csTok("relax"), csTok(name)})
	return true
}

func (e *Engine) evalIfnum() bool {
	a := e.scanInt()
	e.skipOptSpace()
	rel, ok := e.getXToken()
	b := 0
	if ok {
		b = e.scanInt()
	}
	switch {
	case rel.is('<', catOther):
		return a < b
	case rel.is('>', catOther):
		return a > b
	case rel.is('=', catOther):
		return a == b
	}
	return false
}

func (e *Engine) evalIfx() bool {
	a, ok1 := e.getNext()
	b, ok2 := e.getNext()
	if !ok1 || !ok2 {
		return false
	}
	return e.ifxEqual(a, b)
}

// ifxEqual reports whether two tokens are \ifx-equal: same character+catcode for
// plain characters, or equal meanings for control sequences / active chars.
func (e *Engine) ifxEqual(a, b tok) bool {
	ma, mb := e.ifxMeaning(a), e.ifxMeaning(b)
	if ma == nil || mb == nil {
		// Only an undefined control sequence has no meaning at all, and they all
		// share the same one — "undefined" — so two of them are equal whatever
		// they are called. That is what makes \ifx\foo\undefined the standard way
		// to ask whether \foo exists, an idiom nearly every package is built on.
		return ma == nil && mb == nil
	}
	return meaningEq(ma, mb)
}

// ifxMeaning is what \ifx compares: the meaning of a token. A character token
// carries one too — its category and character — which is the same meaning a
// control sequence \let to that character has. So \ifx\next/ is true when \next
// was \let to a slash, the way every one-token-lookahead scanner tests what it
// peeked at (LaTeX's \@ifnextchar family, pgfkeys' path splitting, …). nil means
// undefined, which only a control sequence can be.
func (e *Engine) ifxMeaning(t tok) *meaning {
	if !t.cs_ {
		return &meaning{kind: mLetChar, ch: t.ch, cat: t.cat}
	}
	return e.meaningOf(t)
}

func (e *Engine) evalIf() bool {
	a, _ := e.getXToken()
	b, _ := e.getXToken()
	ca, _ := e.ifCharOf(a)
	cb, _ := e.ifCharOf(b)
	return ca == cb
}

// ifCharOf resolves the character a token stands for in \if and \ifcat (TeX
// §506). A control sequence \let to a CHARACTER behaves exactly as that
// character — that is the whole point of \futurelet, which \let's a lookahead
// control sequence to the token it peeked at and then asks \ifcat what it was.
// Every OTHER control sequence — a macro, a primitive, a \chardef'd constant, an
// undefined name — is character code 256, category 16, which is why two of them
// always compare equal to each other and never to a real character.
//
// The engine treated every control sequence that way, so \ifcat\next a was false
// for a \next \let to a letter. beamer decides whether a \mode<…> spec is a MODE
// NAME or an overlay range with exactly that test: it always answered "overlay",
// every \mode<presentation> concluded the mode did not apply, and the class
// silently commented out the rest of the document.
//
// The \chardef case is not an oversight: real TeX answers OTHER for
// \ifcat\chardefd a and DIFF for \if\chardefd A. Checked against it.
func (e *Engine) ifCharOf(t tok) (rune, cat) {
	if !t.cs_ {
		return t.ch, t.cat
	}
	if m := e.eq[t.cs]; m != nil && m.kind == mLetChar {
		return m.ch, m.cat
	}
	return 256, 16
}

func meaningEq(a, b *meaning) bool {
	if a.kind != b.kind {
		return false
	}
	switch a.kind {
	case mPrim:
		return a.name == b.name
	case mCharDef:
		return a.code == b.code && a.mathChar == b.mathChar
	case mLetChar:
		return a.ch == b.ch && a.cat == b.cat
	case mMacro:
		// The prefixes are part of the meaning — tex.web keeps them in the macro's
		// own command code (§4209-4212: call / long_call) — so \protected\def\p{P}
		// and \def\q{P} are NOT \ifx-equal, and neither are \long\def\a{A} and
		// \def\b{A}. Measured against real TeX, which answers DIFF to both.
		return a.protected == b.protected && a.long == b.long &&
			sameToks(a.params, b.params) && sameToks(a.body, b.body)
	}
	return true
}

func sameToks(a, b []tok) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !tokEq(a[i], b[i]) {
			return false
		}
	}
	return true
}

// skipToElseOrFi skips balanced tokens to the matching \else or \fi.
func (e *Engine) skipToElseOrFi() string {
	depth := 0
	for {
		t, ok := e.getNext()
		if !ok {
			return "fi"
		}
		if t.cs_ && t.cs == sentinel.cs {
			// The end of an isolated expansion (expandList). A conditional opened
			// inside it cannot be closed by material OUTSIDE it: TeX would read on to
			// the end of the file, but here that file is the caller's own pending
			// input, and skipping into it consumes the document. Put the sentinel
			// back so the expansion ends where it was told to.
			e.back(t)
			return "fi"
		}
		if !t.cs_ {
			continue
		}
		m := e.eq[t.cs]
		if m == nil || m.kind != mPrim {
			continue
		}
		if isIfPrim(m.name) {
			depth++
		} else if m.name == "fi" {
			if depth == 0 {
				return "fi"
			}
			depth--
		} else if m.name == "else" && depth == 0 {
			return "else"
		}
	}
}

func (e *Engine) skipToElseOrFiOrOr() string {
	depth := 0
	for {
		t, ok := e.getNext()
		if !ok {
			return "fi"
		}
		if t.cs_ && t.cs == sentinel.cs {
			// The end of an isolated expansion (expandList). A conditional opened
			// inside it cannot be closed by material OUTSIDE it: TeX would read on to
			// the end of the file, but here that file is the caller's own pending
			// input, and skipping into it consumes the document. Put the sentinel
			// back so the expansion ends where it was told to.
			e.back(t)
			return "fi"
		}
		if !t.cs_ {
			continue
		}
		m := e.eq[t.cs]
		if m == nil || m.kind != mPrim {
			continue
		}
		if isIfPrim(m.name) {
			depth++
		} else if m.name == "fi" {
			if depth == 0 {
				return "fi"
			}
			depth--
		} else if depth == 0 && (m.name == "else" || m.name == "or") {
			return m.name
		}
	}
}

func (e *Engine) skipToFi() {
	depth := 0
	for {
		t, ok := e.getNext()
		if !ok {
			return
		}
		if t.cs_ && t.cs == sentinel.cs {
			// The end of an isolated expansion (expandList). A conditional opened
			// inside it cannot be closed by material OUTSIDE it: TeX would read on to
			// the end of the file, but here that file is the caller's own pending
			// input, and skipping into it consumes the document. Put the sentinel
			// back so the expansion ends where it was told to.
			e.back(t)
			return
		}
		if !t.cs_ {
			continue
		}
		m := e.eq[t.cs]
		if m == nil || m.kind != mPrim {
			continue
		}
		if isIfPrim(m.name) {
			depth++
		} else if m.name == "fi" {
			if depth == 0 {
				return
			}
			depth--
		}
	}
}

// ── \message and helpers ────────────────────────────────────────────────────

func (e *Engine) doMessage() {
	e.skipOptSpace()
	t, ok := e.getXToken()
	if !ok || !(t.cat == catBegin && !t.cs_) {
		return
	}
	raw := e.grabGroup()
	// \message/\typeout typeset a "moving argument": \protect must shield the
	// following control sequence from expansion (LaTeX does \let\protect\string
	// here). Without it, a self-referential warning such as ieeeconf's
	//   \def\@IEEEdestroythesectionargument#1{\typeout{… \protect\section …}}
	// re-expands \section — itself a macro that calls \@IEEEdestroythesectionargument
	// — and loops forever. Shielding it makes \protect\section print literally.
	savedProtect, hadProtect := e.eq["protect"]
	e.eq["protect"] = e.eq["string"]
	b := e.expandList(raw)
	if hadProtect {
		e.eq["protect"] = savedProtect
	} else {
		delete(e.eq, "protect")
	}
	if e.out.Len() > 0 {
		e.out.WriteByte(' ')
	}
	e.out.WriteString(e.toksToString(b))
}

// theToks delivers the value of \the<token variable>. Inside an \edef (or any
// other isolated expansion) those tokens are inserted but NOT expanded again —
// TeX's rule, and the whole reason \the\toks exists as a way to carry a token
// list through an expansion intact. Marking each token unexpandable-once is
// exactly that guarantee. In ordinary execution the tokens are read normally.
func (e *Engine) theToks(ts []tok) []tok {
	if e.expandDepth == 0 {
		return ts
	}
	out := make([]tok, len(ts))
	for i, t := range ts {
		t.noexp = true
		out[i] = t
	}
	return out
}

// sentinel marks the end of an isolated run — \edef's body, \everypar, a
// footnote, a running head. Its name holds a NUL, so no source can write it.
//
// It MEANS \relax (defined in loadPrimitives), and that is not decoration. Every
// TeX scanner that reads a number, a dimension or a keyword looks one token PAST
// what it consumed to learn where it ended, and hands that token back (tex.web
// §325 back_input, read to check this comment rather than recalled); a list that
// ends in a number therefore puts the sentinel back
// as a fresh list, after which the run's own depth guard declines to read it and
// it survives into the document. Measured at 44 occurrences over 8 of the 200
// corpus papers, 14 of them on one, every one backed out by scanInt.
//
// Given a meaning it is \relax where it lands: it terminates a number the way
// \relax does, typesets nothing, and closes nothing. Undefined, it was reported as
// a skipped command \^^@end-expand, and in strict mode it is an error.
//
// A fence on the input stack — "below this depth is not yours" — looks like the
// cleaner answer and is not: it makes the mouth report END OF INPUT to those same
// lookaheads, and a { opened inside the list is then never closed. Measured on
// this corpus: 34 pages to 1, 63939 paths of ink to 106.
var sentinel = tok{cs: "\x00end-expand", cs_: true}

// expandList fully expands a token list in isolation (for \edef / \message),
// stopping at the sentinel rather than by counting input lists.
func (e *Engine) expandList(ts []tok) []tok {
	// The list's own depth on the input stack. An unbalanced conditional inside ts
	// skips forward looking for its \fi and can swallow the sentinel with it; from
	// there the loop would read the CALLER's pending lists — the rest of the
	// document — and consume them into this expansion. Falling below the depth the
	// list was pushed at means exactly that, and stops it. Measured on a paper whose
	// formulas carry class internals: 78% of its glyphs left the page without this.
	base := len(e.lists)
	e.push(append(append([]tok(nil), ts...), sentinel))
	saved := e.noBase
	e.noBase = true
	e.expandDepth++
	var out []tok
	for {
		if len(e.lists) < base+1 {
			break // our own list is gone: stop rather than eat what follows it
		}
		t, ok := e.getXToken()
		if !ok || (t.cs_ && t.cs == sentinel.cs) {
			break
		}
		if e.lookaheadExpands && t.cs_ && !t.noexp {
			// \@ifstar and \@ifnextchar only choose between two branches by the next
			// token: they are expandable in TeX, and the body of a robust command run
			// where \protect does nothing needs them to be (robust.go).
			if m := e.eq[t.cs]; m != nil && m.kind == mPrim && (m.name == "@ifstar" || m.name == "@ifnextchar") {
				m.prim(e)
				continue
			}
		}
		out = append(out, t)
		// Checked INSIDE the loop: after it, the list is already built and the
		// memory already spent — the point of the ceiling is that it is never
		// reached, not that it is reported afterwards.
		if len(out) > maxTokenList {
			e.tripTokenCapacity()
			break
		}
	}
	e.expandDepth--
	e.noBase = saved
	return out
}

func (e *Engine) pushString(s string) {
	ts := make([]tok, 0, len(s))
	for _, r := range s {
		c := catOther
		if r == ' ' {
			c = catSpace
		}
		ts = append(ts, chTok(r, c))
	}
	e.push(ts)
}

func roman(n int) string {
	if n <= 0 {
		return ""
	}
	vals := []int{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
	syms := []string{"m", "cm", "d", "cd", "c", "xc", "l", "xl", "x", "ix", "v", "iv", "i"}
	var b []byte
	for i, v := range vals {
		for n >= v {
			b = append(b, syms[i]...)
			n -= v
		}
	}
	return string(b)
}

// ── further mouth primitives (chaining toward parity) ───────────────────────

func (e *Engine) loadMore() {
	e.prim("lccode", func(e *Engine) { e.doCharCode(e.lccode) })
	e.prim("uccode", func(e *Engine) { e.doCharCode(e.uccode) })
	e.prim("uppercase", func(e *Engine) { e.doCase(true) })
	e.prim("lowercase", func(e *Engine) { e.doCase(false) })
	e.prim("ifcat", func(e *Engine) { e.doIf(e.scanCond(e.evalIfcat)) })
	e.prim("meaning", func(e *Engine) { e.doMeaning() })
	expandableSet["meaning"] = true
	// \empty and \space are ordinary macros, defined as in plain TeX.
	e.eq["empty"] = &meaning{kind: mMacro}
	e.eq["space"] = &meaning{kind: mMacro, body: []tok{chTok(' ', catSpace)}}
	// The active ~ is TeX's interword tie: an UNBREAKABLE interword space, and one
	// of the most common tokens in real documents ("Section~\ref", "Figure~2",
	// "et~al.", "Theorem~1"). Plain TeX defines it \def~{\penalty\@M\ } — an
	// infinite (\@M = 10000) break penalty followed by a control space, i.e. an
	// interword glue that no line break may fall on. LaTeX \let~=\nobreakspace to
	// the same effect. Its meaning lives in the active-char slot that meaningOf
	// already consults, so getXToken expands it like any macro; a document may
	// still redefine ~ (scanCSName now names it). Without this the active ~ had no
	// meaning at all: it resolved to nothing and was dropped by the main-loop
	// dispatch, so "Section~1" typeset as "Section1" with the words jammed.
	// LaTeX declares \nobreakspace robust (\DeclareRobustCommand), so ~ is a
	// PROTECTED macro: it acts in the stomach but does NOT expand inside \message /
	// \edef / \write, where an unexpanded active ~ prints as the character "~"
	// (what real TeX shows for \message{~}). Without the flag the tie would expand
	// its \penalty… body into every moving argument that contains a ~.
	e.eq[activeName('~')] = &meaning{kind: mMacro, protected: true, body: []tok{
		csTok("penalty"),
		chTok('1', catOther), chTok('0', catOther), chTok('0', catOther),
		chTok('0', catOther), chTok('0', catOther),
		csTok(" "), // control space: the interword glue
	}}
	// In an \hbox, \par does nothing at all (tex.web:21178-21185; see buildBoxList).
	e.prim("par", func(e *Engine) { e.doPar() })
	e.prim("halign", func(e *Engine) { e.doHalign() })
	e.prim("patterns", func(e *Engine) { e.doPatterns() })
	e.prim("hyphenation", func(e *Engine) { e.doHyphenation() })
	e.prim("documentclass", func(e *Engine) { e.doDocumentClass() })
	e.prim("usepackage", func(e *Engine) { e.doUsepackageLoad() })
	e.prim("LoadClass", func(e *Engine) { e.doLoadClass(false) })
	e.prim("LoadClassWithOptions", func(e *Engine) { e.doLoadClass(true) })
	e.prim("RequirePackageWithOptions", func(e *Engine) { e.doUsepackageLoad() })
	// LaTeX2e option processing (see packages.go), driving real .cls/.sty loading.
	e.prim("DeclareOption", func(e *Engine) { e.doDeclareOption() })
	e.prim("ProcessOptions", func(e *Engine) { e.doProcessOptions() })
	// \@options is the LaTeX 2.09 spelling, and base/ltclass.dtx keeps it as exactly
	// that: "\@options is a synonym for \ProcessOptions* for upward compatibility
	// with LaTeX 2.09 style files", \def\@options{\ProcessOptions*}. A class written
	// to it processes its options ONLY through this name — aas.cls:6961 is its sole
	// option processing — so skipping it means no option runs at all (#625).
	//
	// It goes through doProcessOptions, star peek and all. A version that skipped the
	// peek (\@options carries no star of its own) was written and could not be given a
	// witness: no real 2.09 style file writes a literal * after it, so nothing
	// distinguished the two, and the distinction was dropped rather than shipped.
	e.prim("@options", func(e *Engine) { e.doProcessOptions() })
	e.prim("ExecuteOptions", func(e *Engine) { e.doExecuteOptions() })
	e.prim("PassOptionsToPackage", func(e *Engine) { e.doPassOptionsTo() })
	e.prim("PassOptionsToClass", func(e *Engine) { e.doPassOptionsTo() })
	e.prim("IfFileExists", func(e *Engine) { e.doIfFileExists() })
	e.prim("InputIfFileExists", func(e *Engine) { e.doInputIfFileExists() })
	e.prim("@gotex@endload", func(e *Engine) { e.endLoad() })
	// \gotexatletter opens the tail the splicer appends after a loaded file: it
	// makes @ a letter so the hook and the end-of-load marker behind it can be
	// read, and it carries no @ itself so it reads the same whatever catcodes the
	// file left behind. endLoad puts the frame's saved value back. See io.go.
	e.prim("gotexatletter", func(e *Engine) { e.catcode['@'] = catLetter })
	e.prim("gotexendinput", func(e *Engine) { e.endInput() })
	e.prim("@starttoc", func(e *Engine) { e.doStartTOC() }) // a real class's TOC command bridges to the engine's entry table
	// NFSS size-switch commands a class redefines \normalsize/\small/… to call.
	// The engine has no NFSS, but these MUST consume their arguments: a class body
	// like \renewcommand\normalsize{\@setfontsize\normalsize\@xpt\@xiipt …} would
	// otherwise leave \normalsize in the stream and recurse forever. Gobbling the
	// arguments makes the size switch a no-op (size is left unchanged) without loop.
	// The class's BASE point size (10/11/12pt) reaches the glyphs through the font
	// system instead — setPtsize rescales the bound text faces — not through this
	// token. Its THIRD argument is taken, though: a conference style that redefines
	// \normalsize sets the body leading there and nowhere else.
	e.prim("gotex@notefontsize", func(e *Engine) { e.doSetfontsize() })
	e.prim("@setsize", func(e *Engine) {
		e.grabUndelimited()
		e.grabUndelimited()
		e.grabUndelimited()
		e.grabUndelimited()
	})
	e.prim("[", func(e *Engine) { e.doDelimitedMath("]", true) })  // \[ … \] display math
	e.prim("(", func(e *Engine) { e.doDelimitedMath(")", false) }) // \( … \) inline math
	e.prim("]", func(e *Engine) {})                                // consumed by \[
	e.prim(")", func(e *Engine) {})                                // consumed by \(
	e.prim("gotex@checkenv", func(e *Engine) { e.doCheckEnv() })
	e.prim("gotex@endenv", func(e *Engine) { e.doEndEnv() })        // \begin's undefined-environment probe (see doCheckEnv)
	e.prim("@equationbody", func(e *Engine) { e.doEquationBody() }) // \begin{equation} body + number
	e.prim("equation*", func(e *Engine) { e.doEquationStar("equation*") })
	e.prim("endequation*", func(e *Engine) {})
	// \begin{displaymath} is the kernel's unnumbered display — the environment form of
	// \[ … \], identical to equation* minus the amsmath \tag. Without it the whole body
	// is skipped and every \frac/\sum/\left inside dropped as an unknown text command.
	e.prim("displaymath", func(e *Engine) { e.doEquationStar("displaymath") })
	e.prim("enddisplaymath", func(e *Engine) {})
	// amsmath multi-line displays: align/eqnarray/gather/multline and starred forms.
	e.prim("align", func(e *Engine) { e.doAlignEnv("align", true, alignPairs) })
	e.prim("align*", func(e *Engine) { e.doAlignEnv("align*", false, alignPairs) })
	e.prim("eqnarray", func(e *Engine) { e.doAlignEnv("eqnarray", true, eqnarrayCols) })
	e.prim("eqnarray*", func(e *Engine) { e.doAlignEnv("eqnarray*", false, eqnarrayCols) })
	e.prim("gather", func(e *Engine) { e.doAlignEnv("gather", true, nil) })
	e.prim("gather*", func(e *Engine) { e.doAlignEnv("gather*", false, nil) })
	e.prim("multline", func(e *Engine) { e.doMultline("multline", true) })
	e.prim("multline*", func(e *Engine) { e.doMultline("multline*", false) })
	// flalign(*) is amsmath's full-width align: the same &-separated column structure
	// as align, spread to fill \textwidth. We reuse align's column model (the content
	// and numbering are identical); without it the whole display is dropped.
	e.prim("flalign", func(e *Engine) { e.doAlignEnv("flalign", true, alignPairs) })
	e.prim("flalign*", func(e *Engine) { e.doAlignEnv("flalign*", false, alignPairs) })
	// alignat(*) is amsmath's align with the number of column PAIRS stated and no
	// inter-column space (amsmath.sty:1750-1759):
	//
	//	\newenvironment{alignat}{\start@align\z@\st@rredfalse}{\endalign}
	//
	// \start@align reads the {n} itself, and n only decides the spacing between
	// pairs — the content and the numbering are align's. So the count is consumed and
	// align's column model is reused, exactly as flalign does above; without it the
	// whole display was dropped. Three corpus papers, four displays.
	e.prim("alignat", func(e *Engine) {
		e.readBraceName() // the column-pair count: spacing only
		e.doAlignEnv("alignat", true, alignPairs)
	})
	e.prim("alignat*", func(e *Engine) {
		e.readBraceName()
		e.doAlignEnv("alignat*", false, alignPairs)
	})
	for _, n := range []string{"endalign", "endalign*", "endeqnarray", "endeqnarray*",
		"endgather", "endgather*", "endmultline", "endmultline*",
		"endalignat", "endalignat*"} {
		e.prim(n, func(e *Engine) {})
	}
	e.prim("newcommand", func(e *Engine) { e.doNewcommand() })
	e.initFontCharPrims() // \fontcharht and kin, \XeTeXLinkBox (fontchar.go)
	// xargs: \newcommandx puts an optional argument at any position (see xargs.go).
	e.prim("newcommandx", func(e *Engine) { e.doNewcommandx(xpNew) })
	e.prim("renewcommandx", func(e *Engine) { e.doNewcommandx(xpDeclare) })
	e.prim("providecommandx", func(e *Engine) { e.doNewcommandx(xpProvide) })
	e.prim("DeclareRobustCommandx", func(e *Engine) { e.doNewcommandx(xpDeclare) })
	e.prim("renewcommand", func(e *Engine) { e.doRenewcommand() })
	e.prim("providecommand", func(e *Engine) { e.doProvidecommand() })
	e.prim("newenvironment", func(e *Engine) { e.doNewenvironment() })
	e.prim("renewenvironment", func(e *Engine) { e.doNewenvironment() })
	// ⛔ \rule LEAVES VERTICAL MODE FIRST. ltboxes.dtx:1498-1505 is
	//
	//	\def\@rule[#1]#2#3{\leavevmode \hbox{… \vrule\@width…\@height…\@depth…}}
	//
	// and \leavevmode is \unhbox\voidb@x, which tex.web:21105 and 21108 turn into
	// `back_input; new_graf(true)`. The \vrule it wraps is in that same list anyway.
	//
	// Without it, place() contributed the rule straight to the VERTICAL list, so the
	// rule became an item of its own instead of a line's content — and, because
	// nothing was appended through append_to_vlist, \prevdepth was never armed, so
	// whatever box came next lost its interline glue (tex.web:13318-13326). That is
	// go-tex/engine#651: a float whose body is a \rule measured 219.52pt against the
	// reference's 224.05998, short by exactly the 12 − 0 − 6.94 = 5.06pt of
	// \baselineskip the caption should have received.
	e.prim("rule", func(e *Engine) { e.leaveVMode(); e.place(e.doRuleNode()) })
	e.prim("parbox", func(e *Engine) { e.place(e.doParbox()) })
	// \fbox, \framebox and \makebox open with \leavevmode (latex.ltx:14558, 14571, 14453).
	e.prim("fbox", func(e *Engine) { e.leaveVMode(); e.place(e.doFbox()) })
	e.prim("gotex@tightframe", func(e *Engine) { e.place(e.doTightFrame()) })
	e.prim("framebox", func(e *Engine) { e.leaveVMode(); e.place(e.doFramebox()) })
	// Text decorations: a rule under (\underline), through (\sout) or over the text.
	e.prim("underline", func(e *Engine) { e.place(e.makeDeco('u')) })
	e.prim("sout", func(e *Engine) { e.place(e.makeDeco('s')) })
	e.prim("textoverline", func(e *Engine) { e.place(e.makeDeco('o')) })
	// Phantom and smash boxes: reserve or suppress a box's dimensions.
	e.prim("phantom", func(e *Engine) { e.place(e.makePhantom(phantomFull)) })
	e.prim("hphantom", func(e *Engine) { e.place(e.makePhantom(phantomH)) })
	e.prim("vphantom", func(e *Engine) { e.place(e.makePhantom(phantomV)) })
	e.prim("smash", func(e *Engine) { e.place(e.makeSmash()) })
	// Page style and numbering (see pagenum.go): a centred foot number per page.
	// \mark contributes a node; \topmark/\firstmark/\botmark are NOT registered
	// here, because they are not commands that do something — they are values the
	// page builder republishes as macros before each page's head is expanded
	// (see publishMarks in marks.go).
	e.prim("mark", func(e *Engine) { e.doMark() })
	e.prim("pagestyle", func(e *Engine) { e.doPagestyle() })
	e.prim("thispagestyle", func(e *Engine) { e.doThisPagestyle() })
	e.prim("gotex@shipoutpic", func(e *Engine) { e.doShipoutPic() })
	e.prim("gotex@shipoutpicev", func(e *Engine) { e.doShipoutPicEven() })
	e.prim("pagenumbering", func(e *Engine) { e.doPagenumbering() })
	e.prim("today", func(e *Engine) { e.pushString(e.today) })
	// \thepage in running text is best-effort (this single-pass engine cannot know
	// the page in advance); in a header/footer field it reflects the real page
	// (curPageNum set during assembly), and the per-page foot number is always correct.
	e.prim("thepage", func(e *Engine) { e.pushString(formatPageNumber(e.pageOrdinal(), e.pageNumStyle)) })
	e.installPageCounter()
	// fancyhdr running headers/footers (see fancyhdr.go).
	e.prim("lhead", func(e *Engine) { e.setFancyField(fldHL) })
	e.prim("chead", func(e *Engine) { e.setFancyField(fldHC) })
	e.prim("rhead", func(e *Engine) { e.setFancyField(fldHR) })
	e.prim("lfoot", func(e *Engine) { e.setFancyField(fldFL) })
	e.prim("cfoot", func(e *Engine) { e.setFancyField(fldFC) })
	e.prim("rfoot", func(e *Engine) { e.setFancyField(fldFR) })
	e.prim("fancyhead", func(e *Engine) { e.doFancyPos(fldHL) })
	e.prim("fancyfoot", func(e *Engine) { e.doFancyPos(fldFL) })
	e.prim("fancyhf", func(e *Engine) { e.doFancyhf() })
	// setspace line spacing (see setspace.go).
	e.prim("singlespacing", func(e *Engine) { e.setLocalLineStretch(1) })
	e.prim("onehalfspacing", func(e *Engine) { e.setLocalLineStretch(onehalfStretch(e.ptsizeCode())) })
	e.prim("doublespacing", func(e *Engine) { e.setLocalLineStretch(doubleStretch(e.ptsizeCode())) })
	e.prim("gotex@singlespace", func(e *Engine) { e.singleSpaceUnderSetspace() })
	e.prim("setstretch", func(e *Engine) { e.doSetstretch() })
	e.prim("linespread", func(e *Engine) { e.doSetstretch() })
	e.prim("spacing", func(e *Engine) { e.doSpacing() })
	e.prim("endspacing", func(e *Engine) { e.endSpacing() })
	// The named environments (setspace.sty:489-546); the last two close with
	// \restore@spacing, which is \endspacing.
	e.prim("singlespace", func(e *Engine) { e.doSinglespace() })
	e.prim("endsinglespace", func(e *Engine) { e.endSinglespace() })
	e.prim("singlespace*", func(e *Engine) { e.doSinglespaceStar() })
	e.prim("endsinglespace*", func(e *Engine) { e.endSinglespaceStar() })
	e.prim("onehalfspace", func(e *Engine) { e.doStretchSpace(onehalfStretch(e.ptsizeCode())) })
	e.prim("endonehalfspace", func(e *Engine) { e.endSpacing() })
	e.prim("doublespace", func(e *Engine) { e.doStretchSpace(doubleStretch(e.ptsizeCode())) })
	e.prim("enddoublespace", func(e *Engine) { e.endSpacing() })
	// Applied once at \begin{document} (see kernelhelpers.go) to honor a native
	// \renewcommand{\baselinestretch}{f} the way \@setfontsize would.
	e.prim("gotex@applybaselinestretch", func(e *Engine) { e.applyBaselineStretch() })
	e.prim("gotex@setmeasure", func(e *Engine) { e.setMeasureFromTextWidth() }) // latex.ltx:6682
	// graphicx box transformations: scale, mirror, resize and rotate the content,
	// which the SVG/PDF drivers realise with native affine transforms.
	e.prim("scalebox", func(e *Engine) { e.place(e.doScalebox()) })
	e.prim("reflectbox", func(e *Engine) { e.place(e.doReflectbox()) })
	e.prim("resizebox", func(e *Engine) { e.place(e.doResizebox()) })
	e.prim("rotatebox", func(e *Engine) { e.place(e.doRotatebox()) })
	e.prim("color", func(e *Engine) { e.doColor() })
	e.prim("textcolor", func(e *Engine) { e.doTextcolor() })
	e.prim("definecolor", func(e *Engine) { e.doDefineColor() })
	e.prim("colorlet", func(e *Engine) { e.doColorlet() })
	e.prim("pagecolor", func(e *Engine) { e.doPagecolor() })
	e.prim("nopagecolor", func(e *Engine) { e.hasPageColor = false })
	e.prim("normalcolor", func(e *Engine) { e.doNormalcolor() })
	e.prim("colorbox", func(e *Engine) { e.place(e.doColorbox()) })
	e.prim("fcolorbox", func(e *Engine) { e.place(e.doFcolorbox()) })
	e.prim("label", func(e *Engine) { e.doLabel() })
	e.prim("ref", func(e *Engine) { e.doRef() })
	e.prim("pageref", func(e *Engine) { e.doPageref() })
	e.prim("eqref", func(e *Engine) { e.doEqref() })
	e.prim("cite", func(e *Engine) { e.doCite() })
	e.prim("@tocentry", func(e *Engine) { e.doTOCEntry() })
	e.prim("gotex@tocshort", func(e *Engine) { e.doTOCShort() })
	e.prim("gotex@tocshortclear", func(e *Engine) { e.tocShort = nil })
	e.prim("@tocadd", func(e *Engine) { e.doAddContentsLine() })
	e.prim("tableofcontents", func(e *Engine) { e.doTableOfContents() })
	e.prim("listoffigures", func(e *Engine) { e.doListOfFigures() })
	e.prim("listoftables", func(e *Engine) { e.doListOfTables() })
	// index mechanism (see index.go): \makeindex enables collection, \index
	// records an entry (a no-op until \makeindex), \printindex typesets the sorted
	// index; carried through the two-pass beside the TOC entries.
	e.prim("makeindex", func(e *Engine) { e.doMakeIndex() })
	e.prim("index", func(e *Engine) { e.doIndex() })
	e.prim("printindex", func(e *Engine) { e.doPrintIndex() })
	e.prim("@discardopt", func(e *Engine) { e.scanOptBracketToks() }) // eat an optional [placement] (figure/table)
	// \@ifnextbracket{THEN}{ELSE}: a \@ifnextchar[ built without \futurelet (which
	// this kernel lacks). It grabs two brace groups, then peeks — without
	// expanding — at the next non-space token. When that token is a '[', the THEN
	// tokens are pushed back (a delimited macro there can then read the optional
	// [label]); otherwise the ELSE tokens are pushed. The peeked token is always
	// put back, so no input is consumed. The chosen branch is halved for the same
	// reason \@ifnextchar's is (see halveParamHashes): this stands in for a
	// \@ifnextchar whose real definition stores the branch with \def first.
	// \\ — the line break, with its star and its optional length, scanned HERE.
	//
	// ltspace.dtx:407-412, 476-492, 517-522:
	//
	//	\@normalcr    = \@ifstar{\let\reserved@e\vadjust \let\reserved@f\nobreak
	//	                         \@xnewline}{\@xnewline}
	//	\@xnewline    = \@ifnextchar[\@newline{\@gnewline\relax}
	//	\@newline[#1] = \let\reserved@e\vadjust \@gnewline{\@vspace@calcify{#1}}
	//	\@gnewline#1  = \ifvmode \@nolnerr
	//	                \else \unskip \reserved@e{\reserved@f#1}\nobreak \hfil \break \fi
	//
	// ⛔⛔ WHY A PRIMITIVE AND NOT A MACRO. Written as \def\\{\@ifstar…}, the maths
	// layer received `\@ifstar` and both of its branches and refused every formula
	// containing a \\ — a matrix row separator, so every matrix (go-tex/engine#662).
	// Three measurements narrowed it:
	//
	//	\def\\{\gotexUNKNOWN}                     formula renders — \\ written VERBATIM
	//	\def\\{\@ifnextbracket\gotexA\gotexB}     formula renders — verbatim too
	//	\def\\{\@ifstar\gotexA\gotexA}            \@ifstar reaches the layer, refused
	//	\let\\<a Go primitive that calls fail>    formula renders, primitive NOT run
	//
	// The last row is the one that decided this. #662 suspected a primitive would be
	// worse — "if capture expands, a primitive would be executed during capture" — and
	// it is not: the capture writes the control sequence and never consults its
	// meaning. So the scanning belongs in Go, where no macro name can leak into a
	// formula, and \@ifstar is avoided entirely.
	//
	// ⛔ THE VERTICAL MODE CASE CONTRIBUTES NOTHING, not a penalty. The reference calls
	// \@nolnerr there — "There's no line here to end" — and carries on having added
	// nothing. As a bare \penalty-10000 this reached the MAIN vertical list, where
	// −10000 is a FORCED PAGE BREAK: three paragraphs separated by a stray \\ came out
	// on three pages against the reference's one (#661).
	e.prim("gotex@cr", func(e *Engine) {
		star := e.scanOptStar()
		after, haveLen := e.scanOptBracketGlue()
		if !e.inPar {
			return // \@nolnerr: there is no line to end, so nothing is contributed
		}
		// Now \@gnewline itself, in its own order (ltspace.dtx:517-522):
		//
		//	\unskip \reserved@e {\reserved@f#1} \nobreak \hfil \break
		//
		// where \reserved@e is \vadjust and \reserved@f is \nobreak for the STARRED
		// form and empty otherwise (407-412, 485-492). So the adjustment comes FIRST,
		// before the \nobreak and the \hfil — not last.
		//
		// \unskip: the glue before the \\ goes, so the line does not end on a space.
		e.deleteLast(func(n node) bool { _, ok := n.(glueNode); return ok })
		// ⛔⛔ AND THIS IS WHERE \\* FORBIDS ITS PAGE BREAK: the \nobreak goes INSIDE
		// the \vadjust, so it lands in the VERTICAL list after the line, where a
		// penalty of 10000 is a page-break refusal. Outside it would be a line-break
		// refusal — the same number meaning a different thing in a different list.
		//
		// ⛔ This replaces penaltyNode.vskipAfter, which was a stopgap added hours
		// earlier for \\[len] alone, when #665 said \vadjust was unavailable. It is
		// available now, and one mechanism for "vertical material after a line" is
		// better than two: the stopgap could only carry a glue, so it could not have
		// expressed \\*'s \nobreak at all.
		var adj []node
		if star {
			adj = append(adj, penaltyNode{penalty: 10000})
		}
		if haveLen {
			adj = append(adj, glueNode{spec: after})
		}
		if len(adj) > 0 {
			e.place(adjustNode{list: adj})
		}
		e.place(penaltyNode{penalty: 10000}) // \nobreak, so the \hfil cannot be broken at
		e.place(glueNode{spec: glueSpec{stretch: unity, stretchOrder: 1}})
		e.place(penaltyNode{penalty: -10000}) // \break
	})
	e.prim("@ifnextbracket", func(e *Engine) {
		thenToks := e.grabUndelimited()
		elseToks := e.grabUndelimited()
		e.skipOptSpace()
		chosen := elseToks
		if t, ok := e.getNext(); ok {
			if !t.cs_ && t.ch == '[' {
				chosen = thenToks
			}
			e.back(t)
		}
		e.push(halveParamHashes(chosen))
	})
	// halveParamHashes applies TeX's ## → # halving to a token list that is about to
	// be re-inserted as if it had been read as a macro BODY.
	//
	// LaTeX's \@ifnextchar does not insert the branch it picked: it stores it first,
	// ltdefns.dtx —
	//
	//	\long\def\@ifnextchar#1#2#3{\let\reserved@d=#1
	//	  \def\reserved@a{#2}\def\reserved@b{#3}\futurelet\@let@token\@ifnch}
	//
	// and \def\reserved@b{#3} SCANS the branch as a macro body, which halves ## a
	// second time (tex.web §479: a # followed by a # stores one #). Inserting the
	// branch verbatim, as this primitive did, skips that halving.
	//
	// It is not a nicety. keyval is built on it:
	//
	//	\def\define@key#1#2{\@ifnextchar[{\KV@def{#1}{#2}}{\long\@namedef{KV@#1@#2}####1}}
	//
	// The #### is halved once into \define@key's own body (two # tokens) and a second
	// time by \@ifnextchar, leaving the one # that \def then reads as the parameter
	// text #1. Without the second halving the generated macro's parameter text was
	// ##1, so it bound nothing: \setkeys{fam}{k=VAL} produced <<>> instead of <<VAL>>
	// and every key VALUE was lost. Checked against real LaTeX, which gives
	// \long macro:#1-><<#1>> where this engine gave macro:##1-><<#1>>.

	// \@ifnextchar<tok>{THEN}{ELSE}: the general LaTeX look-ahead, now that the
	// engine has real \ifx-based token comparison. The target token is read
	// unexpanded; the next non-space input token is peeked (never consumed) and,
	// when it is \ifx-equal to the target, THEN is chosen, else ELSE. This handles
	// targets that are control sequences — e.g. elsarticle/bmvc2k list scanners
	// use \@ifnextchar\<sentinel> to stop, which the bracket-only fallback could
	// never detect (it always took ELSE and looped forever).
	e.prim("@ifnextchar", func(e *Engine) {
		// The target is an ARGUMENT, not a token: \@ifnextchar#1#2#3 does
		// \let\reserved@d=#1, so LaTeX strips a brace group around it and
		// \@ifnextchar{*}{…}{…} tests for a star exactly as \@ifnextchar*{…}{…}
		// does. Reading it with getNext took the BRACE as the target, after which
		// the two branches were read one token late — both were emitted and the
		// star was typeset.
		//
		// This is not a corner case; it is how xkeyval tests for its own star and
		// plus markers, through xkvutils' \@ifnextcharacter:
		//
		//	\long\def\@ifnextcharacter#1#2#3{%
		//	  \@ifnextchar\bgroup
		//	  {\@ifnextchar{#1}{#2}{#3}}%
		//	  {\@ifncharacter{#1}{#2}{#3}}%
		//	}
		//
		// When the next token IS a brace — \setkeys{fam}{…}, the common case — it
		// takes the first branch, where the target is braced. Every \setkeys then
		// printed "*+" and left two groups open (go-tex/engine#306).
		//
		// A bare control-sequence target (\@ifnextchar\bgroup) and a bare character
		// (\@ifnextchar[) both arrive as a one-token argument, so they are unchanged
		// — which is why this survived: every witness used a bare target.
		tgt := e.grabUndelimited()
		if len(tgt) == 0 {
			return
		}
		target := tgt[0]
		thenToks := e.grabUndelimited()
		elseToks := e.grabUndelimited()
		e.skipOptSpace()
		chosen := elseToks
		if t, tok := e.getNext(); tok {
			if e.ifxEqual(t, target) {
				chosen = thenToks
			}
			e.back(t)
		}
		e.push(halveParamHashes(chosen))
	})
	// \gotex@bodybegins marks the end of the preamble; \document calls it. See
	// skipUndefined, which discards an undefined command's arguments before it.
	e.prim("gotex@bodybegins", func(e *Engine) { e.inBody = true; e.saveGeometryAtBody() })
	// \gotex@shipbands records the head band as the body leaves it; \enddocument
	// calls it. See recordShipBands.
	// It also keeps the body's whole local state for the heads and feet: see
	// recordBodyState.
	e.prim("gotex@shipbands", func(e *Engine) { e.recordShipBands(); e.recordBodyState() })
	e.prim("verbatim", func(e *Engine) { e.doVerbatim() })
	e.prim("endverbatim", func(e *Engine) {}) // consumed literally by doVerbatim; defined for safety
	// Non-renderable picture environments (TikZ / PGF / tikz-cd): the whole body is
	// gobbled as raw source up to the matching \end{…}, so no \draw/\node/\path/
	// \foreach can leak into the text. Reached via \begin{…}=\csname …\endcsname.
	// picture-mode drawing (picture.go). The LaTeX macros resolve \unitlength and
	// hand these plain <number>/<dimen> arguments.
	e.prim("gotex@line", func(e *Engine) { e.doPictureLine(false) })
	e.prim("gotex@vector", func(e *Engine) { e.doPictureLine(true) })
	e.prim("gotex@circle", func(e *Engine) { e.doPictureCircle() })
	e.prim("gotex@shadedisk", func(e *Engine) { e.doShadeDisk() })
	e.prim("gotex@oval", func(e *Engine) { e.doPictureOval() })
	e.prim("gotex@qbezier", func(e *Engine) { e.doQbezier() })
	// pgffor's loop, for the document-level form. Inside a picture the body is
	// gobbled whole, so this only ever runs outside one; see foreach.go for the
	// shape it covers and the paper that measures what it was costing. With
	// GOTEX_PGF=1 the real pgffor \let\foreach to its own, later, and wins.
	e.prim("foreach", func(e *Engine) { e.doForeach() })
	e.prim("tikzpicture", func(e *Engine) { e.doGobbleEnv("tikzpicture") })
	e.prim("endtikzpicture", func(e *Engine) {}) // consumed literally by doGobbleEnv; defined for safety
	e.prim("pgfpicture", func(e *Engine) { e.doPgfPicture() })
	e.prim("endpgfpicture", func(e *Engine) {})
	e.prim("tikzcd", func(e *Engine) { e.doGobbleEnv("tikzcd") })
	e.prim("endtikzcd", func(e *Engine) {})
	// comment package: \begin{comment}…\end{comment} is discarded ENTIRELY (no
	// placeholder — a comment is invisible). \excludecomment{name} makes `name`
	// a silently-gobbled environment too; \includecomment{name} makes its body
	// typeset (begin/end become no-ops so the content just flows). 1616 corpus
	// papers use \begin{comment}; typesetting the body instead of gobbling it
	// leaks stray \item/\\/unbalanced braces and can swallow the whole page.
	e.registerExcludedComment("comment")
	e.prim("IfInteger", func(e *Engine) { e.doIfNumberKind(true) })  // xstring: see xstring.go
	e.prim("IfDecimal", func(e *Engine) { e.doIfNumberKind(false) }) // xstring: idem
	e.prim("excludecomment", func(e *Engine) {
		if n := e.grabEnvNameArg(); n != "" {
			e.registerExcludedComment(n)
		}
	})
	e.prim("includecomment", func(e *Engine) {
		if n := e.grabEnvNameArg(); n != "" {
			e.prim(n, func(e *Engine) {})
			e.prim("end"+n, func(e *Engine) {})
		}
	})
	e.prim("verb", func(e *Engine) { e.doVerb() })
	e.prim("Verb", func(e *Engine) { e.doVerbFancy() })                     // fancyvrb: \Verb[opts]{text} or |text|
	e.prim("urldef", func(e *Engine) { e.doUrldef() })                      // url.sty: define, do not typeset
	e.prim("url", func(e *Engine) { e.doURL() })                            // hyperref: literal, clickable URL
	e.prim("gotexselectlanguage", func(e *Engine) { e.doSelectLanguage() }) // babel french: see babel.go
	e.prim("setmainfont", func(e *Engine) { e.doSetMainFont() })            // fontspec: records a face the engine lacks
	e.prim("gotexnoindentnext", func(e *Engine) { e.noIndentNext = true })
	e.prim("path", func(e *Engine) { e.doPath() })                           // url.sty: literal, NOT a link
	e.prim("printbibliography", func(e *Engine) { e.doPrintBibliography() }) // biblatex
	e.prim("Url", func(e *Engine) { e.doBigURL() })                          // url.sty low-level \Url: typeset + close its \begingroup
	e.prim("href", func(e *Engine) { e.doHref() })                           // hyperref: text clickable to a URL
	e.prim("nolinkurl", func(e *Engine) { e.doNolinkurl() })                 // hyperref: literal URL, no link
	e.prim("hypertarget", func(e *Engine) { e.doHypertarget() })             // hyperref: named in-document destination
	e.prim("hyperlink", func(e *Engine) { e.doHyperlink() })                 // hyperref: same-document link to a target
	e.prim("hypersetup", func(e *Engine) { e.doHypersetup() })               // hyperref: link-styling options (colorlinks, urlcolor, …)
	e.prim("hyperref", func(e *Engine) { e.doHyperref() })                   // hyperref: internal link by \label, or 4-arg form
	e.prim("footnote", func(e *Engine) { e.doFootnote() })
	// The two halves of a footnote, placed separately: \footnotemark leaves the raised
	// number and \footnotetext typesets the note. See footnote.go — \footnotemark was
	// undefined and \footnotetext was a stub that swallowed the note whole.
	e.prim("footnotemark", func(e *Engine) { e.doFootnoteMark() })
	e.prim("footnotetext", func(e *Engine) { e.doFootnoteText() })
	// \gotex@fnqueue{mark}{text} and \gotex@fnmark{mark}: the two halves of a note whose
	// mark a macro already computed — manyfoot's extra footnote classes (latex.go).
	e.prim("gotex@fnqueue", func(e *Engine) { e.doFootnoteQueueMarked() })
	e.prim("gotex@fnmark", func(e *Engine) { e.doFootnoteMarkMarked() })
	e.prim("gotexsupsize", func(e *Engine) { e.doSupSize() }) // \sf@size, see font.go
	e.prim("gotexsize", func(e *Engine) { e.doFontSize() })   // \gotexsize<permille>: scale the base font
	// \gotex@fontsizeat{size}: put the font at the size a class size table
	// (size1x.clo) states for one of \tiny…\Huge, read against its \normalsize.
	e.prim("gotex@fontsizeat", func(e *Engine) { e.doFontSizeAt() })
	// \gotex@classnormalsize{size}: the size the class states for \normalsize.
	e.prim("gotex@classnormalsize", func(e *Engine) { e.doClassNormalsize() })
	e.prim("includegraphics", func(e *Engine) { e.doIncludegraphics() })
	e.prim("includepdf", func(e *Engine) { e.doIncludepdf() })    // pdfpages (includepdf.go)
	e.prim("Collect@Body", func(e *Engine) { e.doCollectBody() }) // environ (collectbody.go)
	e.prim("collect@body", func(e *Engine) { e.doCollectBody() }) // amsmath's older name
	e.prim("graphicspath", func(e *Engine) { e.graphicsPaths = parseGraphicsPath(tokString(e.grabUndelimited())) })
	// BibTeX bibliography (see bibtex.go): \nocite records keys, \citep/\citet are
	// natbib's variants, \bibliographystyle is accepted, and \bibliography reads the
	// .bib file and emits a thebibliography list.
	e.prim("nocite", func(e *Engine) { e.doNociteStructure() })           // record keys (or * = all) for \bibliography
	e.prim("gotex@structuremute", func(e *Engine) { e.structureMuted++ }) // around a contents list
	e.prim("gotex@structureunmute", func(e *Engine) { e.structureMuted-- })
	e.prim("citep", func(e *Engine) { e.doCitep() })                         // natbib: "[n]"
	e.prim("citet", func(e *Engine) { e.doCitet() })                         // natbib: "Author [n]"
	e.prim("citeauthor", func(e *Engine) { e.doCiteauthor() })               // natbib: "Author"
	e.prim("citenum", func(e *Engine) { e.doCitenum() })                     // natbib: "n", unbracketed
	e.prim("bibliographystyle", func(e *Engine) { e.doBibliographyStyle() }) // accepted; only plain modelled
	e.prim("bibliography", func(e *Engine) { e.doBibliography() })           // read .bib, emit thebibliography
	e.prim("gotex@putbib", func(e *Engine) { e.doPutbib() })                 // bibunits: \input the current unit's bu<N>.bbl
	e.prim("tabular", func(e *Engine) { e.doTabular() })
	e.prim("tabular*", func(e *Engine) { e.doTabularStar() })
	e.prim("longtable", func(e *Engine) { e.doLongtable() })
	e.prim("endlongtable", func(e *Engine) {}) // consumed by doLongtable
	// tabularray (tblr.go): the three environments and the commands that restyle them.
	for _, env := range []string{"tblr", "longtblr", "talltblr"} {
		env := env
		e.prim(env, func(e *Engine) { e.doTblr(env) })
		e.prim("end"+env, func(e *Engine) {}) // consumed by doTblr
	}
	e.prim("DefTblrTemplate", func(e *Engine) { e.tblrTemplate(true) })
	e.prim("SetTblrTemplate", func(e *Engine) { e.tblrTemplate(false) })
	for name, groups := range map[string]int{
		"SetTblrInner": 1, "SetTblrOuter": 1,
		"SetTblrStyle": 2, "NewTblrTheme": 2, "SetCell": 1, "SetRow": 1, "SetColumn": 1,
	} {
		groups := groups
		e.prim(name, func(e *Engine) { e.tblrGobble(groups) })
	}
	e.prim("endtabular*", func(e *Engine) {}) // consumed by doTabularStar
	e.prim("endtabular", func(e *Engine) {})  // consumed by doTabular; defined for safety
	e.prim("tabularx", func(e *Engine) { e.doTabularx() })
	e.prim("endtabularx", func(e *Engine) {}) // consumed by doTabularx; defined for safety
	e.prim("minipage", func(e *Engine) { e.doMinipage() })
	e.prim("gotex@wrapput", func(e *Engine) { e.doWrapput() })
	e.prim("endminipage", func(e *Engine) {})                           // consumed by doMinipage; defined for safety
	e.prim("subfigure", func(e *Engine) { e.doSubfigure("subfigure") }) // subcaption/subfig sub-panel
	e.prim("endsubfigure", func(e *Engine) {})                          // consumed by doSubfigure
	e.prim("subtable", func(e *Engine) { e.doSubfigure("subtable") })
	e.prim("endsubtable", func(e *Engine) {})
	// sidecap: SCfigure/SCtable (and the *-spanning forms) are ordinary figure/table
	// floats here — no side caption — with their [relwidth][pos] optionals consumed
	// (see sidecap.go).
	e.prim("SCfigure", func(e *Engine) { e.doSCfloat("figure") })
	e.prim("endSCfigure", func(e *Engine) { e.push([]tok{csTok("endfigure")}) })
	e.prim("SCfigure*", func(e *Engine) { e.doSCfloat("figure") })
	e.prim("endSCfigure*", func(e *Engine) { e.push([]tok{csTok("endfigure")}) })
	e.prim("SCtable", func(e *Engine) { e.doSCfloat("table") })
	e.prim("endSCtable", func(e *Engine) { e.push([]tok{csTok("endtable")}) })
	e.prim("SCtable*", func(e *Engine) { e.doSCfloat("table") })
	e.prim("endSCtable*", func(e *Engine) { e.push([]tok{csTok("endtable")}) })
	e.prim("overpic", func(e *Engine) { e.doOverpic("overpic") })   // graphic with a picture overlay
	e.prim("endoverpic", func(e *Engine) {})                        // consumed by doOverpic
	e.prim("overpic*", func(e *Engine) { e.doOverpic("overpic*") }) // starred: overlays a grid
	e.prim("endoverpic*", func(e *Engine) {})
	e.prim("char", func(e *Engine) { e.startChar(rune(e.scanInt())) }) // typeset a glyph by code
	for _, acc := range []string{"'", "`", "^", "\"", "~", "=", ".", "u", "v", "H", "r", "c", "k", "b", "d"} {
		a := acc
		e.prim(a, func(e *Engine) { e.doAccent(a) }) // accent commands: \'e → é, \c c → ç, …
	}
	// Control space: an explicit interword space, and DELIBERATELY not
	// space-factor adjusted. tex.web §20054 sends hmode+ex_space to
	// append_normal_space, which takes the font's glue as it stands — the space
	// factor is applied by app_space, which this path does not reach. So "e.g.\ x"
	// gets an ordinary space even though the period raised the factor, which is
	// exactly why a document writes it that way.
	e.prim(" ", func(e *Engine) {
		if e.curFont != nil {
			e.placeHGlue(e.spaceGlue())
		}
	})
	// \^^M and \^^I: "control <return> = control <space>", latex.ltx:560-561
	//
	//	\def\^^M{\ } % control <return> = control <space>
	//	\let\^^I\^^M % same for <tab>
	//
	// A line that ENDS with a backslash makes one. It is how a .bbl writes an
	// interword space at a line break — revtex's is full of
	// "{Sullivan}},\ and\⏎  \bibinfo {author}" — and it was the most frequent
	// undefined command in the whole corpus: 577 of them across 25 of 157 papers,
	// every one a space that went missing and two words that came out glued.
	//
	// The scanner sees the file's own terminator, so \<LF> is the same command in a
	// file with unix line endings as \<CR> is in one with DOS endings.
	for _, ch := range []string{"\r", "\n", "\t"} {
		e.eq[ch] = &meaning{kind: mMacro, body: []tok{csTok(" ")}}
	}
	e.prim("cr", func(e *Engine) {})   // recognised structurally by \halign
	e.prim("crcr", func(e *Engine) {}) //  "
	e.prim("font", func(e *Engine) { e.doFont() })
	e.prim("input", func(e *Engine) { e.doInput() })
	e.prim("import", func(e *Engine) { e.doImport(false) })    // import.sty
	e.prim("subimport", func(e *Engine) { e.doImport(true) })  // import.sty, path relative
	e.prim("inputfrom", func(e *Engine) { e.doImport(false) }) // \inputfrom = \import without \clearpage here
	e.prim("subinputfrom", func(e *Engine) { e.doImport(true) })
	e.prim("gotexendimport", func(e *Engine) { e.importPop() })
	e.prim("hsize", func(e *Engine) { e.scanEquals(); e.setEngineDimen(saveHsize, &e.hsize, e.scanDimen(), false) })
	// \textwidth is the width of the whole text block, NOT the column measure \hsize:
	// in two-column mode it spans both columns and the gutter, so a figure sized
	// width=0.48\textwidth fills nearly a column and width=\textwidth spans the page.
	// It reads e.fullWidth() and its assignment routes through setTextWidth (see
	// twocolumn.go), which keeps the old \let\textwidth\hsize behaviour before the
	// two-column measure is split. \linewidth stays \let to \hsize — it IS the current
	// measure, and a minipage sets it from \hsize (latex.ltx:11861).
	e.prim("textwidth", func(e *Engine) { e.scanEquals(); e.setTextWidth(e.scanDimen(), false) })
	// \columnwidth is ONE COLUMN, and its own \newdimen in LaTeX (latex.ltx:15020).
	// \hsize is set from it, never the reverse, so a class that sets \hsize for a
	// block of front matter and then reads \columnwidth must still get the column.
	e.prim("columnwidth", func(e *Engine) { e.scanEquals(); e.setColumnWidth(e.scanDimen(), false) })
	e.prim("linewidth", func(e *Engine) { e.scanEquals(); e.setLineWidth(e.scanDimen(), false) })
	e.prim("vsize", func(e *Engine) { e.scanEquals(); e.setEngineDimen(saveVsize, &e.vsize, e.scanDimen(), false) })
	e.prim("baselineskip", func(e *Engine) {
		e.scanEquals()
		e.setEngineDimen(saveBaselineskip, &e.baselineskip, e.scanGlue().width, false)
	})
	e.prim("leftskip", func(e *Engine) {
		e.scanEquals()
		g := e.scanGlue()
		if len(e.groups) > 0 {
			e.save = append(e.save, saveItem{kind: 6, oldg: e.leftskip})
		}
		e.leftskip = g
	})
	e.prim("rightskip", func(e *Engine) {
		e.scanEquals()
		g := e.scanGlue()
		if len(e.groups) > 0 {
			e.save = append(e.save, saveItem{kind: 7, oldg: e.rightskip})
		}
		e.rightskip = g
	})
	e.prim("parindent", func(e *Engine) { e.scanEquals(); e.setEngineDimen(saveParindent, &e.parindent, e.scanDimen(), false) })
	// \lineskiplimit: the threshold interlineGlue compares the deficiency against,
	// 0pt in plain TeX and LaTeX. It was accepted-and-ignored in texDimenParams and
	// interlineGlue used \lineskip's width in its place, which put the crossover at
	// 1pt instead of 0pt.
	e.prim("lineskiplimit", func(e *Engine) {
		e.scanEquals()
		e.setEngineDimen(saveLineskiplimit, &e.lineskiplimit, e.scanDimen(), false)
	})
	// \lineskip: the glue substituted when the deficiency falls below
	// \lineskiplimit. Both parameters §679 names have to be live for the rule to
	// work; \lineskip was in texGlueParams, accepted and ignored, so \lineskip=5pt
	// left e.lineskip at its 1pt default. Only the WIDTH is kept, as \baselineskip
	// does — carrying the stretch is the deeper half recorded in #441.
	e.prim("lineskip", func(e *Engine) {
		e.scanEquals()
		e.setEngineDimen(saveLineskip, &e.lineskip, e.scanGlue().width, false)
	})
	// \prevdepth is the depth of the last box on the current vertical list, and the
	// value appendToPage measures the next interline glue against. It was a
	// \newdimen register in the substrate with no connection to e.prevDepth, so it
	// read 0pt always and an assignment to it did nothing — see prevdepthParam for
	// the measurements and for why it takes no save-stack entry.
	e.prim("prevdepth", func(e *Engine) { e.scanEquals(); e.prevDepth = e.scanDimen() })
	e.prim("indent", func(e *Engine) {
		if !e.inPar {
			e.beginParagraph(true)
		} else {
			e.parList = append(e.parList, &boxNode{kind: hbox, width: e.parindent})
		}
	})
	e.prim("noindent", func(e *Engine) {
		if !e.inPar {
			e.beginParagraph(false)
		}
	})
	e.prim("newtheorem", func(e *Engine) { e.doNewtheorem() })
	e.prim("declaretheorem", func(e *Engine) { e.doDeclaretheorem() }) // thmtools' key-value front end (see doDeclaretheorem)
	e.prim("newtheorem*", func(e *Engine) { e.doNewtheorem() })        // starred form: same here (number is still generated)
	// The style is kept for \newtheorem (thmOpenTok): "remark" has its own space.
	e.prim("theoremstyle", func(e *Engine) {
		e.define("gotex@thmstyle", &meaning{kind: mMacro, body: stringToToks(e.readBraceName())}, false)
	})
	// LaTeX counter interface. Counters are \count registers aliased \c@<name>;
	// these mutate them (see counters.go). \@Roman is an expandable helper (an
	// uppercase \romannumeral) used by the \Roman formatting macro in latex.go.
	e.prim("newcounter", func(e *Engine) { e.doNewcounter() })
	e.prim("@definecounter", func(e *Engine) { e.doDefineCounter() })
	e.prim("setcounter", func(e *Engine) { e.doSetcounter() })
	e.prim("addtocounter", func(e *Engine) { e.doAddtocounter() })
	e.prim("stepcounter", func(e *Engine) { e.doStepcounter() })
	e.prim("@addtoreset", func(e *Engine) { e.doAddtoreset() })
	e.prim("@stpelt", func(e *Engine) { e.doStpelt() })
	e.prim("refstepcounter", func(e *Engine) { e.doRefstepcounter() })
	e.prim("@Roman", func(e *Engine) { e.pushString(strings.ToUpper(roman(e.scanInt()))) })
	expandableSet["@Roman"] = true
	// LaTeX length interface: \newlength allocates a skip register (a rubber
	// length) and aliases the given cs to it; \setlength/\addtolength assign or
	// advance it (or a \newdimen register / engine parameter); \settoX measure
	// content typeset as an hbox. See lengths.go.
	e.prim("newlength", func(e *Engine) { e.doNewlength() })
	e.prim("setlength", func(e *Engine) { e.doSetlength(false, false) })
	e.prim("addtolength", func(e *Engine) { e.doSetlength(true, false) })
	e.prim("settowidth", func(e *Engine) { e.doSettodim('w', false) })
	e.prim("settoheight", func(e *Engine) { e.doSettodim('h', false) })
	e.prim("settodepth", func(e *Engine) { e.doSettodim('d', false) })
	// Typed cross-references (see typedrefs.go): hyperref \autoref/\nameref and
	// cleveref \cref/\Cref, which print the reference type together with the number.
	e.prim("autoref", func(e *Engine) { e.doAutoref() })
	e.prim("nameref", func(e *Engine) { e.doNameref() })
	e.prim("cref", func(e *Engine) { e.doCref(false) })
	e.prim("Cref", func(e *Engine) { e.doCref(true) })
	e.prim("crefname", func(e *Engine) { e.doCrefname(false) })
	e.prim("Crefname", func(e *Engine) { e.doCrefname(true) })
	// caption package: \captionsetup's name= option (see caption.go).
	e.prim("captionsetup", func(e *Engine) { e.doCaptionsetup() })
	e.prim("crefformat", func(e *Engine) { e.doCrefformat(false) })
	e.prim("Crefformat", func(e *Engine) { e.doCrefformat(true) })
	// \appendix retargets the section family's reference TYPE as well as its
	// numbering; \end{appendices} puts it back (see typedrefs.go, inAppendix).
	e.prim("gotex@appendixreftypes", func(e *Engine) { e.inAppendix = true })
	e.prim("gotex@sectionreftypes", func(e *Engine) { e.inAppendix = false })
	// listings package: code blocks and inline verbatim (see listings.go). Reached
	// via \begin{lstlisting}/\end{lstlisting} (endlstlisting is consumed literally by
	// doLstlisting, defined here for safety) and \lstinline<delim>…<delim>.
	e.prim("lstlisting", func(e *Engine) { e.doLstlisting() })
	e.prim("endlstlisting", func(e *Engine) {})
	// listings' key-value store: both were no-op macros, so a document that set
	// its code size once at the top got body size in every block (listings.go).
	e.prim("lstset", func(e *Engine) { e.doLstset() })
	e.prim("lstdefinestyle", func(e *Engine) { e.doLstdefinestyle() })
	e.prim("lstinline", func(e *Engine) { e.doLstinline() })
	e.prim("lstinputlisting", func(e *Engine) { e.doLstinputlisting() })
	// minted package: Pygments-highlighted code (see minted.go). With no shell-escape
	// / Pygments available the faithful fallback is verbatim, exactly as minted's own
	// draft mode does — the \begin{minted}[opts]{lang} block and the \mintinline /
	// \mint inline forms all reuse the listings verbatim machinery.
	e.prim("minted", func(e *Engine) { e.doMinted() })
	e.prim("endminted", func(e *Engine) {})
	e.prim("mintinline", func(e *Engine) { e.doMintinline() })
	e.prim("mint", func(e *Engine) { e.doMintinline() })
	e.prim("inputminted", func(e *Engine) { e.doInputminted() })
	e.prim("newminted", func(e *Engine) { e.doNewminted() })
	e.prim("newmintinline", func(e *Engine) { e.doNewmintinline("inline") })
	e.prim("newmint", func(e *Engine) { e.doNewmintinline("") })
	// jss.cls (Journal of Statistical Software / Sweave / knitr): Code, CodeInput and
	// CodeOutput are fancyvrb verbatim environments; CodeChunk is a transparent
	// wrapper grouping an input/output pair (see jsscode.go).
	for _, n := range []string{"Code", "CodeInput", "CodeOutput"} {
		name := n
		e.prim(name, func(e *Engine) { e.doNamedVerbatimEnv(name) })
		e.prim("end"+name, func(e *Engine) {}) // consumed literally by readRawEnvBody
	}
	e.prim("CodeChunk", func(e *Engine) {})    // \newenvironment{CodeChunk}{}{}: no-op wrapper
	e.prim("endCodeChunk", func(e *Engine) {}) // body (CodeInput/CodeOutput) flows through
	// geometry package: page size and margins driving \hsize/\vsize and the render
	// margin (see geometry.go). \usepackage[..]{geometry} is intercepted in
	// doUsepackage; \geometry{..} re-applies at any point.
	e.prim("geometry", func(e *Engine) { e.doGeometry() })
	// \newgeometry{opts} re-applies geometry mid-document (the geometry package's
	// bracketing command). Apply it like \geometry — far more faithful than letting
	// it stay undefined, which strict-fails and, lenient, typesets the option list
	// as body text. Both open with \clearpage (geometry.sty:1131, 1142) once the
	// body has begun, and \restoregeometry returns to the layout \begin{document}
	// found (geometry.go, doNewGeometry / doRestoreGeometry). \savegeometry /
	// \loadgeometry gobble their name argument.
	e.prim("newgeometry", func(e *Engine) { e.doNewGeometry() })
	e.prim("gotex@newgeom", func(e *Engine) { e.doGeometry() })
	e.prim("restoregeometry", func(e *Engine) { e.doRestoreGeometry() })
	e.prim("gotex@restoregeom", func(e *Engine) { e.restoreGeometrySnap() })
	e.prim("savegeometry", func(e *Engine) { e.readBraceGroupString() })
	e.prim("loadgeometry", func(e *Engine) { e.readBraceGroupString() })
	// enumitem subset (see enumitem.go): \@enumitemopt{<kind>} reads the optional
	// [key=value] argument of a list environment and reconfigures the current list
	// group; \@enumitemrec records an enumerate's final counter value for [resume].
	e.prim("@enumitemopt", func(e *Engine) { e.doEnumitemOpt() })
	e.prim("@enumitemset", func(e *Engine) { e.doEnumitemSet() })
	e.prim("@enumitemrec", func(e *Engine) { e.recordEnumitemResume() })
	e.loadStomach()
}

// loadStomach registers the box-building primitives. When invoked standalone (in
// the main vertical list, which this milestone does not yet assemble) box/glue/
// kern producers scan and discard their argument to keep the parser in sync; the
// real work happens when they are reached inside \setbox via scanBox/buildBoxList.
func (e *Engine) loadStomach() {
	e.prim("setbox", func(e *Engine) { e.doSetbox(false) })
	// At top level (vertical mode) box/rule/glue producers contribute to the main
	// vertical list; inside \setbox they are reached via scanBox/buildBoxList.
	e.prim("hbox", func(e *Engine) { e.place(e.makeBox(hbox)) })
	e.prim("vbox", func(e *Engine) { e.place(e.makeBox(vbox)) })
	// \vadjust{…}: vertical material written inside a paragraph, which comes out into
	// the enclosing vertical list AFTER the line it was written on.
	//
	// tex.web §21199-21211 (begin_insert_or_adjust) opens it in INTERNAL VERTICAL mode
	// — `mode := -vmode`, `prev_depth := ignore_depth` — and §21213-21231 packages the
	// result and hangs its LIST off an adjust node. buildVBoxList is that internal
	// vertical mode here, which is why \vadjust and \vbox share it.
	//
	// ⛔ FORBIDDEN IN VERTICAL MODE, and that is not a courtesy: §21195 puts
	// `vmode+vadjust` in TeX's `@<Forbidden…@>` list. Material written between two
	// paragraphs needs no adjustment — it is already in the vertical list — and
	// accepting it there would quietly make \vadjust a synonym for "contribute", which
	// is a different command with the same spelling.
	e.prim("vadjust", func(e *Engine) {
		if !e.inPar {
			e.fail("\\vadjust is forbidden in vertical mode (tex.web §21195): " +
				"between paragraphs, write the material directly")
			return
		}
		e.skipOptSpace()
		t, ok := e.getXToken()
		if !ok {
			return
		}
		rt := t
		if c, isChar := e.implicitChar(t); isChar {
			rt = c
		}
		if !(rt.cat == catBegin && !rt.cs_) {
			e.back(t)
			return
		}
		e.beginGroupKind(boxGroup)
		list := e.buildVBoxList()
		e.endGroup()
		e.place(adjustNode{list: list})
	})
	e.prim("vtop", func(e *Engine) { e.place(e.makeVtop()) })
	e.prim("vsplit", func(e *Engine) { e.place(e.doVsplit()) })
	// \parshape: a count then that many (indent, width) pairs, and the paragraph
	// is broken on them. See parshape.go for tex.web:23275-23286 and the three
	// rules those six lines carry.
	e.prim("parshape", func(e *Engine) { e.doParShape() })
	e.prim("box", func(e *Engine) {
		i := e.scanInt()
		e.place(e.getBox(i))
		e.setBox(i, nil) // \box empties the register
	})
	e.prim("copy", func(e *Engine) { e.place(cloneBox(e.getBox(e.scanInt()))) })
	// \lastbox used on its own, rather than as the <box> of \setbox: it REMOVES
	// the last box of the current list and puts it straight back, which is a
	// round trip for the list and the identity for the page — but the shift is
	// zeroed on the way, as tex.web:20990 has it. Its value lives in takeLastBox
	// (lastbox.go); scanBox reaches the same function for \setbox0\lastbox.
	e.prim("lastbox", func(e *Engine) { e.place(e.takeLastBox()) })
	e.prim("kern", func(e *Engine) { e.place(kernNode{width: e.scanDimen()}) })
	e.prim("/", (*Engine).appendItalicCorrection)
	// \lastpenalty is read, never run: an internal integer (see lastPenalty).
	e.prim("lastpenalty", func(e *Engine) {})
	e.prim("vskip", func(e *Engine) { e.contribute(glueNode{spec: e.scanGlue()}) })
	e.prim("hskip", func(e *Engine) { e.placeHGlue(e.scanGlue()) })
	e.prim("hfil", func(e *Engine) { e.placeHGlue(glueSpec{stretch: unity, stretchOrder: 1}) })
	e.prim("hfill", func(e *Engine) { e.placeHGlue(glueSpec{stretch: unity, stretchOrder: 2}) })
	e.prim("hss", func(e *Engine) {
		e.placeHGlue(glueSpec{stretch: unity, stretchOrder: 1, shrink: unity, shrinkOrder: 1})
	})
	// ⛔⛔ THE VERTICAL TRIO WAS EMPTY WHILE THE HORIZONTAL ONE ABOVE WAS RIGHT. The
	// asymmetry is the whole defect: \hfil/\hfill/\hss contributed their glue and
	// \vfil/\vfill/\vss contributed NOTHING, so a page could not be filled from below.
	//
	// tex.web §20557-20559 binds them, and §20600-20601 and §3318-3320 say what to:
	//
	//	primitive("vfil",vskip,fil_code)    fil_glue  == 0pt plus 1fil
	//	primitive("vfill",vskip,fill_code)  fill_glue == 0pt plus 1fill
	//	primitive("vss",vskip,ss_code)      ss_glue   == 0pt plus 1fil minus 1fil
	//
	// with stretch_order fil and fill respectively (§3359-3360). They are \vskip with
	// a fixed glue, which is why they go through contribute like \vskip and not
	// through placeHGlue like their horizontal twins.
	//
	// ⛔ \vfill was not merely empty: format.go also carried
	// `\def\vfill{\vskip0pt plus 1fil\relax}`, shadowing the primitive with ORDER 1
	// where TeX gives order 2. Measured against explicit glues of each order on the
	// default page style, the word pushed down landed at
	//
	//	\vskip 0pt plus 1fil    398.890      \vfill  398.865   <- matched order ONE
	//	\vskip 0pt plus 1fill   658.625
	//
	// so \vfill shared the leftover space evenly with the page style's own \vfil
	// instead of taking all of it. That macro is gone: one implementation, here.
	e.prim("vfil", func(e *Engine) {
		e.contribute(glueNode{spec: glueSpec{stretch: unity, stretchOrder: 1}})
	})
	e.prim("vfill", func(e *Engine) {
		e.contribute(glueNode{spec: glueSpec{stretch: unity, stretchOrder: 2}})
	})
	e.prim("vss", func(e *Engine) {
		e.contribute(glueNode{spec: glueSpec{
			stretch: unity, stretchOrder: 1, shrink: unity, shrinkOrder: 1}})
	})
	// LaTeX spacing commands. \hspace{d}/\hspace*{d} put fixed horizontal glue of
	// width d on the line; \vspace{d}/\vspace*{d} put fixed vertical glue on the
	// page. \hrulefill and \dotfill are fill glue (order 2) rendered as a rule or a
	// row of dots. Each also has a boxNodeFor case so it works inside an \hbox.
	//
	// The star is what makes the space survive a break, and LaTeX gets that with a
	// ZERO-WIDTH RULE in front of the glue (\@hspacer, latex.ltx:6630):
	//
	//	\vrule \@width\z@  \nobreak  \hskip <amount>  \hskip\z@skip
	//
	// A rule is not discardable, so the glue is no longer at a break point. Reading
	// the star and dropping it made \hspace* identical to \hspace: measured against
	// tectonic, a line opening with \hspace*{50pt} was indented 50pt there and not
	// at all here, while the unstarred form is discarded in both.
	// ⛔ The argument is a GLUE, not a dimen. The reference puts it through a SKIP
	// register (ltspace.dtx:1412-1413, and l.1423 for the pre-calc form):
	//
	//	\newskip\sp@ce@skip
	//	\def\@hspace#1{\setlength\sp@ce@skip{#1}\hskip\sp@ce@skip}
	//	\def\@hspace#1{\hskip #1\relax}			% older release
	//
	// readBraceDimen kept the natural width and threw the stretch and the shrink
	// away, which is silent: \hspace{\fill} became a 0pt space instead of an
	// infinite one. Measured on three anchored lines against tectonic, before:
	// \hspace{\fill} left "gauche" and "droite" ADJOINING at x=188.50 where the
	// reference pushes "droite" to the right margin at 477.48 — \hfill on the very
	// next line was right, so the loss was in \hspace's scan and not in the glue.
	// \hspace{1cm plus 2mm} and \hspace{\stretch{2}} lost their rubber the same way.
	//
	// readBraceGlue is what \setlength itself reads with, so this IS the reference's
	// route rather than a parallel one.
	e.prim("hspace", func(e *Engine) {
		star := e.scanOptStar()
		g := e.readBraceGlue()
		if star {
			e.place(ruleNode{heightRun: true, depthRun: true})
			e.place(penaltyNode{penalty: 10000}) // \nobreak
		}
		e.placeHGlue(g)
	})
	// \vspace and \vspace*. The star is the whole difference: the space it asks
	// for must survive a page break, and LaTeX gets that by putting a ZERO-HEIGHT
	// RULE in front of the glue (\@vspacer, latex.ltx:6584):
	//
	//	\hrule \@height\z@  \nobreak  \vskip <amount>
	//
	// A rule is not discardable, so the glue is no longer at the top of the page
	// and the page builder keeps it. Reading the star and dropping it made
	// \vspace* identical to \vspace, and the space vanished wherever it landed at
	// a page top — which is exactly where it is asked for. book.cls opens every
	// chapter with \vspace*{50\p@} (\@makechapterhead), so a chapter head sat
	// 50pt too high and the corpus's 333-page book came out 13 pages short.
	// ⛔ A glue here too, by the same route: both \@vspace and \@vspacer go through
	// \@vspace@calcify (ltspace.dtx:450, 1152-1183), which is the SKIP register again
	//
	//	\def\@vspace@calcify#1{\setlength\sp@ce@skip{#1}\vskip\sp@ce@skip}
	//
	// and \vspace{\fill} / \vspace{\stretch{1}} are how a document pushes the rest
	// of a page down. \vspace{\stretch{1}} did not merely lose its stretch here, it
	// ABORTED: "Extra }, or forgotten \endgroup", because the dimen scan stopped at
	// "0pt" and met "plus" where it wanted the closing brace. An error message that
	// names braces for a defect in a glue scan is why this was probed and not read.
	// ⛔⛔ AND \@vspacer SAVES AND RESTORES \prevdepth AROUND THE RULE. Those are its
	// first and last lines, and dropping them costs 2.58pt every time:
	//
	//	\def\@vspacer#1{\ifvmode
	//	  \dimen@\prevdepth              ← latex.ltx:6586
	//	  \hrule \@height\z@ \nobreak
	//	  \@vspace@calcify{#1}\vskip\z@skip
	//	  \prevdepth\dimen@              ← latex.ltx:6591
	//
	// A rule sets prev_depth := ignore_depth (tex.web:21025), which suppresses the
	// interline glue before the NEXT box — and contribute() does exactly that, which
	// is right. \@vspacer puts the depth back, so the paragraph after the space is
	// still set on the grid: the rule holds the glue on the page without also eating
	// the baseline it would otherwise be measured from.
	//
	// ⛔ BOTH \@vspace AND \@vspacer END WITH \vskip\z@skip (ltspace.dtx), so
	// \lastskip is zero after a \vspace and a following \addvspace — a list's
	// \item or its end — ADDS to the space instead of merging with it.
	//
	// Measured on `Premiere ligne du document.\par \vspace*{50pt} Apres le vspace
	// etoile.\par` in article, the two baselines:
	//
	//	tectonic     134.76 → 196.53   (62.0: 50pt of glue and one \baselineskip)
	//	before       134.74 → 193.93   (59.19: the \baselineskip is missing)
	//
	// The reference's own node list names the node we were not emitting:
	// `\glue(\baselineskip) 4.95` between the \vskip and the \hbox.
	e.prim("vspace", func(e *Engine) {
		star := e.scanOptStar()
		g := e.readBraceGlue()
		if star {
			saved := e.prevDepth
			e.contribute(ruleNode{widthRun: true})
			e.contribute(penaltyNode{penalty: 10000}) // \nobreak
			e.contribute(glueNode{spec: g})
			e.contribute(glueNode{}) // \vskip\z@skip
			e.prevDepth = saved
			return
		}
		e.contribute(glueNode{spec: g})
		e.contribute(glueNode{}) // \vskip\z@skip
	})
	e.prim("hrulefill", func(e *Engine) {
		e.placeHGlueNode(glueNode{spec: fillGlue(), leader: leaderRule})
	})
	e.prim("dotfill", func(e *Engine) {
		e.placeHGlueNode(glueNode{spec: fillGlue(), leader: leaderDots})
	})
	// \@tocdotfill: the contents-list leader, which is NOT \dotfill — LaTeX tiles
	// a wider box there (see tocDotCell). The engine builds its contents lists in
	// Go (toc.go), so this is the one place that emits it.
	e.prim("@tocdotfill", func(e *Engine) {
		e.placeHGlueNode(glueNode{spec: fillGlue(), leader: leaderDots, cell: e.tocDotCell()})
	})
	e.prim("@ifstar", func(e *Engine) { e.doIfstar() })
	e.prim("hrule", func(e *Engine) { e.contribute(e.scanRule(true)) })
	e.prim("vrule", func(e *Engine) { e.place(e.scanRule(false)) })
	// \discretionary{<pre-break>}{<post-break>}{<no-break>} (tex.web §1117): a break
	// OPPORTUNITY. TeX sets the third list when no break is taken there, the first at
	// the end of the line when one is, and the second at the start of the next.
	//
	// It was undefined, so all THREE lists were typeset — tex.web forgets the command
	// and the groups after it are ordinary material. Every corpus use comes from a
	// .bbl or .bst and is \discretionary{}{}{}, the idiom that lets a long DOI break
	// without adding anything, so nothing was visible; what was lost is the break.
	//
	// The post-break list is dropped: discNode has no place to put material that
	// appears at the START of the next line, and no corpus use has one. The pre-break
	// list is kept as TEXT, which is what makes {}{}{} break WITHOUT the hyphen a
	// Liang break carries.
	e.prim("gotex@discretionaryend", func(e *Engine) {}) // see "discretionary"
	e.prim("discretionary", func(e *Engine) {
		pre := e.grabUndelimited()
		e.grabUndelimited() // post-break: see above
		nobreak := e.grabUndelimited()
		var b strings.Builder
		// A pre-break list of \char<number> (what \- is: latex.ltx:1777) names its
		// character by a number that may itself be \hyphenchar\font or a conditional,
		// so it is scanned as a number, not skipped as a control sequence.
		if len(pre) > 0 && pre[0].cs_ && pre[0].cs == "char" {
			// The rest of the list stays in the input after the number: a sentinel
			// marks where the list ends, and what is left before it is the rest of
			// the pre-break text (\discretionary{\char45 x}{}{} is "-x").
			e.push(append(append([]tok(nil), pre[1:]...), csTok("gotex@discretionaryend")))
			b.WriteRune(rune(e.scanInt()))
			pre = nil
			for {
				t, ok := e.getNext()
				if !ok || (t.cs_ && t.cs == "gotex@discretionaryend") {
					break
				}
				if !t.cs_ {
					b.WriteRune(t.ch)
				}
			}
		}
		for _, t := range pre {
			if !t.cs_ {
				b.WriteRune(t.ch)
			}
		}
		d := discNode{penalty: e.hyphenPenalty(), pre: b.String()}
		if e.curFont != nil {
			for _, r := range d.pre {
				w, _, _ := e.curFont.charDimsSP(r)
				d.preWidth += w
			}
		}
		e.place(d)
		if len(nobreak) > 0 {
			e.push(nobreak) // typeset by the ordinary path, not rebuilt here
		}
	})
	e.prim("penalty", func(e *Engine) { e.place(penaltyNode{penalty: e.scanInt()}) })
	// \hyphenchar<font>=<number>. Negative forbids hyphenation in that font
	// outright (tex.web §896), which is how a class or a .fd file stops code
	// being broken across lines. See hyphenchar.go.
	e.prim("hyphenchar", func(e *Engine) { e.doHyphenChar() })
	// \fontname<font> is a CONVERT primitive (tex.web §468-472), not a \the: it
	// expands to the name of the file the face was opened from, with " at
	// <size>pt" when the face is used at other than its design size. It is the
	// command that answers "which optical size did you pick", which is the
	// question #449 and #612 turn on.
	e.prim("fontname", func(e *Engine) { e.pushString(e.doFontName()) })
	// \clearpage's empty \hbox, which is why \prevdepth is 0 at a document
	// body's start in the reference. See clearpagestrut.go — in particular why
	// LaTeX's own \ifdim\pagetotal<\topskip guard is NOT ported literally.
	e.prim("gotex@clearpagestrut", func(e *Engine) { e.doClearpageStrut() })
	// Box shifting: \raise/\lower move an hbox/vbox off the baseline (horizontal
	// mode); \moveleft/\moveright shift a box horizontally (vertical mode). TeX's
	// shift_amount is positive downward, so \raise and \moveleft negate it.
	e.prim("raise", func(e *Engine) { d := e.scanDimen(); e.shiftAndPlace(-d, false) })
	e.prim("lower", func(e *Engine) { d := e.scanDimen(); e.shiftAndPlace(d, false) })
	e.prim("moveleft", func(e *Engine) { d := e.scanDimen(); e.shiftAndPlace(-d, true) })
	e.prim("moveright", func(e *Engine) { d := e.scanDimen(); e.shiftAndPlace(d, true) })
	e.prim("wd", func(e *Engine) { e.boxDimAssign('w') })
	e.prim("ht", func(e *Engine) { e.boxDimAssign('h') })
	e.prim("dp", func(e *Engine) { e.boxDimAssign('d') })
	// multicols: the environment, its \end sentinel, and its two length parameters.
	e.prim("multicols", func(e *Engine) { e.doMulticols() })
	e.registerLandscapePrims()
	e.prim("endmulticols", func(e *Engine) {}) // consumed by doMulticols; defined for safety
	e.prim("columnsep", func(e *Engine) { e.scanEquals(); e.columnsep = e.scanDimen() })
	e.prim("columnseprule", func(e *Engine) { e.scanEquals(); e.columnseprule = e.scanDimen() })
	// \twocolumn[span] / \onecolumn switch the page column mode (twocolumn.go). Under the
	// two-column opt-in they start a fresh region; otherwise they keep the historical
	// no-op (gobble the optional [span] and do nothing), so the default corpus is untouched.
	// ⛔ BOTH OPEN WITH \clearpage IN THE REFERENCE, AND THAT IS NOT A DETAIL OF
	// COLUMNS. latex.ltx:15076-15077 is `\def\onecolumn{\clearpage …}`, and
	// \clearpage contributes an empty \hbox when the page is still empty
	// (15065). article.cls:640 runs \onecolumn at CLASS LOAD, so that box is the
	// reason \prevdepth is 0.0pt rather than -1000pt at a LaTeX document body's
	// start — measured against tectonic, bisected to that line (#699).
	//
	// Here \onecolumn was a complete no-op outside the two-column opt-in, so the
	// box could never arrive however \clearpage was defined. The strut is
	// therefore contributed on BOTH paths and outside the opt-in: it is about
	// \clearpage's behaviour, not about how many columns follow.
	e.prim("twocolumn", func(e *Engine) {
		e.doClearpageStrut()
		if e.twoColLive || twoColumnOptIn() {
			e.startTwoColumn()
			return
		}
		e.scanOptBracketToks()
	})
	e.prim("onecolumn", func(e *Engine) {
		e.doClearpageStrut()
		if e.twoColLive || twoColumnOptIn() {
			e.startOneColumn()
		}
	})
	// \gotex@revtexbodytwocol is the internal hook the revtex emulation's \maketitle
	// runs at its end in reprint / journal (two-column) mode: the frontmatter typeset
	// so far (title, authors, affiliations, abstract) spans both columns and the body
	// flows in two columns BELOW IT, on the SAME page (see twocolumn.go, revtex.go).
	//
	// It used to leave the frontmatter as its own one-column region. Regions are
	// page-aligned — \onecolumn and \twocolumn both \clearpage — so the body then
	// started on page TWO and three quarters of page one stayed blank. Measured on
	// 2203.15077: our page 1 held ink from y=70 to y=141 of 660 where the reference
	// fills it to y=603, and the paper set in 6 pages against 5.
	//
	// revtex's frontmatter is exactly what \twocolumn[...] takes: a full-width block
	// across the top of the region's first page, which paginateTwoColList already
	// places. So it is handed over as the region's SPAN instead of a region of its own.
	e.prim("gotex@revtexbodytwocol", func(e *Engine) {
		if e.revtexReprint {
			e.startRevtexBody()
		}
	})
	// \gotex@dblfloat{figure|table} is the internal hook \begin{figure*}/\begin{table*}
	// runs (via \@dblfloat, classprims.go). Under the two-column opt-in it typesets the
	// float full-width as a spanning band across both columns; otherwise it sets the
	// unstarred one-column float (twocolumn.go, doDblFloat).
	e.prim("gotex@dblfloat", func(e *Engine) { e.doDblFloat(e.readBraceName()) })
	// \gotex@floatbegin{figure|table} is the internal hook the redefined \@float runs under
	// GOTEX_FLOATS (FloatPlacementSubstrate, floatplace.go): it captures the standard float
	// environment's body into a box and contributes a floatNode for real top/bottom/float-
	// page placement. It is registered unconditionally but reached only when the substrate
	// (loaded only under the flag) redefines \@float to call it.
	e.prim("gotex@floatbegin", func(e *Engine) { e.doFloatBegin() })
	// \gotex@floatbarriernode is what placeins' \FloatBarrier becomes once the package is
	// loaded (packages.go): it marks the barrier in the main vertical list for
	// pagesWithFloats, and only there (never inside a \vbox or minipage).
	// Its braced argument carries the package options: "b" = [below] (the bottom list
	// is not consulted), "a" = [above] (the top is not closed afterwards).
	e.prim("gotex@floatbarriernode", func(e *Engine) {
		opts := e.readBraceNameX()
		if floatsEnabled() && e.internalVertical == 0 {
			e.markBarrier(barrierAt{
				below: strings.Contains(opts, "b"),
				above: strings.Contains(opts, "a"),
			})
		}
	})
	// \gotex@suppresstopnode is \suppressfloats[t] as placeins' [section] option runs it
	// after a heading: it closes the top of the current page to new floats.
	e.prim("gotex@suppresstopnode", func(e *Engine) {
		if floatsEnabled() && e.internalVertical == 0 {
			e.markBarrier(barrierAt{topOnly: true})
		}
	})
	e.loadBoxCmds()
}

// shiftAndPlace reads a box, applies a shift amount, and places it: vertical=true
// (\moveleft/\moveright) contributes to the vertical list; vertical=false
// (\raise/\lower) places it inline/vertically per the current mode.
func (e *Engine) shiftAndPlace(shift int, vertical bool) {
	b := e.scanShiftedBox(shift)
	if b == nil {
		return
	}
	if vertical {
		e.contribute(b)
	} else {
		e.place(b)
	}
}

// lastSkip is TeX's \lastskip (tex.web §424): the glue at the END of the list
// being built, or zero when the last item is not glue. TeX looks at the current
// list — the paragraph in horizontal mode, the main vertical list otherwise —
// and NOT inside a box that was already packed.
//
// LaTeX's \@bsphack/\@esphack read it to remember the space before a command
// that writes but typesets nothing (\label, \index), so the space around the
// call survives as exactly one. See go-tex/engine#385.
//
// ⛔ A pageStyleNode IS LOOKED THROUGH. \thispagestyle appends nothing in LaTeX, but
// this engine records it on the list, and \maketitle ends with `\vskip 1.5em` then
// \thispagestyle{plain}: the marker hid the skip, \lastskip read 0, and the next
// \addpenalty/\addvspace of a \section added their skip to it instead of taking the
// larger — 15pt too much under the title block (2204.01369, tectonic 0.17.0).
func (e *Engine) lastSkip() glueSpec {
	list := withoutTrailingMarkers(*e.currentList())
	if len(list) == 0 {
		return glueSpec{}
	}
	if g, ok := list[len(list)-1].(glueNode); ok {
		return g.spec
	}
	return glueSpec{}
}

// lastPenalty is TeX's \lastpenalty (tex.web §424): the penalty at the end of
// the current list, or zero when the last item is not a penalty. The kernel's
// \fix@penalty reads it to lift a penalty off, put \/ under it, and set it back.
func (e *Engine) lastPenalty() int {
	list := withoutTrailingMarkers(*e.currentList())
	if len(list) == 0 {
		return 0
	}
	if p, ok := list[len(list)-1].(penaltyNode); ok {
		return p.penalty
	}
	return 0
}

// withoutTrailingMarkers drops the engine's own page-style markers from the end of
// a list: they are not nodes of the reference's list, so \lastskip and
// \lastpenalty see through them.
func withoutTrailingMarkers(list []node) []node {
	for len(list) > 0 {
		if _, ok := list[len(list)-1].(pageStyleNode); !ok {
			break
		}
		list = list[:len(list)-1]
	}
	return list
}

// currentList is TeX's "current list" (tex.web §212): the list the next node
// would be appended to. It is returned as a POINTER because delete_last removes
// from it, not merely reads it.
func (e *Engine) currentList() *[]node {
	// A box being built has its own list, and it is the current one.
	if n := len(e.boxLists); n > 0 {
		return e.boxLists[n-1]
	}
	if e.inPar {
		return &e.parList
	}
	return &e.mvl
}

// deleteLast is tex.web §1105, the action behind \unskip, \unkern and
// \unpenalty (§1104 remove_item): drop the last node of the current list IF it
// is of the requested kind. want reports that for one node, so the three
// primitives differ only in the predicate they pass.
//
// Two things the SOURCE settles that the prose does not:
//
//   - The type guard is real, not decoration. \unskip met with a kern at the
//     tail removes NOTHING ("if type(tail)=cur_chr"), and tectonic agrees:
//     \hbox{x\kern10pt\unskip y} is 10pt wider than \hbox{xy}, exactly as
//     \hbox{x\kern10pt y} is.
//   - §1104's prose says the operation "is not allowed in vertical mode (except
//     internal vertical mode)", but the CODE refuses only when the contribution
//     list is empty as well ("(mode=vmode)and(tail=head)"), because the reason is
//     that the page builder has already taken the material. Implementing the
//     prose would have been wrong: in a document, \par\vskip40pt\unskip moves
//     the following line up by 39.85pt under tectonic — the \vskip IS removed.
//     What saves the other case is the type guard again, not a mode test: after
//     \par the tail of the vertical list is the paragraph's last LINE, so
//     \par\unskip removes nothing (measured: four identical 11.955pt gaps), and
//     TeX prints no error either (§1106 suppresses it when the page does not end
//     with glue).
//
// tex.web walks the list from the head to find the tail's predecessor, and
// returns without deleting if the tail turns out to belong to a discretionary's
// replace list. Our discNode carries its pre-break text as a string rather than
// as following nodes (see stomach.go), so no node in our lists can be owned by a
// discretionary and that guard has nothing to test here.
func (e *Engine) deleteLast(want func(node) bool) {
	list := e.currentList()
	if n := len(*list); n > 0 && want((*list)[n-1]) {
		*list = (*list)[:n-1]
	}
}

// appendItalicCorrection is \/, tex.web §1113 append_italic_correction: when the
// current list ends in a character, append an explicit kern of that character's
// italic correction, measured in the character's own font. Anything else at the
// tail — glue, a kern, a box, an empty list — gets nothing.
//
// It was \def\/{} in the substrate, "a zero-width adjustment the engine does not
// need": tectonic sets {\itshape f\/} 0.50pt wider than {\itshape f}, and
// \textit/\emph end with one (\check@icr), so every italic word before upright
// text was set short.
func (e *Engine) appendItalicCorrection() {
	list := e.currentList()
	n := len(*list)
	if n == 0 {
		return
	}
	c, ok := (*list)[n-1].(charNode)
	if !ok {
		return
	}
	*list = append(*list, kernNode{width: italCorrOf(c.face, c.ch)})
}

// italCorrOf is r's italic correction in face f, in sp, or 0 for a face that
// cannot say (a test mock, nullFont). One function, so \/ and \fontcharic give
// the same answer. A type assertion and not a fontFace method, as noteKerningFloor
// explains: the mocks would have to answer a question about outlines.
func italCorrOf(f fontFace, r rune) int {
	type italCorrector interface{ italCorrSP(rune) int }
	if ic, ok := f.(italCorrector); ok {
		return ic.italCorrSP(r)
	}
	return 0
}

// place adds material that is legal in both modes: inside a paragraph
// (horizontal mode) it becomes an inline node on the current line; in vertical
// mode it is contributed to the main vertical list. A nil box is dropped.
func (e *Engine) place(n node) {
	if b, ok := n.(*boxNode); ok && b == nil {
		return
	}
	if e.inPar {
		e.parList = append(e.parList, n)
		return
	}
	e.contribute(n)
}

// placeHGlue adds horizontal glue: inside a paragraph it joins the line; in
// vertical mode it starts a paragraph (an \hskip in vertical mode begins one).
func (e *Engine) placeHGlue(g glueSpec) { e.placeHGlueNode(glueNode{spec: g}) }

// placeHGlueNode is placeHGlue for a fully-formed glue node (so a leader flag
// survives), sharing the "an \hskip in vertical mode begins a paragraph" rule.
//
// ⛔ And that paragraph is INDENTED: vmode+hskip is in tex.web:21106's list and the
// list calls new_graf(TRUE). See leaveVMode for the passage.
func (e *Engine) placeHGlueNode(n glueNode) {
	if !e.inPar {
		e.beginParagraph(true)
	}
	e.parList = append(e.parList, n)
}

// scanOptStar consumes an optional '*' after a command (as in \hspace*, \section*)
// and reports whether one was present. A non-star token is backed out unexpanded.
func (e *Engine) scanOptStar() bool {
	e.skipOptSpace()
	if t, ok := e.getNext(); ok {
		if !t.cs_ && t.ch == '*' {
			return true
		}
		e.back(t)
	}
	return false
}

// halveParamHashes applies TeX's ## → # halving to a token list re-inserted as a
// macro body. See the note at \@ifnextchar.
func halveParamHashes(ts []tok) []tok {
	out := make([]tok, 0, len(ts))
	for i := 0; i < len(ts); i++ {
		t := ts[i]
		if !t.cs_ && t.cat == catParam && t.ch == '#' && i+1 < len(ts) {
			if n := ts[i+1]; !n.cs_ && n.cat == catParam && n.ch == '#' {
				out = append(out, tok{ch: '#', cat: catParam})
				i++
				continue
			}
		}
		out = append(out, t)
	}
	return out
}

// doIfstar implements \@ifstar{STAR}{PLAIN}. ltdefns.dtx builds it ON \@ifnextchar —
// \def\@ifstar#1{\@ifnextchar *{\@firstoftwo{#1}}} — so in real LaTeX the branch goes
// through \def\reserved@a{#2} and is halved there. This primitive picks the branch
// itself, so it has to halve for the same reason (see halveParamHashes).
func (e *Engine) doIfstar() {
	yes := e.grabUndelimited()
	no := e.grabUndelimited()
	if e.scanOptStar() {
		e.push(halveParamHashes(yes))
		return
	}
	e.push(halveParamHashes(no))
}

// markBarrier records a \FloatBarrier at the current end of the main vertical list.
// It ends the paragraph, as contribute does, and adds NO node: in LaTeX a barrier with
// nothing to flush leaves nothing on the list, so every reader of e.mvl (the page
// builder, pageOfIndex, \lastskip) must see the list it would see without one.
func (e *Engine) markBarrier(b barrierAt) {
	e.endParagraph()
	if e.buildingFootnote {
		return // a footnote or running head has its own list: e.mvl is not the page's
	}
	b.at = len(e.mvl)
	e.barriers = append(e.barriers, b)
}

// contribute adds top-level vertical material to the main vertical list. A
// vertical command first ends any paragraph in progress; boxes route through
// appendToPage (interline glue), a rule resets \prevdepth, other nodes append.
func (e *Engine) contribute(n node) {
	e.endParagraph()
	switch c := n.(type) {
	case *boxNode:
		if c != nil {
			// Under an active alignment (\centering/\flushleft/\flushright set a fil
			// \leftskip/\rightskip), a contributed box is wrapped to \hsize with those
			// skips so it aligns — this is how a tabular inside center gets centred.
			if e.leftskip.stretchOrder > 0 || e.rightskip.stretchOrder > 0 {
				c = hpackSP([]node{glueNode{spec: e.leftskip}, c, glueNode{spec: e.rightskip}}, packTo, e.hsize)
			}
			e.appendToPage(c)
		}
	case ruleNode:
		e.mvl = append(e.mvl, c)
		e.prevDepth = ignoreDepth
	default:
		e.mvl = append(e.mvl, n)
	}
}

// doCase applies \uppercase/\lowercase to the next {group}: it re-cases letter
// tokens and re-inserts the list for further processing (as TeX does).
func (e *Engine) doCase(up bool) {
	e.skipOptSpace()
	t, ok := e.getXToken()
	if !ok || !(t.cat == catBegin && !t.cs_) {
		return
	}
	g := e.grabGroup()
	for i, x := range g {
		if x.cs_ {
			continue
		}
		g[i].ch = e.caseOf(x.ch, up)
	}
	e.push(g)
}

// caseOf maps a character through the \uccode/\lccode table, falling back to the
// ASCII letter case when the table has no entry (TeX's initial state, where only
// the letters have one). A package sets an entry to make \lowercase substitute
// one character for another — pgfmath builds its parser's catcode block that way
// (\lccode of ~ set to ", then \lowercase{… \let~ …}) — so the table has to be
// real, not just a letter-case rule.
func (e *Engine) caseOf(r rune, up bool) rune {
	table := e.lccode
	if up {
		table = e.uccode
	}
	if v, ok := table[r]; ok {
		if v == 0 {
			return r // 0 means "leave it alone", as in TeX
		}
		return rune(v)
	}
	if up && r >= 'a' && r <= 'z' {
		return r - 32
	}
	if !up && r >= 'A' && r <= 'Z' {
		return r + 32
	}
	return r
}

// doPar is \par: nothing in an \hbox (tex.web:21178-21185), otherwise the paragraph
// ends and the \parskip a display suppressed is forgotten. setspace.sty writes this
// very \par (setspace.sty:521, 526), so \spacing calls it too.
func (e *Engine) doPar() {
	if e.restrictedH {
		return
	}
	e.suppressParskip = false
	e.endParagraph()
}

// doCharCode implements the \lccode/\uccode assignment: a character code, an
// optional =, and the value.
func (e *Engine) doCharCode(table map[rune]int) {
	c := e.scanInt()
	e.scanEquals()
	v := e.scanInt()
	table[rune(c)] = v
}

func (e *Engine) evalIfcat() bool {
	a, _ := e.getXToken()
	b, _ := e.getXToken()
	_, ca := e.ifCharOf(a)
	_, cb := e.ifCharOf(b)
	return ca == cb
}

func (e *Engine) doMeaning() {
	t, ok := e.getNext()
	if !ok {
		return
	}
	e.pushString(e.meaningString(t))
}

func (e *Engine) meaningString(t tok) string {
	m := e.meaningOf(t)
	if m == nil {
		if t.cs_ {
			return "undefined"
		}
		return catName(t.cat) + " " + string(t.ch)
	}
	switch m.kind {
	case mMacro:
		// TeX names the prefix as part of the meaning: \protected macro:->…
		// TeX names the prefixes as part of the meaning, \protected before \long
		// whatever order they were written in (checked against real LaTeX:
		// \long\protected\def and \protected\long\def both print
		// "\protected\long macro:").
		pfx := ""
		if m.protected {
			pfx = e.escapeStr() + "protected"
		}
		if m.long {
			pfx += e.escapeStr() + "long"
		}
		if pfx != "" {
			pfx += " "
		}
		return pfx + "macro:" + e.toksToString(m.params) + "->" + e.toksToString(m.body)
	case mPrim:
		return e.escapeStr() + m.name
	case mCharDef:
		if m.mathChar {
			return e.escapeStr() + "mathchar\"" + itoaHex(m.code)
		}
		return e.escapeStr() + "char\"" + itoaHex(m.code)
	case mCountRef:
		return e.escapeStr() + "count" + strconv.Itoa(m.code)
	case mDimenRef:
		return e.escapeStr() + "dimen" + strconv.Itoa(m.code)
	case mSkipRef:
		return e.escapeStr() + "skip" + strconv.Itoa(m.code)
	case mToksRef:
		return e.escapeStr() + "toks" + strconv.Itoa(m.code)
	case mBoxRef:
		// \newbox allocates with \chardef, so its handle reads as a character
		// constant: \meaning of one is \char"33 under a real TeX, not \box51.
		return e.escapeStr() + "char\"" + itoaHex(m.code)
	case mFont:
		return "select font " + m.name
	case mLetChar:
		return catName(m.cat) + " " + string(m.ch)
	}
	return "undefined"
}

// catName is TeX's print_cmd_chr for a character token (tex.web §298): the words
// it prints in front of the character itself, which \meaning and \show report.
//
// The four it used to know were not a shortcut — the missing ones are LOAD-BEARING.
// pgf's parser module reads a token's category by taking the first two words of its
// \meaning:
//
//	\edef\pgfparser@category@vi{\pgfparser@extractmeaning#}
//
// and compares that against the \meaning of every token it scans. With # reported
// as "the character" instead of "macro parameter character", the comparison equated
// # with every other ordinary character, and svg paths (the only user of that module
// here) parsed as nonsense.
func catName(c cat) string {
	switch c {
	case catBegin:
		return "begin-group character"
	case catEnd:
		return "end-group character"
	case catMath:
		return "math shift character"
	case catAlign:
		return "alignment tab character"
	case catParam:
		return "macro parameter character"
	case catSup:
		return "superscript character"
	case catSub:
		return "subscript character"
	case catLetter:
		return "the letter"
	case catSpace:
		return "blank space"
	default:
		return "the character"
	}
}

func itoaHex(n int) string {
	const d = "0123456789ABCDEF"
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{d[n&15]}, b...)
		n >>= 4
	}
	return string(b)
}
