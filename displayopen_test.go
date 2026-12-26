// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"math"
	"testing"
)

// A display opened in vertical mode. LaTeX's own \[ (ltmath.dtx) sets
// \nointerlineskip and \makebox[.6\linewidth]{} there, so the line before the
// formula is long enough to take \abovedisplayskip; amsmath's \[, $$ and
// equation set no box, and every one of them makes the line the \parindent box
// stands in (tex.web §1138). Heights are \ht of the \vbox of vboxHeight.
//
// gotex:reference tectonic 0.17.0 -- article 10pt, \hsize200pt, \ht of the \vbox for each body below, with and without amsmath
func TestDisplayOpenedInVerticalMode(t *testing.T) {
	const amsmath = `\usepackage{amsmath}`
	for _, c := range []struct {
		name, preamble, body string
		want                 float64
	}{
		{"bracket", "", `\[ x=y \]`, 52.0},
		{"wide bracket", "", `\[ a+b+c+d+e+f+g+h=0 \]`, 52.0},
		{"displaymath", "", `\begin{displaymath} x=y \end{displaymath}`, 52.0},
		{"equation", "", `\begin{equation} x=y \end{equation}`, 48.5},
		{"dollar", "", `$$ x=y $$`, 48.5},
		{"noindent bracket", "", `\noindent\[ x=y \]`, 36.5},
		{"noindent equation", "", `\noindent\begin{equation} x=y \end{equation}`, 36.5},
		{"in a paragraph", "", `\noindent\R\[ x=y \]`, 48.5},
		{"two brackets", "", `\[ x=y \]\[ x=y \]`, 70.0},
		{"equation after a display", "", `\[ x=y \]\begin{equation} x=y \end{equation}`, 70.0},
		{"amsmath bracket", amsmath, `\[ x=y \]`, 48.5},
		{"amsmath displaymath", amsmath, `\begin{displaymath} x=y \end{displaymath}`, 48.5},
		{"amsmath equation", amsmath, `\begin{equation} x=y \end{equation}`, 48.5},
		{"amsmath equation*", amsmath, `\begin{equation*} x=y \end{equation*}`, 48.5},
		{"amsmath noindent bracket", amsmath, `\noindent\[ x=y \]`, 36.5},
		{"amsmath two brackets", amsmath, `\[ x=y \]\[ x=y \]`, 66.5},
		{"two brackets, blank line", "", "\\[ x=y \\]\n\n\\[ x=y \\]", 85.944},
		{"amsmath two brackets, blank line", amsmath, "\\[ x=y \\]\n\n\\[ x=y \\]", 78.5},
		{"mathtools bracket", `\usepackage{mathtools}`, `\[ x=y \]`, 48.5},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := vboxHeight(t, c.preamble, c.body); math.Abs(got-c.want) > 0.15 { // 0.11pt: the depth of y in the two fonts
				t.Errorf("\\ht = %.2fpt, tectonic says %.2fpt", got, c.want)
			}
		})
	}
}
