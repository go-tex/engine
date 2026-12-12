// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import "testing"

// A size command changes the size and nothing else: \small keeps the family, the
// series and the shape in force (latex.ltx \@setfontsize is \fontsize{..}{..}
// \selectfont, and \selectfont reads \f@family, \f@series and \f@shape back).
// The kernel's own \tiny…\Huge, the ones a class with no size table keeps, went
// through \gotexsize, which rebuilt the \normalsize ROMAN face at the new size:
// \sffamily\small set its text in lmroman9, and every size switch of a sans
// document fell back to the roman (found while fixing go-tex/engine#976).
func TestKernelSizeKeepsTheFamily(t *testing.T) {
	faceOf := func(body string) (string, float64) {
		t.Helper()
		e, err := buildEngine(Options{Lenient: true}, true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.Run(`\noindent ` + body + `\par`); err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		c, ok := glyphOf(e.mvl, 'X')
		if !ok {
			t.Fatalf("%s: no glyph X was set", body)
		}
		f, ok := c.face.(*OpenTypeFont)
		if !ok {
			t.Fatalf("%s: X was set in %T, not a Latin Modern face", body, c.face)
		}
		return f.fileName, f.sizePt()
	}
	for _, tc := range []struct {
		body, want string
		pt         float64
	}{
		{`\sffamily\small X`, "lmsans9-regular", 9},
		{`\sffamily\large X`, "lmsans12-regular", 12},
		{`\sffamily\small\normalsize X`, "lmsans10-regular", 10},
		{`\ttfamily\small X`, "lmmono9-regular", 9},
		{`\bfseries\small X`, "lmroman9-bold", 9},
		{`\itshape\large X`, "lmroman12-italic", 12},
		// The control: the roman is still the roman.
		{`\small X`, "lmroman9-regular", 9},
	} {
		name, pt := faceOf(tc.body)
		if name != tc.want || pt != tc.pt {
			t.Errorf("%s: X set in %s at %gpt, want %s at %gpt", tc.body, name, pt, tc.want, tc.pt)
		}
	}
}

// A footnote is set in the document's normal face at \footnotesize, whatever face
// surrounds its mark: latex.ltx's \@footnotetext is \reset@font\footnotesize. The
// note's own \footnotesize used to hide a missing \reset@font by rebuilding the
// roman; once a size command kept the current face, {\itshape a\footnote{X}} set
// its note in lmroman8-italic (review of #1008).
//
// And a size command after \nullfont puts the roman back, as \selectfont does:
// \nullfont cannot rescale, and keeping it set nothing at all.
func TestSizeCommandFaceResets(t *testing.T) {
	faceOf := func(body string) string {
		t.Helper()
		e, err := buildEngine(Options{Lenient: true}, true)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.Run(`\noindent ` + body + `\par`); err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		c, ok := glyphOf(e.mvl, 'X')
		if !ok {
			t.Fatalf("%s: no glyph X was set", body)
		}
		f, ok := c.face.(*OpenTypeFont)
		if !ok {
			t.Fatalf("%s: X was set in %T, not a Latin Modern face", body, c.face)
		}
		return f.fileName
	}
	for _, tc := range []struct{ body, want string }{
		{`{\itshape a\footnote{X}}`, "lmroman8-regular"},
		{`{\itshape a\footnote{\itshape X}}`, "lmroman8-italic"},
		{`{\bfseries a\footnote{X}}`, "lmroman8-regular"},
		{`{\sffamily a\footnote{X}}`, "lmroman8-regular"},
		{`{\nullfont\small X}`, "lmroman9-regular"},
		{`{\nullfont\normalsize X}`, "lmroman10-regular"},
		{`{\catcode64=11 \nullfont\gotex@fontsizeat{12}X}`, "lmroman12-regular"},
	} {
		if got := faceOf(tc.body); got != tc.want {
			t.Errorf("%s: X set in %s, want %s", tc.body, got, tc.want)
		}
	}
}

// With no current face yet, \gotexsize scales the base one, as it always did:
// a size switch is not dropped because nothing has been selected.
func TestKernelSizeWithNoCurrentFace(t *testing.T) {
	e := New()
	e.LoadLaTeX()
	e.SetFont(scaleMock{pt: 10})
	e.curFont = nil
	if _, err := e.Run(`\gotexsize1200\relax`); err != nil {
		t.Fatal(err)
	}
	if e.curFont == nil || e.curFont.sizePt() != 12 {
		t.Errorf("\\gotexsize1200 with no current face: %v, want the base at 12pt", e.curFont)
	}
}

// glyphOf is the first charNode for ch in a node list, looking inside boxes.
func glyphOf(list []node, ch rune) (charNode, bool) {
	for _, n := range list {
		switch v := n.(type) {
		case charNode:
			if v.ch == ch {
				return v, true
			}
		case *boxNode:
			if c, ok := glyphOf(v.list, ch); ok {
				return c, true
			}
		case footnoteNode:
			if v.body != nil {
				if c, ok := glyphOf(v.body.list, ch); ok {
					return c, true
				}
			}
		}
	}
	return charNode{}, false
}
