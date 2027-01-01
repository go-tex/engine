// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// spellToks spells a token list out, a control sequence as \name and a space.
func spellToks(ts []tok) string {
	var b strings.Builder
	for _, t := range ts {
		if t.cs_ {
			b.WriteString("\\" + t.cs + " ")
			continue
		}
		b.WriteRune(t.ch)
	}
	return b.String()
}

// inputLeft reads what is left in the input.
func inputLeft(e *Engine) string {
	var ts []tok
	for {
		t, ok := e.getNext()
		if !ok {
			return spellToks(ts)
		}
		ts = append(ts, t)
	}
}

func param(n rune) tok  { return chTok(n, catParam) }
func letter(r rune) tok { return chTok(r, catLetter) }

// \mathpalette's last parameter is read from what follows the macro that ends with
// the call. The formula's own argument reaches it, and the words after the formula
// stay in the paragraph whether or not the formula can be drawn.
func TestTextAfterAMathpaletteFormulaIsKept(t *testing.T) {
	for _, tc := range []struct {
		name, def string
		drawn     bool
	}{
		{"plain", `\def\acc{\mathpalette\acc@}\def\acc@#1#2{#1#2}`, true},
		{"sbox", `\def\acc{\mathpalette\acc@}\def\acc@#1#2{\sbox\z@{$#1#2$}#2}`, false},
		{"breve", `\def\acc{\mathpalette\acc@}\def\acc@#1#2{\sbox\z@{$#1#2$}` +
			`\mathop{\vbox{\m@th\ialign{##\crcr\hss\kern0.8\wd\z@\hss\crcr\noalign{\nointerlineskip}` +
			`$\hss#1#2\hss$\crcr}}}\limits}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, err := compile([]byte(`\documentclass{article}\makeatletter`+tc.def+`\makeatother
\begin{document}
Before $\acc{d}$ afterwards the sentence goes on.

Next paragraph.
\end{document}`), Options{Lenient: true})
			if err != nil {
				t.Fatal(err)
			}
			got := strings.ReplaceAll(pageText(e), " ", "")
			for _, want := range []string{"Before", "afterwardsthesentencegoeson.", "Nextparagraph."} {
				if !strings.Contains(got, want) {
					t.Errorf("the page has lost %q: %.300q", want, got)
				}
			}
			d := e.Diagnostics()
			if tc.drawn && len(d.MathDropped) != 0 {
				t.Errorf("the formula was dropped: %v", d.MathDropped)
			}
			if n := d.Skipped["scriptscriptstyle"]; n != 0 {
				t.Errorf(`\scriptscriptstyle ran outside the formula %d times`, n)
			}
		})
	}
}

// \IfSubStr reads its arguments through \@ifnextchar, so in a formula they are not
// there yet when the call is expanded. The document used to stop at the first one.
func TestTextAfterIfSubStrInAFormulaIsKept(t *testing.T) {
	e, err := compile([]byte(`\documentclass{article}\usepackage{xstring}
\newcommand{\wl}[1]{\ensuremath{\IfSubStr{#1}{,}{\lambda\lambda}{\lambda}#1}}
\begin{document}
First \wl{3726,3729} doublet, second \wl{1216} emission.

Next paragraph.
\end{document}`), Options{Lenient: true})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.ReplaceAll(pageText(e), " ", "")
	for _, want := range []string{"First", "doublet,second", "emission.", "Nextparagraph."} {
		if !strings.Contains(got, want) {
			t.Errorf("the page has lost %q: %.300q", want, got)
		}
	}
	if strings.Contains(got, "#") {
		t.Errorf("the page prints a parameter of the macro: %.300q", got)
	}
}

// A macro without parameters is pushed as it is stored: its body is not copied.
func TestAPlainMacroIsPushedWithoutACopy(t *testing.T) {
	e, err := NewDocument(Options{Lenient: true})
	if err != nil {
		t.Fatal(err)
	}
	allocs := func(m *meaning, args ...tok) float64 {
		run := func() {
			n := len(e.lists)
			if len(args) > 0 {
				e.push(args)
			}
			e.expandMacro(m)
			e.lists = e.lists[:n]
		}
		run() // the first call classifies the body and grows the input stack
		return testing.AllocsPerRun(100, run)
	}
	plain := &meaning{kind: mMacro, body: []tok{letter('a'), letter('b'), letter('c')}}
	if n := allocs(plain); n != 0 {
		t.Errorf("a plain macro costs %v allocations per call, want 0", n)
	}
	one := &meaning{kind: mMacro, params: []tok{param('1')}, body: []tok{letter('a'), param('1')}}
	if n := allocs(one, letter('x')); n == 0 {
		t.Error("a macro with a parameter costs no allocation: the count above proves nothing")
	}
}

// A name that stands for a character, a font or a register is neither a macro nor a
// primitive. Nothing expands it, and the caller has to see it.
func TestATokenThatDoesNotExpandIsReturned(t *testing.T) {
	e := New()
	for _, m := range []struct {
		name string
		kind mkind
	}{
		{"brace", mLetChar},
		{"face", mFont},
		{"char", mCharDef},
		{"count", mCountRef},
	} {
		e.define(m.name, &meaning{kind: m.kind}, true)
		e.push([]tok{csTok(m.name), letter('x')})
		got, ok := e.getXToken()
		if !ok || got != csTok(m.name) {
			t.Errorf("getXToken = %q, %v, want %q", spellToks([]tok{got}), ok, `\`+m.name+" ")
		}
		if left := inputLeft(e); left != "x" {
			t.Errorf("input after \\%s = %q, want %q", m.name, left, "x")
		}
	}
}

// A list can end before the arguments of its last macro do. The end mark expandList
// puts after the list is not one of them: with the parameter used twice, as
// \mathpalette uses its second one four times, the copies ended the expansion early
// and left the rest of the body in front of the document's next word.
func TestAMissingArgumentIsNotTheEndMark(t *testing.T) {
	twice := []tok{param('1'), letter('x'), param('2'), letter('y'), param('2'), letter('z')}
	for _, tc := range []struct {
		name    string
		flatten bool
		m       meaning
		in      []tok
		want    string
	}{
		{"math keeps the call", true, meaning{params: []tok{param('1'), param('2')}, body: twice},
			[]tok{csTok("two"), letter('a')}, `\two a`},
		{"math keeps a call with no argument", true, meaning{params: []tok{param('1'), param('2')}, body: twice},
			[]tok{csTok("two")}, `\two `},
		{"math keeps a group", true, meaning{params: []tok{param('1'), param('2')}, body: twice},
			[]tok{csTok("two"), chTok('{', catBegin), letter('a'), letter('b'), chTok('}', catEnd)}, `\two {ab}`},
		{"math keeps an empty group", true, meaning{params: []tok{param('1'), param('2')}, body: twice},
			[]tok{csTok("two"), chTok('{', catBegin), chTok('}', catEnd)}, `\two {}`},
		{"math keeps a lone space in its group", true, meaning{params: []tok{param('1'), param('2')}, body: twice},
			[]tok{csTok("two"), chTok('{', catBegin), chTok(' ', catSpace), chTok('}', catEnd)}, `\two { }`},
		{"math keeps a delimited argument", true, meaning{params: []tok{param('1'), letter('.'), param('2')}, body: twice},
			[]tok{csTok("two"), letter('a'), letter('.')}, `\two {a}.`},
		{"math keeps an optional argument", true, meaning{optArg: true, params: []tok{param('1'), param('2')}, body: twice},
			[]tok{csTok("two"), chTok('[', catOther), letter('a'), chTok(']', catOther)}, `\two [{a}]`},
		{"math keeps a call expanded ahead of its turn", true, meaning{params: []tok{param('1'), param('2')}, body: twice},
			[]tok{csTok("expandafter"), letter('q'), csTok("two"), letter('a')}, `q\two a`},
		{"elsewhere it is empty", false, meaning{params: []tok{param('1'), param('2')}, body: twice},
			[]tok{csTok("two"), letter('a')}, `axyz`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, err := NewDocument(Options{Lenient: true})
			if err != nil {
				t.Fatal(err)
			}
			m := tc.m
			m.kind = mMacro
			e.define("two", &m, true)
			e.push([]tok{letter('A'), letter('P'), letter('R')})
			e.mathFlatten = tc.flatten
			got := spellToks(e.expandList(tc.in))
			e.mathFlatten = false
			if got != tc.want {
				t.Errorf("expandList = %q, want %q", got, tc.want)
			}
			if left := inputLeft(e); left != "APR" {
				t.Errorf("input after the list = %q, want %q", left, "APR")
			}
			if e.argMissing {
				t.Error("argMissing is still set after the call")
			}
		})
	}
}
