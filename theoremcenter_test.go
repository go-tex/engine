// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"slices"
	"testing"
)

// A theorem that opens a center, flushleft, quote or item finds the label still
// pending, so amsthm gives it a line of its own (\deferred@thm@head,
// \indent\par), and \endtrivlist adds nothing for it. tectonic, with
// \usepackage{amsthm}:
//
//	CASE center ht=70.5pt; CASE flushleft ht=70.5pt; CASE remcenter ht=66.5pt;
//	CASE quote ht=70.5pt; CASE descfirst ht=90.5pt; CASE itemnext ht=90.5pt;
//	CASE centertext ht=70.5pt; CASE centerafter ht=82.5pt;
//	CASE itemafter ht=106.5pt;
func TestAmsthmTheoremOpeningAnItem(t *testing.T) {
	env := func(name, body string) string { return `\begin{` + name + `}` + body + `\end{` + name + `}` }
	thm := env("thm", `\R`)
	checkHeights(t, `\usepackage{amsthm}\newtheorem{thm}{T}\theoremstyle{remark}\newtheorem{rem}{R}`, []heightCase{
		{"center", env("center", thm), 70.5},
		{"flushleft", env("flushleft", thm), 70.5},
		{"remcenter", env("center", env("rem", `\R`)), 66.5},
		{"quote", env("quote", thm), 70.5},
		{"descfirst", env("description", `\item[A]\R \item[B] `+thm), 90.5},
		{"itemnext", env("itemize", `\item `+thm+`\item \R`), 90.5},
		// The list's \@noparlist: nothing is added after the theorem.
		{"centerafter", env("center", thm+`\R`), 82.5},
		{"itemafter", env("itemize", `\item `+thm+`\R\item \R`), 106.5},
		// The control: text before the theorem, so nothing is pending.
		{"centertext", env("center", `\R `+thm), 70.5},
	})
}

// The kernel's theorem right after a heading takes \@nbitem's space in place of
// \@topsep, a \label's whatsit notwithstanding. tectonic:
//
//	CASE kheadthm ht=62.4pt;
func TestKernelTheoremAfterAHeading(t *testing.T) {
	checkHeights(t, `\newtheorem{thm}{T}`+
		`\makeatletter\def\H{\par\noindent\R\par\nobreak\vskip9.9pt \@afterheading}\makeatother`,
		[]heightCase{{"kheadthm", `\H\label{a}\par\begin{thm}\R\end{thm}`, 62.4}})
}

// \samepage sets \@endparpenalty locally, inside the theorem or list: LaTeX's
// \endtrivlist opens no group, so \@endparenv reads it there.
func TestSamepageHoldsAtTheEndOfATheorem(t *testing.T) {
	for _, c := range []struct{ name, pre, body string }{
		{"kernel", ``, `\begin{thm}\samepage a\end{thm}`},
		{"amsthm", `\usepackage{amsthm}`, `\begin{thm}\samepage a\end{thm}`},
		{"trivlist", ``, `\begin{center}\samepage a\end{center}`},
	} {
		e := New()
		if err := e.LoadLaTeX(); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Run(`\documentclass{article}` + c.pre + `\newtheorem{thm}{T}` +
			`\begin{document}x\par ` + c.body + `y\par`); err != nil {
			t.Fatal(err)
		}
		var got []int
		for i, n := range e.mvl {
			if p, ok := n.(penaltyNode); ok && i+1 < len(e.mvl) && (p.penalty == -51 || p.penalty == 10000) {
				if _, ok := e.mvl[i+1].(glueNode); ok {
					got = append(got, p.penalty)
				}
			}
		}
		if want := []int{-51, 10000}; !slices.Equal(got, want) {
			t.Errorf("%s: penalties before a skip = %v, want %v", c.name, got, want)
		}
	}
}

// A minus sign before a skip register negates its stretch and shrink too:
// amsthm's head does \addvspace{-\parskip}.
func TestMinusSignNegatesAWholeSkip(t *testing.T) {
	e := New()
	if err := e.LoadLaTeX(); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Run(`\documentclass{article}\skip7=4pt plus 2pt minus 1pt ` +
		`\begin{document}x\par\vskip-\skip7 \penalty1 \vskip-\parskip\penalty2 ` +
		`\parskip=4pt plus 2pt minus 1pt \vskip-\parskip`); err != nil {
		t.Fatal(err)
	}
	var got []glueSpec
	for _, n := range e.mvl {
		if g, ok := n.(glueNode); ok && g.spec.width == -4*65536 {
			got = append(got, g.spec)
		}
	}
	want := glueSpec{width: -4 * 65536, stretch: -2 * 65536, shrink: -65536}
	if !slices.Equal(got, []glueSpec{want, want}) {
		t.Errorf("negated skips = %+v, want %+v twice", got, want)
	}
}

// \addpenalty after a skip takes a \prevdepth of -1000pt (\nointerlineskip) as
// zero (ltspace.dtx): no glue of -1000pt around the penalty.
func TestAddPenaltyAfterASkipIgnoresIgnoreDepth(t *testing.T) {
	e := New()
	if err := e.LoadLaTeX(); err != nil {
		t.Fatal(err)
	}
	// \relax: \vskip would otherwise expand \addpenalty while looking for "plus".
	if _, err := e.Run(`\documentclass{article}\begin{document}\noindent\rule{1pt}{8pt}\par` +
		`\prevdepth=-1000pt \vskip8pt\relax\addpenalty{-53}\par`); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(e.mvl, func(n node) bool {
		p, ok := n.(penaltyNode)
		return ok && p.penalty == -53
	})
	if i < 1 || i+1 >= len(e.mvl) {
		t.Fatalf("penalty at %d of %d: %+v", i, len(e.mvl), e.mvl)
	}
	before, ok1 := e.mvl[i-1].(glueNode)
	after, ok2 := e.mvl[i+1].(glueNode)
	if !ok1 || !ok2 || before.spec.width != -8*65536 || after.spec.width != 8*65536 {
		t.Errorf("around the penalty: %+v, %+v; want -8pt and 8pt", e.mvl[i-1], e.mvl[i+1])
	}
}
