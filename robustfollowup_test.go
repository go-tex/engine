// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// An explicit \protect in a heading is not stored in the contents entry:
// \protected@write expands \protect\cs to \protect\cs in its \edef, and the
// \write that follows runs while \protect is \noexpand, so only \cs reaches the
// file. The wanted values are the .toc pdflatex wrote (pdfTeX
// 3.141592653-2.6-1.40.26, TeX Live 2025, article + hyperref):
//
//	\section{A\protect\fragile B}          \numberline {1}A\fragile B
//	\section{C\protect\rob D}              \numberline {2}C\rob D
//	\section{K\protect\relax L \protect\textbf{M}}  K\relax L \textbf {M}
//	\section{T\protect\protect\fragile U}  T\protect FRAGU
func TestExplicitProtectInToc(t *testing.T) {
	decl := `\newcommand\fragile{FRAG}\DeclareRobustCommand\rob{ROB}`
	for _, c := range []struct{ title, want string }{
		{`A\protect\fragile B`, `A\fragile B`},
		{`C\protect\rob D`, `C\rob D`},
		{`K\protect\relax L \protect\textbf{M}`, `K\relax L \textbf {M}`},
		{`T\protect\protect\fragile U`, `T\protect FRAGU`},
		{`V\protect`, `V`},
	} {
		e := robustDoc(t, decl, `\tableofcontents\section{`+c.title+`}`)
		got := tocTitles(e)
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("%s: contents entry %q, want %q", c.title, got, c.want)
		}
	}
}

// \MakeRobust sets \escapechar to `\\ while it works and then restores it
// (latex.ltx:1435-1436, :1460), so it also works where \escapechar is not the
// backslash. pdflatex gives, for both cases, "macro:->\protect \esc  " and leaves
// \escapechar as it found it. The second space is the end of the inner name "esc ";
// the engine's \meaning prints only one (toksToString spaces after all-letter
// names), so the inner macro is looked up by name as well. The `\! case passed
// before the port too: it guards the restore.
func TestMakeRobustEscapechar(t *testing.T) {
	for _, esc := range []string{`-1`, "`\\!"} {
		want := map[string]string{`-1`: "-1", "`\\!": "33"}[esc]
		got := robustMsg(t, `\makeatletter\newcommand\esc{ESC}\escapechar=`+esc+`\relax\MakeRobust\esc`+
			`\edef\after{\the\escapechar}\escapechar=92\relax\message{[\after|\meaning\esc|\expandafter\meaning\csname esc \endcsname]}\makeatother`)
		if w := "[" + want + `|macro:->\protect \esc |\long macro:->ESC]`; !strings.Contains(got, w) {
			t.Errorf("\\escapechar=%s: %q, want %q", esc, got, w)
		}
	}
}

// Making an already robust command robust again only leaves an info in the log
// (latex.ltx:1458).
func TestMakeRobustAlreadyRobust(t *testing.T) {
	got := robustMsg(t, `\DeclareRobustCommand\rob{ROB}\makeatletter\MakeRobust\rob\message{[\meaning\rob]}\makeatother`)
	for _, w := range []string{"LaTeX Info: Command `\\rob' is already robust", `[macro:->\protect \rob ]`} {
		if !strings.Contains(got, w) {
			t.Errorf("%q, want %q", got, w)
		}
	}
}

// A \numberline written by hand in a heading stays in the entry and sets a
// number box there: pdflatex (article) writes "\numberline {1}A\numberline {3}B"
// to the .toc and prints "1 A3 B". The engine keeps its number marker, which
// typesets the space after the number.
func TestNumberlineInHeading(t *testing.T) {
	e := robustDoc(t, ``, `\tableofcontents\section{A\protect\numberline{3}B}`)
	want := `A3` + numberlineEnd + ` B`
	if got := tocTitles(e); len(got) != 1 || got[0] != want {
		t.Errorf("contents entry %q, want %q", got, want)
	}
}

// \MakeRobust of an undefined command raises latex.ltx:1377-1379's error.
func TestMakeRobustUndefinedMessage(t *testing.T) {
	got := robustMsg(t, `\makeatletter\MakeRobust\nosuchcommand\makeatother`)
	want := "LaTeX Error: Command `\\nosuchcommand' undefined."
	if !strings.Contains(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

// What the bookmark of a command that looks ahead holds. This pins the
// difference the comment on expandForBookmark states: pdflatex with hyperref
// writes "GH", "IJ" and "NO" for these, dropping each command. Tracked in
// go-tex/engine#1086; flip the wanted values when that is fixed.
func TestBookmarkOfLookaheadCommands(t *testing.T) {
	decl := `\newcommand\opt[1][d]{OPT#1}\DeclareRobustCommand\ropt[1][d]{ROPT#1}` +
		`\makeatletter\DeclareRobustCommand\star{\@ifstar{S}{N}}\makeatother`
	for _, c := range []struct{ title, want string }{
		{`G\protect\opt H`, `GOPTdH`},
		{`I\protect\ropt J`, `IROPTdJ`},
		{`N\protect\star O`, `NNO`},
	} {
		e := robustDoc(t, decl, `\tableofcontents\section{`+c.title+`}`)
		if len(e.tocEntries) != 1 || e.tocEntries[0].plainTitle != c.want {
			t.Errorf("%s: bookmark %+v, want %q", c.title, e.tocEntries, c.want)
		}
	}
}
