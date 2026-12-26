// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"slices"
	"strings"
	"testing"
)

// A theorem is \trivlist\item ... \endtrivlist (latex.ltx \@begintheorem,
// \@endtheorem; amsthm.sty \deferred@thm@head, \@endtheorem), so it lays
// \@beginparpenalty before its space and \@endparpenalty before the closing
// one, under the conditions a list does.
func TestATheoremLaysItsPagePenalties(t *testing.T) {
	const thm = `\begin{thm}a\end{thm}`
	for _, pre := range []string{``, `\usepackage{amsthm}`} {
		for _, c := range []struct {
			name, body string
			want       []int
		}{
			{"default", `x\par ` + thm + `y\par`, []int{-51, -51}},
			{"user penalties", `\makeatletter\@beginparpenalty=10000 \@endparpenalty=9999 ` +
				`x\par ` + thm + `y\par`, []int{10000, 9999}},
			{"samepage", `\begin{samepage}x\par ` + thm + `y\par\end{samepage}`, []int{10000, 10000}},
			// \if@nobreak: \@nbitem, no penalty at the opening.
			{"after a heading", `\section{S}` + thm + `y\par`, []int{-51}},
		} {
			e := New()
			if err := e.LoadLaTeX(); err != nil {
				t.Fatal(err)
			}
			if _, err := e.Run(`\documentclass{article}` + pre + `\newtheorem{thm}{T}` +
				`\begin{document}` + c.body); err != nil {
				t.Fatal(err)
			}
			var got []int
			for i, n := range e.mvl {
				p, ok := n.(penaltyNode)
				if !ok || !slices.Contains(c.want, p.penalty) || i+1 >= len(e.mvl) {
					continue
				}
				if _, ok := e.mvl[i+1].(glueNode); ok {
					got = append(got, p.penalty)
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("%q %s: penalties before a skip = %v, want %v", pre, c.name, got, c.want)
			}
		}
	}
}

// A theorem that opens an item's own paragraph is \@noparlist: \endtrivlist lays
// no \@endparpenalty for it (latex.ltx \@endparenv), only the list's own.
// amsthm's head adds one \@beginparpenalty after the label's line
// (\deferred@thm@head). tectonic's \showbox: -52, -53 and -52, -52, -53.
func TestATheoremInAnItemLabelLaysNoEndPenaltyOfItsOwn(t *testing.T) {
	for pre, want := range map[string][]int{``: {-52, -53}, `\usepackage{amsthm}`: {-52, -52, -53}} {
		e := New()
		if err := e.LoadLaTeX(); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Run(`\documentclass{article}` + pre + `\newtheorem{thm}{T}\begin{document}` +
			`\makeatletter\@beginparpenalty=-52 \@endparpenalty=-53 x\par` +
			`\begin{itemize}\item\begin{thm}a\end{thm}\end{itemize}y\par`); err != nil {
			t.Fatal(err)
		}
		var got []int
		for _, n := range e.mvl {
			if p, ok := n.(penaltyNode); ok && (p.penalty == -52 || p.penalty == -53) {
				got = append(got, p.penalty)
			}
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: penalties = %v, want %v", pre, got, want)
		}
	}
}

// With room for only part of a theorem, a page ends before it: XeLaTeX starts
// page 2 on "Theorem 1" for each rule height, not on the proof that follows.
func TestAPageBreaksBeforeATheoremNotBeforeItsProof(t *testing.T) {
	for _, pre := range []string{``, `\usepackage{amsthm}`} {
		for _, h := range []string{"520", "530", "540", "550"} {
			e := New()
			if err := e.LoadLaTeX(); err != nil {
				t.Fatal(err)
			}
			e.SetFont(spMock{})
			if _, err := e.Run(`\documentclass{article}` + pre + `\newtheorem{thm}{Theorem}\begin{document}` +
				`\noindent\rule{1pt}{` + h + `pt}\par\vspace{0pt plus 60pt minus 90pt}` +
				`Before.\begin{thm}Statement one.\par Two.\par Three.\par Four.\end{thm}` +
				`\begin{proof}Pone.\end{proof}` +
				`Aone.\par Btwo.\par Cthree.\par Dfour.\par Efive.\par Fsix.\par\end{document}`); err != nil {
				t.Fatal(err)
			}
			pages := e.Pages()
			if len(pages) != 2 {
				t.Fatalf("%q H=%s: %d pages, want 2", pre, h, len(pages))
			}
			if got := mvlText(pages[1].list); !strings.HasPrefix(got, "Theorem1") {
				t.Errorf("%q H=%s: page 2 starts %.30q, want Theorem1", pre, h, got)
			}
		}
	}
}

// article.cls assigns these itself; the kernel's values are what a class that
// assigns nothing gets.
func TestTheKernelSetsTheListPenalties(t *testing.T) {
	e := New()
	if err := e.LoadLaTeX(); err != nil {
		t.Fatal(err)
	}
	log, err := e.Run(`\makeatletter\message{[\the\@beginparpenalty,\the\@endparpenalty,\the\@itempenalty]}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log, "[-51,-51,-51]") {
		t.Errorf("log %q, want [-51,-51,-51]", log)
	}
}

// \addpenalty after a skip lays the glue back before the penalty as -(s+d),
// with d the \prevdepth capped at \maxdepth (ltspace.dtx): a page broken there
// ends at the baseline. Totals cancel d, so the glues themselves are read.
func TestAddPenaltyAfterASkipGivesBackTheDepth(t *testing.T) {
	for _, c := range []struct {
		name, line string
		d          float64
	}{
		{"shallow", `\noindent\rule[-2pt]{1pt}{8pt}`, 2},
		{"past \\maxdepth", `\noindent\rule[-20pt]{1pt}{28pt}`, 5},
	} {
		e := New()
		if err := e.LoadLaTeX(); err != nil {
			t.Fatal(err)
		}
		log, err := e.Run(`\documentclass{article}\begin{document}\maxdepth=5pt ` + c.line +
			`\par\vskip8pt\message{[\the\lastskip]}\addpenalty{-53}\par`)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(log, "[8.0pt]") {
			t.Fatalf("%s: log %q, want the skip as \\lastskip", c.name, log)
		}
		i := slices.IndexFunc(e.mvl, func(n node) bool {
			p, ok := n.(penaltyNode)
			return ok && p.penalty == -53
		})
		if i < 1 || i+2 >= len(e.mvl) {
			t.Fatalf("%s: penalty at %d of %d: %+v", c.name, i, len(e.mvl), e.mvl)
		}
		pt := func(j int) float64 { return float64(e.mvl[j].(glueNode).spec.width) / 65536 }
		if pt(i-1) != -(8+c.d) || pt(i+1) != c.d || pt(i+2) != 8 {
			t.Errorf("%s: glue %v, penalty, %v, %v; want %v, %v, 8",
				c.name, pt(i-1), pt(i+1), pt(i+2), -(8 + c.d), c.d)
		}
	}
}
