// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// \familydefault names the family the body starts in and \normalfont returns to
// (latex.ltx: \process@table at \begin{document}, and \normalfont). beamer.cls:252
// sets it to \sfdefault, and every beamer talk was set in Latin Modern Roman where
// the reference sets Latin Modern Sans (go-tex/engine#976): the heads, the body and
// the foot were all about 1.1 to 1.2 times too wide.
func TestFamilyDefaultSetsTheBodyAndNormalfont(t *testing.T) {
	render := func(preamble, body string) string {
		t.Helper()
		e, err := compile([]byte(`\documentclass{article}`+preamble+`\begin{document}`+body+`\end{document}`), Options{Lenient: true})
		if err != nil {
			t.Fatalf("%s / %s: %v", preamble, body, err)
		}
		return strings.Join(e.RenderPages(e.renderMargin(0)), "")
	}
	const toSans = `\renewcommand\familydefault{\sfdefault}`
	roman, sans, mono := render(``, `Sans`), render(``, `\sffamily Sans`), render(``, `\ttfamily Sans`)
	if roman == sans {
		t.Fatal(`\sffamily renders as the roman: no sans face is bound, the test cannot see a family`)
	}
	for _, tc := range []struct {
		name, preamble, body, want, wantName string
	}{
		{"the body starts in the sans", toSans, `Sans`, sans, "sans"},
		{"normalfont returns to the sans", toSans, `\rmfamily\normalfont Sans`, sans, "sans"},
		{"textnormal is the sans", toSans, `\rmfamily\textnormal{Sans}`, sans, "sans"},
		{"rm stays roman", toSans, `\rm Sans`, roman, "roman"},
		{"rmfamily stays roman", toSans, `\rmfamily Sans`, roman, "roman"},
		{"the typewriter default", `\renewcommand\familydefault{\ttdefault}`, `Sans`, mono, "typewriter"},
		// nfssSwitch("tt") reports false (the family is set, the face is the switch's
		// own): \normalfont must still select the typewriter face.
		{"normalfont returns to the typewriter", `\renewcommand\familydefault{\ttdefault}`, `\rmfamily\normalfont Sans`, mono, "typewriter"},
		{"the roman default is unchanged", ``, `\sffamily\normalfont Sans`, roman, "roman"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if render(tc.preamble, tc.body) != tc.want {
				t.Errorf("%s %s: not set in the %s", tc.preamble, tc.body, tc.wantName)
			}
		})
	}
}

// A class that says what beamer.cls:252 says, \def\familydefault{\sfdefault}, sets
// its body in the sans: the same body under the class without that line must
// render differently, and as \sffamily does under it.
func TestClassFamilyDefaultSetsTheBody(t *testing.T) {
	render := func(cls, body string) string {
		t.Helper()
		e, err := buildEngine(Options{Lenient: true, Resolve: func(name string) ([]byte, bool) {
			if name == "beamer.cls" {
				return []byte(cls), true
			}
			return nil, false
		}}, true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.Run(`\documentclass{beamer}\begin{document}` + body + `\end{document}`); err != nil {
			t.Fatal(err)
		}
		return strings.Join(e.RenderPages(e.renderMargin(0)), "")
	}
	sfClass := beamerBandClass + "\n\\def\\familydefault{\\sfdefault}\n"
	got := render(sfClass, `Body`)
	if got == render(beamerBandClass, `Body`) {
		t.Error(`a class with \def\familydefault{\sfdefault} sets its body as one without: the body is not in the sans`)
	}
	if got != render(beamerBandClass, `\sffamily Body`) {
		t.Error(`a class with \def\familydefault{\sfdefault} does not set its body as \sffamily does`)
	}
	// \normalfont under the sans default goes through the NFSS switch (family sf,
	// series m, shape n), so a following \itshape is the sans slanted face, not the
	// roman italic that the bare \sf font would give.
	if render(sfClass, `\rmfamily\normalfont\itshape X`) != render(beamerBandClass, `\sffamily\itshape X`) {
		t.Error(`\normalfont under a sans \familydefault does not set family sf: \itshape is not the sans slanted face`)
	}
}

// With \familydefault undefined, \normalfont is the roman, with no error even in
// strict mode (latex.ltx:10015).
func TestNormalfontWithUndefinedFamilyDefault(t *testing.T) {
	run := func(preamble, body string) string {
		t.Helper()
		e, err := compile([]byte(`\documentclass{article}`+preamble+`\begin{document}`+body+`\end{document}`), Options{})
		if err != nil {
			t.Fatalf("%s / %s: %v", preamble, body, err)
		}
		return strings.Join(e.RenderPages(e.renderMargin(0)), "")
	}
	got := run(`\makeatletter\let\familydefault\@undefined\makeatother`, `\normalfont X`)
	if got != run(``, `\normalfont X`) {
		t.Error(`\normalfont with \familydefault undefined is not the roman`)
	}

	// A kernel that never defined \familydefault has no table entry at all:
	// defaultFamily must answer the roman without expanding the unknown name, which
	// strict mode reports as an undefined control sequence.
	e, err := buildEngine(Options{}, true)
	if err != nil {
		t.Fatal(err)
	}
	// The kernel's default needs no expansion: \normalfont runs this at every use.
	if fam := e.defaultFamily(); fam != "rm" {
		t.Errorf("defaultFamily with the kernel default = %q, want rm", fam)
	}
	if n := testing.AllocsPerRun(20, func() { e.defaultFamily() }); n != 0 {
		t.Errorf(`defaultFamily with the kernel default allocates %v times, want 0`, n)
	}
	delete(e.eq, "familydefault")
	if fam := e.defaultFamily(); fam != "rm" {
		t.Errorf("defaultFamily with no \\familydefault entry = %q, want rm", fam)
	}
	if e.err != nil {
		t.Errorf(`defaultFamily with no \familydefault entry failed: %v`, e.err)
	}
	// The guard answers before any expansion: the unguarded path expands the name
	// into a token list and a string, the guarded one allocates nothing.
	if n := testing.AllocsPerRun(20, func() { e.defaultFamily() }); n != 0 {
		t.Errorf(`defaultFamily with no \familydefault entry allocates %v times: the guard does not answer first`, n)
	}
}
