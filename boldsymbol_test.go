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

// bmPages renders $f$ with bm loaded and returns the page markup.
func bmPages(t *testing.T, f string) string {
	t.Helper()
	e, err := compile([]byte(`\documentclass{article}\usepackage{bm}\usepackage{amsmath}`+
		`\begin{document}$`+f+`$\end{document}`), Options{Lenient: true})
	if err != nil {
		t.Fatal(err)
	}
	if sk := e.SkippedCommands(); sk["bm"] != 0 || sk["\\bm"] != 0 || sk["boldsymbol"] != 0 {
		t.Errorf("$%s$ dropped a command: %v", f, sk)
	}
	return strings.Join(e.RenderPages(e.renderMargin(0)), "")
}

// bmFirstWidth is the width of the first text run of $f$.
func bmFirstWidth(t *testing.T, f string) float64 {
	t.Helper()
	m := bmWidthRe.FindStringSubmatch(bmPages(t, f))
	if m == nil {
		t.Fatalf("$%s$ drew no text run", f)
	}
	w, _ := strconv.ParseFloat(m[1], 64)
	return w
}

// bm.dtx: \bm changes the family of a \mathchar symbol "to the bold slot", so
// \bm{\alpha} is a bold italic alpha (U+1D736), \bm{\Gamma} an upright bold
// Gamma and \bm{\nabla} a bold nabla. The maths layer (go-tex/math v0.68.0,
// go-tex/math#88) draws them; this pins that the engine reaches it, both for
// the braced and the unbraced spelling and through \boldsymbol.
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

// \bm{\alpha}, \bm\alpha and \boldsymbol{\alpha} draw one and the same bold
// italic alpha, and none of them is the light one.
func TestBmAlphaIsTheBoldItalicGlyph(t *testing.T) {
	want := bmPages(t, `\boldsymbol{\alpha}`)
	if want == bmPages(t, `\alpha`) {
		t.Fatal(`\boldsymbol{\alpha} drew the light alpha`)
	}
	if !sameInk(bmPages(t, `\bm{\alpha}`), want) {
		t.Error(`$\bm{\alpha}$ does not draw what \boldsymbol{\alpha} draws`)
	}
	if b, w := bmFirstWidth(t, `\bm\alpha`), bmFirstWidth(t, `\boldsymbol{\alpha}`); b != w {
		t.Errorf(`$\bm\alpha$ is %.2f wide, \boldsymbol{\alpha} %.2f`, b, w)
	}
}

// sameInk compares two pages after dropping the source-offset attributes,
// which differ with the length of each formula's spelling.
func sameInk(a, b string) bool {
	return bmOffsetRe.ReplaceAllString(a, "") == bmOffsetRe.ReplaceAllString(b, "")
}

var bmOffsetRe = regexp.MustCompile(` data-m="[^"]*"`)

// Letters were already bold and must stay so.
func TestBmKeepsLettersBold(t *testing.T) {
	if b, l := bmFirstWidth(t, `\bm{x}`), bmFirstWidth(t, `x`); b <= l {
		t.Errorf(`\bm{x} is %.2f wide, x is %.2f`, b, l)
	}
}
