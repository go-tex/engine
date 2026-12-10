// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var bmWidthRe = regexp.MustCompile(`<tspan[^>]*textLength="([0-9.]+)"`)

// firstWidth renders $f$ and returns the width of the first text run.
func bmFirstWidth(t *testing.T, f string) float64 {
	t.Helper()
	e, err := compile([]byte(`\documentclass{article}\usepackage{bm}\usepackage{amsmath}`+
		`\begin{document}$`+f+`$\end{document}`), Options{Lenient: true})
	if err != nil {
		t.Fatal(err)
	}
	if sk := e.SkippedCommands(); sk["bm"] != 0 || sk["\\bm"] != 0 || sk["boldsymbol"] != 0 {
		t.Errorf("$%s$ dropped a command: %v", f, sk)
	}
	m := bmWidthRe.FindStringSubmatch(strings.Join(e.RenderPages(e.renderMargin(0)), ""))
	if m == nil {
		t.Fatalf("$%s$ drew no text run", f)
	}
	w, _ := strconv.ParseFloat(m[1], 64)
	return w
}

// bm.dtx: \bm changes the family of a \mathchar symbol "to the bold slot", so
// \bm{\alpha} is a bold italic alpha, \bm{\Gamma} an upright bold Gamma and
// \bm{\nabla} a bold nabla (amsbsy.dtx's \boldsymbol is the same through
// \mathversion{bold}). The maths layer only mapped letters and digits, so every
// Greek symbol under \bm came out as wide as the light one.
func TestBmMakesGreekSymbolsBold(t *testing.T) {
	for _, tc := range []struct{ bold, light string }{
		{`\bm{\alpha}`, `\alpha`},
		{`\bm\alpha`, `\alpha`},
		{`\boldsymbol{\beta}`, `\beta`},
		{`\bm{\mu}`, `\mu`},
		{`\bm{\Gamma}`, `\Gamma`},
		{`\bm{\Sigma}`, `\Sigma`},
		{`\bm{\nabla}`, `\nabla`},
		{`\bm{\partial}`, `\partial`},
	} {
		b, l := bmFirstWidth(t, tc.bold), bmFirstWidth(t, tc.light)
		if b <= l {
			t.Errorf("$%s$ is %.2f wide, $%s$ is %.2f: the bold symbol must be wider", tc.bold, b, tc.light, l)
		}
	}
}

// Letters were already bold and must stay so; a bold group mixes both.
func TestBmKeepsLettersBoldAndLeavesOtherCommands(t *testing.T) {
	if b, l := bmFirstWidth(t, `\bm{x}`), bmFirstWidth(t, `x`); b <= l {
		t.Errorf(`\bm{x} is %.2f wide, x is %.2f`, b, l)
	}
	// \bmod and \bmatrix are other commands whose names begin with bm.
	if got := boldGreek(`a \bmod \alpha`); got != `a \bmod \alpha` {
		t.Errorf(`\bmod rewritten: %q`, got)
	}
	if got := boldGreek(`\bm{\alpha x}+\alpha`); got != "\\bm{\U0001D736x}+\\alpha" {
		t.Errorf("got %q", got)
	}
}

// Sources with no bold command are returned untouched and unallocated:
// the guards are the observable, since every math string passes here.
func TestBmFastPathsAllocateNothing(t *testing.T) {
	for _, fn := range []struct {
		name string
		f    func() string
	}{
		{"boldGreek", func() string { return boldGreek(`a+\alpha`) }},
		{"boldControlWords", func() string { return boldControlWords(`xyz`) }},
	} {
		if n := testing.AllocsPerRun(20, func() { _ = fn.f() }); n != 0 {
			t.Errorf("%s allocated %v times on a plain source", fn.name, n)
		}
	}
}
