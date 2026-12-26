package engine

import (
	"io"
	"strings"
	"testing"
)

// titleToks lexes s into the tokens a title can hold after bookmark expansion,
// where a conditional may have left a brace with no partner: \name is a control
// sequence, braces, $, ~ and space keep their categories, the rest is text.
func titleToks(s string) []tok {
	cats := map[rune]cat{'{': catBegin, '}': catEnd, '$': catMath, '~': catActive, ' ': catSpace}
	var toks []tok
	r := []rune(s)
	for i := 0; i < len(r); i++ {
		if r[i] == '\\' && i+1 < len(r) {
			j := i + 1
			for j+1 < len(r) && isASCIILetter(r[j]) && isASCIILetter(r[j+1]) {
				j++
			}
			toks = append(toks, tok{cs_: true, cs: string(r[i+1 : j+1])})
			i = j
			continue
		}
		c, ok := cats[r[i]]
		if !ok {
			c = catOther
			if isASCIILetter(r[i]) {
				c = catLetter
			}
		}
		toks = append(toks, chTok(r[i], c))
	}
	return toks
}

// A conditional can take away the brace that closed an \hspace argument, and the
// plain title is computed for every bookmark, sink or none.
func TestCompileUnclosedHSpaceInTitle(t *testing.T) {
	const src = `\documentclass{article}\begin{document}
\section{a\hspace{\iffalse}\fi}
\end{document}
`
	if _, err := CompileToPDF([]byte(src), Options{}, io.Discard); err != nil {
		t.Fatal(err)
	}
	got := structureEventsOf(t, src)
	wantEvents(t, got, []StructureEvent{{Kind: StructHeading, Level: 1, Number: "1", Text: "a"}})
}

// A group with no closing brace runs to the end of the list, as for the commands
// that drop their argument.
func TestPlainTitleUnclosedHSpace(t *testing.T) {
	e := New()
	for title, want := range map[string]string{
		`a\hspace{`:      "a",
		`a\hspace*{`:     "a",
		`a\hspace{1pt`:   "a",
		`a\hspace{{}`:    "a",
		`a\hspace{1pt}b`: "a b",
		`a\hspace{}b`:    "ab",
	} {
		if got := e.tokensToPlainText(titleToks(title)); got != want {
			t.Errorf("%q: got %q, want %q", title, got, want)
		}
	}
}

// With no brace the argument of \hspace and \vspace is the next token, as for any
// LaTeX macro of one argument (\HyPsd@hspace#1, hyperref.dtx).
func TestPlainTitleUnbracedSpaceArgument(t *testing.T) {
	e := New()
	for title, want := range map[string]string{
		`a\hspace`:        "a",
		`a\hspace*`:       "a",
		`a\hspace bc`:     "ac",
		`a\hspace* bc`:    "ac",
		`a\vspace bc`:     "ac",
		`a\hspace 1pt b`:  "a pt b",
		`a\hspace\fill b`: "a b",
	} {
		if got := e.tokensToPlainText(titleToks(title)); got != want {
			t.Errorf("%q: got %q, want %q", title, got, want)
		}
	}
}

func TestGroupBodyWithoutAGroup(t *testing.T) {
	toks := titleToks(`ab`)
	for j := 0; j <= len(toks); j++ {
		if got := groupBody(toks, j, skipOneGroup(toks, j)); got != nil {
			t.Errorf("at %d: got %#v, want nil for no group", j, got)
		}
	}
	braces := titleToks(`{}`)
	if got := groupBody(braces, 0, skipOneGroup(braces, 0)); got == nil || len(got) != 0 {
		t.Errorf("{}: got %#v, want an empty body that is not nil", got)
	}
}

func TestSplitClassNumberUnclosedGroup(t *testing.T) {
	e := New()
	for _, c := range []struct{ entry, title string }{
		{`\tocsection{S}{2}{`, ""},
		{`\tocsection{S}{2}{x`, "x"},
		{`\tocsection{S}{2}{{x}`, "{x}"},
		{`\tocsection{S}{2}{x}`, "x"},
	} {
		number, title, lead, ok := e.splitClassNumber("section", titleToks(c.entry))
		if !ok || e.toksToString(number) != "2" || e.toksToString(title) != c.title || lead != "S 2. " {
			t.Errorf("%q: got %v, %q, %q, %v", c.entry, number, e.toksToString(title), lead, ok)
		}
	}
	// An earlier group that never closes takes the later ones with it.
	if _, _, _, ok := e.splitClassNumber("section", titleToks(`\tocsection{S}{2{x}`)); ok {
		t.Error("two groups were split as three")
	}
}

// The units TeX refuses are text (tex.web §456, §459, §461). The math renderer
// refuses these documents, so the title is rendered directly.
func TestPlainTitleRefusedMathUnits(t *testing.T) {
	e := New()
	for title, want := range map[string]string{
		`a$\mkern 9pt b$`:           "apt b",
		`a$\mkern 9em b$`:           "aem b",
		`a$\mkern 1fil b$`:          "afil b",
		`a$\mkern 2truemu b$`:       "atruemu b",
		`a$\mskip 3em b$`:           "a em b",
		`a$\mskip 1mu plus 1fil b$`: "a b",
		`a$\mskip 1mu plus 1pt b$`:  "a pt b",
	} {
		if got := e.tokensToPlainText(titleToks(title)); got != want {
			t.Errorf("%q: got %q, want %q", title, got, want)
		}
	}
}

// FuzzPlainTitle runs the bookmark rendering of a title over any token list,
// balanced or not.
func FuzzPlainTitle(f *testing.F) {
	for _, s := range []string{
		`a\hspace{`, `\tocsection{S}{2}{`, `a\thepart\hspace{1em}b`, `\kern1pt plus 2pt`,
		`\hskip -.5\dimen`, `$\mkern3mu\mskip$`, `\'{`, `\char"`, `\thanks{`,
	} {
		f.Add(s)
	}
	e := New()
	f.Fuzz(func(t *testing.T, s string) {
		if len(s) > 4096 {
			return
		}
		toks := titleToks(s)
		if got := e.tokensToPlainText(toks); strings.Contains(got, "  ") {
			t.Errorf("%q: uncollapsed space in %q", s, got)
		}
		e.splitClassNumber("section", toks)
		e.splitClassNumber("part", toks)
	})
}
