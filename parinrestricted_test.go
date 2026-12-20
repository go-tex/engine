// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// \par does nothing in restricted horizontal mode (tex.web §1094: hmode+par_end
// with mode<0 is "do nothing"; the engine's doPar), so a box that holds one is not
// in error. What IS an error is a \par in the argument of a macro that is not \long
// (§392/§396, "Paragraph ended before \x was complete"). The two are independent:
// \mbox was \def'd here without \long, so the \par in \mbox{a\par b} was refused
// as a runaway at the argument, before any box existed. latex.ltx:14457 declares
// \mbox with \DeclareRobustCommand (no star), which \@star@or@long makes \long.
//
// Every row below was compiled with pdflatex (TeX Live, article class); the
// verdict and the text are its own:
//
//	\mbox{a\par b}                  -> "ab", no error   (likewise \makebox, \fbox,
//	                                   \framebox, \sbox, \savebox, \hbox, \hbox to)
//	\mbox{a\par}  \mbox{\par a}     -> "a", no error
//	\mbox{a<blank line>b}           -> no error; \wd = that of \hbox{a b} (the
//	                                   end-of-line space stays, only \par goes)
//	\mbox{\mbox{a\par b}\par c}     -> "abc", no error
//	\newcommand\foo[1]{[#1]} (long) -> \mbox{\foo{a\par b}} gives "[ab]"
//	\newcommand*\foo / \def\foo     -> Runaway "Paragraph ended before \foo"
//	                                   (inside \mbox, \hbox or outside any box)
func TestParInRestrictedHorizontalMode(t *testing.T) {
	// width measures src in a box register; the box is the whole observable, so a
	// \par that did anything would change it.
	width := func(t *testing.T, src string) (string, int, error) {
		t.Helper()
		e, err := buildEngine(Options{Lenient: false}, true)
		if err != nil {
			t.Fatalf("buildEngine: %v", err)
		}
		e.SetFont(spMock{})
		out, err := e.Run(`\setbox0\hbox{` + src + `}\message{[\the\wd0]}`)
		return out, e.runawayArgs, err
	}
	pass := []struct{ name, boxed, flat string }{
		{"mbox", `\mbox{a\par b}`, `\mbox{ab}`},
		{"hbox", `\hbox{a\par b}`, `\hbox{ab}`},
		{"hbox to", `\hbox to 30pt{a\par b}`, `\hbox to 30pt{ab}`},
		{"makebox", `\makebox[30pt]{a\par b}`, `\makebox[30pt]{ab}`},
		{"fbox", `\fbox{a\par b}`, `\fbox{ab}`},
		{"framebox", `\framebox[30pt]{a\par b}`, `\framebox[30pt]{ab}`},
		{"trailing par", `\mbox{a\par}`, `\mbox{a}`},
		{"leading par", `\mbox{\par a}`, `\mbox{a}`},
		{"two pars", `\mbox{a\par\par b}`, `\mbox{ab}`},
		{"blank line", "\\mbox{a\n\nb}", `\mbox{a b}`}, // the end-of-line space survives; only the \par is dropped (pdflatex \wd: 13.89pt = \hbox{a b})
		{"nested", `\mbox{\mbox{a\par b}\par c}`, `\mbox{\mbox{ab}c}`},
		{"long macro in mbox", `\newcommand\foo[1]{[#1]}\mbox{\foo{a\par b}}`, `\newcommand\foo[1]{[#1]}\mbox{\foo{ab}}`},
		{"mbox in long macro", `\newcommand\foo[1]{[#1]}\foo{\mbox{a\par b}}`, `\newcommand\foo[1]{[#1]}\foo{\mbox{ab}}`},
	}
	for _, c := range pass {
		got, runaway, err := width(t, c.boxed)
		if err != nil || runaway != 0 {
			t.Errorf("%s: %q must not be an error (pdflatex compiles it): runaway=%d err=%v", c.name, c.boxed, runaway, err)
			continue
		}
		want, _, err := width(t, c.flat)
		if err != nil {
			t.Fatalf("%s: control %q: %v", c.name, c.flat, err)
		}
		if got != want || !strings.Contains(got, "[") {
			t.Errorf("%s: %q measured %q, want %q (the \\par does nothing)", c.name, c.boxed, got, want)
		}
	}

	// A non-\long macro still refuses the \par, wherever it is called from: that
	// direction is pdflatex's too, and the \long fix must not loosen it.
	fail := []struct{ name, src string }{
		{"newcommand* in mbox", `\newcommand*\foo[1]{[#1]}\mbox{\foo{a\par b}}`},
		{"def in mbox", `\def\foo#1{[#1]}\mbox{\foo{a\par b}}`},
		{"def in hbox", `\def\foo#1{[#1]}\hbox{\foo{a\par b}}`},
		{"mbox in newcommand*", `\newcommand*\foo[1]{[#1]}\foo{\mbox{a\par b}}`},
		{"newcommand* outside", `\newcommand*\foo[1]{[#1]}\foo{a\par b}`},
	}
	for _, c := range fail {
		if _, runaway, err := width(t, c.src); err == nil && runaway == 0 {
			t.Errorf("%s: %q must stay an error (pdflatex: Paragraph ended before \\foo was complete)", c.name, c.src)
		}
	}
}
