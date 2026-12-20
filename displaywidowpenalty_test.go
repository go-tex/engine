// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"reflect"
	"strconv"
	"testing"
)

// ⛔ A paragraph that a display interrupts is broken by line_break(display_widow_
// penalty) (tex.web §1145ff), so the gap before its last line carries
// \displaywidowpenalty, not \widowpenalty (final_widow_penalty, §890). With club 7,
// widow 11, displaywidow 23 and interline 3, pdflatex's \showbox gives 10, 3, 26
// for the paragraph before the display; the penalties used to be 10, 3, 14, which
// moved page breaks that main had right (amsart, a three-line paragraph then \[ \]).
// The values differ pairwise so that a wrong parameter cannot hide behind a sum.
func TestDisplayWidowPenaltyBeforeADisplay(t *testing.T) {
	const body = `Typography affects every line of every paper and a measure that is wrong is wrong on every line of it.`
	displays := map[string]string{
		"bracket":  `\[ a=b \]`,
		"dollars":  `$$ a=b $$`,
		"equation": `\begin{equation} a=b \end{equation}`,
		"star":     `\begin{equation*} a=b \end{equation*}`,
		"align":    `\begin{align} a&=b \end{align}`,
		"multline": `\begin{multline} a=b \end{multline}`,
	}
	for _, dw := range []int{23, 31} {
		for name, disp := range displays {
			e, err := buildEngine(Options{Lenient: true}, true)
			if err != nil {
				t.Fatal(err)
			}
			src := `\documentclass{article}\usepackage{amsmath}\begin{document}` +
				`\hsize=120pt \parindent=0pt \clubpenalty=7 \widowpenalty=11 \interlinepenalty=3 ` +
				`\brokenpenalty=0 \displaywidowpenalty=` + strconv.Itoa(dw) + ` ` + body + ` ` + disp + `\end{document}`
			if _, err := e.Run(src); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			// the penalties of the paragraph: those before the first display glue.
			var got []int
			for _, n := range e.mvl {
				if p, ok := n.(penaltyNode); ok {
					if p.penalty == -10000 || p.penalty == 10000 { // the display's own
						break
					}
					got = append(got, p.penalty)
				}
			}
			if len(got) < 3 {
				t.Fatalf("%s: %v: need a paragraph of at least four lines", name, got)
			}
			want := []int{3 + 7, 3, 3 + dw}
			if len(got) != 3 {
				want = append([]int{3 + 7}, repeatInt(3, len(got)-2)...)
				want = append(want, 3+dw)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s, \\displaywidowpenalty=%d: penalties %v, want %v (pdflatex: club+interline, interline, displaywidow+interline)",
					name, dw, got, want)
			}
		}
	}
}

// Without a display the last gap keeps \widowpenalty.
func TestWidowPenaltyWithoutADisplay(t *testing.T) {
	pens, _ := penaltiesBetweenLines(t,
		`\hsize=120pt \parindent=0pt \clubpenalty=7 \widowpenalty=11 \interlinepenalty=3 `+
			`\brokenpenalty=0 \displaywidowpenalty=23 `,
		`Typography affects every line of every paper and a measure that is wrong is wrong on every line of it.\par`)
	var got []int
	for _, p := range pens {
		if p != -10000 {
			got = append(got, p)
		}
	}
	if n := len(got); n < 3 || got[n-1] != 3+11 {
		t.Errorf("penalties %v: want the last gap to carry widow 11 + interline 3", got)
	}
}

func repeatInt(v, n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = v
	}
	return out
}
