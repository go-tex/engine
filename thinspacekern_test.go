// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// The reference sets \, \: \; \! and \enspace in text as a KERN whose amount is
// terminated (latex.ltx, \tmspace and \enspace). The engine had an unterminated
// \hskip, whose scan of the unit took the optional space behind it: the space the
// document wrote after \, was lost, and a following "plus" was read as stretch.
func TestSpacingMacrosLeaveWhatFollows(t *testing.T) {
	e, err := buildEngine(Options{}, true)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ name, with, without string }{
		{`\, space`, `a\, b`, `a\,b`},
		{`\: space`, `a\: b`, `a\:b`},
		{`\; space`, `a\; b`, `a\;b`},
		{`\! space`, `a\! b`, `a\!b`},
	}
	if _, err := e.Run(`\setbox0=\hbox{a b}\setbox1=\hbox{ab}`); err != nil {
		t.Fatal(err)
	}
	space := e.box[0].width - e.box[1].width
	for _, c := range cases {
		if _, err := e.Run(`\setbox0=\hbox{` + c.with + `}\setbox1=\hbox{` + c.without + `}`); err != nil {
			t.Fatal(err)
		}
		if got := e.box[0].width - e.box[1].width; got != space {
			t.Errorf("%s: the space after it adds %d sp, want %d", c.name, got, space)
		}
	}
	for _, name := range []string{`\,`, `\:`, `\;`, `\!`, `\thinspace`, `\negthinspace`, `\enspace`} {
		gap := ""
		if len(name) > 2 { // a control word needs a space before a letter
			gap = " "
		}
		if _, err := e.Run(`\setbox0=\hbox{` + name + gap + `plus 1pt}\setbox1=\hbox{` + name + `\relax plus 1pt}`); err != nil {
			t.Fatal(err)
		}
		if got, want := e.box[0].width, e.box[1].width; got != want {
			t.Errorf("%s: the words behind it make %d sp, want %d", name, got, want)
		}
	}
}

// \kern in vertical mode is a vertical kern, so each of them starts a paragraph
// first, as the reference's \leavevmode@ifvmode does.
func TestSpacingMacrosStartAParagraph(t *testing.T) {
	for _, name := range []string{`\,`, `\:`, `\;`, `\!`, `\thinspace`, `\negthinspace`, `\enspace`} {
		e, err := buildEngine(Options{}, true)
		if err != nil {
			t.Fatal(err)
		}
		out, err := e.Run(`\par` + name + `\message{[\ifhmode H\else V\fi]}`)
		if err != nil {
			t.Fatal(err)
		}
		if got := trimNL(out); got != "[H]" {
			t.Errorf("%s at the start of a paragraph: %s, want [H]", name, got)
		}
	}
}

// The glue these were told the selectable text layer about a space; the kern
// still does, so a heading "1.1.\enspace A" is not copied out as "1.1.A". The
// negative one, and a bare \kern, are not spaces.
func TestSpacingMacrosStaySpacesInTheTextLayer(t *testing.T) {
	for macro, want := range map[string]bool{
		`\,`: true, `\thinspace `: true, `\:`: true, `\;`: true, `\enspace `: true,
		`\!`: false, `\kern.5em `: false,
	} {
		pages, err := CompileToSVGPages([]byte(`\documentclass{article}\begin{document}left`+
			macro+`right\end{document}`), Options{})
		if err != nil {
			t.Fatalf("%s: %v", macro, err)
		}
		if got := !strings.Contains(pages[0], "leftright"); got != want {
			t.Errorf("%s: the text layer separates the two words = %v, want %v", macro, got, want)
		}
	}
}

// \gotexspacekern with nothing before it, a document's own to write, marks
// nothing and is not an error.
func TestSpaceKernMarkOnAnEmptyList(t *testing.T) {
	// A box just opened holds an empty list.
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("\\gotexspacekern on an empty list: %v", r)
		}
	}()
	_, err := CompileToSVGPages([]byte(`\documentclass{article}\begin{document}`+
		`\hbox{\gotexspacekern}\vbox{\gotexspacekern}text\end{document}`), Options{})
	if err != nil {
		t.Fatal(err)
	}
}
