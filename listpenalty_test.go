// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"slices"
	"strings"
	"testing"
)

// \addpenalty after a skip moves the penalty in front of that skip and leaves the
// height as it was: the glue it lays cancels out, and \prevdepth is read, not
// assigned (go-tex/engine#1104), so the next line still sees the depth of the one
// before. The third body's line is 20pt deep, past \maxdepth.
//
// Totals are ht+dp from tectonic (article) of
// \hbox{\vbox{\hsize200pt \noindent\R\par <body>\par\noindent\R}},
// R = \rule{1pt}{8pt}: skip 40.0pt, pen 40.0pt, deep 57.0pt.
func TestAddPenaltyAfterASkipKeepsTheHeight(t *testing.T) {
	const line = `\noindent\rule[-2pt]{1pt}{8pt}\par\vskip8pt`
	for _, c := range []struct {
		name, body string
		want       int
	}{
		{"skip", line, 40},
		{"pen", line + `\addpenalty{-51}`, 40},
		{"deep", `\noindent\rule[-20pt]{1pt}{28pt}\par\vskip8pt\addpenalty{-51}`, 57},
	} {
		body := `\vbox{\hsize200pt \noindent` + boxRule + `\par ` + c.body + `\par\noindent` + boxRule + `}`
		if got := boxTotal(t, body); got != c.want {
			t.Errorf("%s: %dpt, want %d", c.name, got, c.want)
		}
	}
}

// A \vbox inside an \hbox reads its own list: \lastskip there is the skip just
// laid, not the end of the \hbox's list, so \addpenalty and \addvspace see it.
// tectonic types "[30.0pt]" for the same source.
func TestLastskipInAVboxInsideAnHbox(t *testing.T) {
	log := runArticle(t, `\setbox\b\hbox{\vbox{\vskip30pt\message{[\the\lastskip]}}}`)
	if !strings.Contains(log, "[30.0pt]") {
		t.Errorf("log %q, want [30.0pt]", log)
	}
}

// latex.ltx lays a penalty before the space that opens a list, before each
// later item's, and before the space that closes it; article.cls sets all three
// to -51. They are the breakpoints TeX prefers around a list: without them a
// page takes lines of what follows instead of ending before it.
//
// tectonic, \showbox of
//
//	\vbox{x\par\begin{itemize}\item a\item b\end{itemize}y\par}
//
// in an article, has ".\penalty -51" exactly three times, each right before
// that space: before "\glue 10.0 plus 4.0 minus 5.0" (opening), before
// "\glue 4.0 plus 2.0 minus 1.0" (second item), and before
// "\glue 10.0 plus 3.0 minus 5.0" (closing).
func TestAListLaysItsPagePenalties(t *testing.T) {
	// quote opens with its own \item\relax, so it is given one \item less.
	for env, body := range map[string]string{
		"itemize":   `\item a\item b`,
		"enumerate": `\item a\item b`,
		"quote":     `a\item b`,
	} {
		e := New()
		if err := e.LoadLaTeX(); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Run(`\documentclass{article}\begin{document}x\par` +
			`\begin{` + env + `}` + body + `\end{` + env + `}y\par`); err != nil {
			t.Fatal(err)
		}
		var got []int
		for i, n := range e.mvl {
			p, ok := n.(penaltyNode)
			if !ok || p.penalty != -51 {
				continue
			}
			got = append(got, p.penalty)
			if i+1 >= len(e.mvl) {
				t.Errorf("%s: a penalty ends the list", env)
			} else if _, ok := e.mvl[i+1].(glueNode); !ok {
				t.Errorf("%s: after the penalty = %+v, want the list's space", env, e.mvl[i+1])
			}
		}
		if want := []int{-51, -51, -51}; !slices.Equal(got, want) {
			t.Errorf("%s: list penalties = %v, want %v", env, got, want)
		}
	}
}
