// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// pageWords returns the words of each page, in document order.
func pageWords(t *testing.T, src string) []string {
	t.Helper()
	pages, err := CompileToSVGPages([]byte(src), Options{})
	if err != nil {
		t.Fatal(err)
	}
	tspan := regexp.MustCompile(`>([^<>]*)</tspan>`)
	out := make([]string, len(pages))
	for i, p := range pages {
		var words []string
		for _, m := range tspan.FindAllStringSubmatch(p, -1) {
			words = append(words, strings.TrimSpace(m[1]))
		}
		out[i] = strings.Join(words, " ")
	}
	return out
}

// latex.ltx's \MakeUppercase leaves maths and the arguments of \label, \ref and
// \cite alone. A heading style ending in it receives the whole title, so the keys
// written there must survive.
func TestACaseChangingHeadingStyleLeavesKeysAndMathsAlone(t *testing.T) {
	for _, style := range []string{`\MakeUppercase`, `\MakeTextUppercase`, `\MakeLowercase`} {
		for name, level := range map[string]string{
			"display": `{section}{1}{\z@}{12pt}{6pt}`,
			"run-in":  `{section}{1}{\z@}{12pt}{-6pt}`,
		} {
			t.Run(style+" "+name, func(t *testing.T) {
				got := strings.Join(pageWords(t, `\documentclass{article}\makeatletter
\renewcommand\section{\@startsection`+level+`{\normalfont`+style+`}}
\makeatother\begin{document}
\section{Label Title\label{sec:In}}
Body three, see \ref{sec:In} and \ref{sec:Out}.

\section{See \ref{sec:Out} and \cite[Page Two]{Abc} and \cite{Abc}}\label{sec:Out}
More words.

\section{Math $X+y$ and \(Z+w\) and \ensuremath{Q+r} End}
\begin{thebibliography}{9}
\bibitem{Abc} A book.
\end{thebibliography}
\end{document}
`), " ")
				if strings.Contains(got, "?") {
					t.Errorf("a reference is unresolved: %q", got)
				}
				shift := strings.ToUpper
				if style == `\MakeLowercase` {
					shift = strings.ToLower
				}
				// The words change; the note of a \cite and the maths do not.
				for _, want := range []string{shift("Label Title"), "Page Two", "X", "Z", "Q", "y", "w", "r", shift("End")} {
					if !strings.Contains(got, want) {
						t.Errorf("the page has no %q: %q", want, got)
					}
				}
			})
		}
	}
}

// The same holds for hyperref's references and for \titleformat*.
func TestACaseChangingTitleformatLeavesHyperrefKeysAlone(t *testing.T) {
	got := strings.Join(pageWords(t, `\documentclass{article}\usepackage{hyperref}\usepackage{titlesec}
\titleformat*{\section}{\normalfont\MakeUppercase}
\begin{document}
\section{Target Name}\label{sec:In}
\section{By \autoref{sec:In} and \nameref{sec:In} and \ref*{sec:In} end}
\end{document}
`), " ")
	if strings.Contains(got, "?") || !strings.Contains(got, "Target Name") || !strings.Contains(got, "END") {
		t.Errorf("a key was case-changed: %q", got)
	}
}

// The arguments left alone are a star, any notes and one group or token.
func TestSkipArguments(t *testing.T) {
	chars := func(s string) []tok {
		var out []tok
		for _, r := range s {
			c := catOther
			switch r {
			case '{':
				c = catBegin
			case '}':
				c = catEnd
			case ' ':
				c = catSpace
			}
			out = append(out, tok{ch: r, cat: c})
		}
		return out
	}
	for _, c := range []struct{ in, rest string }{
		{`{k}x`, `x`},
		{`{a{b}c}x`, `x`},
		{`*{k}x`, `x`},
		{` [p] [q] {k}x`, `x`},
		{`[{]}a]{k}x`, `x`},
		{`kx`, `x`},
		{`[p`, ``},
		{`{k`, ``},
		{``, ``},
	} {
		g := chars(c.in)
		i := min(skipArguments(g, 0), len(g))
		var rest strings.Builder
		for _, x := range g[i:] {
			rest.WriteRune(x.ch)
		}
		if rest.String() != c.rest {
			t.Errorf("%q: left %q, want %q", c.in, rest.String(), c.rest)
		}
	}
}

// With \pagestyle{headings} the contents heading carries \@mkboth inside its
// title. The mark is robust in latex.ltx: it must not be expanded by the case
// change, which printed the contents name three times and lost the running head.
func TestACaseChangingHeadingStyleLeavesTheMarkAlone(t *testing.T) {
	got := strings.Join(pageWords(t, `\documentclass{article}\makeatletter
\renewcommand\section{\@startsection{section}{1}{\z@}{12pt}{6pt}{\normalfont\MakeUppercase}}
\makeatother\pagestyle{headings}\begin{document}
\tableofcontents
\section{Intro}Body.
\end{document}
`), " ")
	if n := strings.Count(got, "CONTENTS"); n != 2 {
		t.Errorf("CONTENTS appears %d times, want the heading and the running head: %q", n, got)
	}
}

// latex.ltx \@xsect ends the style group with \par before \nobreak, so a style
// that boxes the title cannot be parted from the text that follows.
func TestABoxedHeadingStaysWithItsText(t *testing.T) {
	for skip := 420; skip <= 560; skip += 5 {
		pages := pageWords(t, `\documentclass{article}\makeatletter
\renewcommand\section{\@startsection{section}{1}{\z@}{12pt}{6pt}{\normalfont\fbox}}
\makeatother\begin{document}
Top.

\vspace*{`+strconv.Itoa(skip)+`pt}
\section{Boxed}
Text one.\\ Text two.\\ Text three.
\end{document}
`)
		for i, p := range pages {
			if strings.Contains(p, "Boxed") && !strings.Contains(p, "Text") {
				t.Errorf("skip %dpt: page %d of %d ends on the heading: %q", skip, i+1, len(pages), pages)
			}
		}
	}
}

// \uppercase changes every character token of the group it takes, and a counter
// or section name spelled there is one. The title sits behind \@gxttl so that the
// name in it survives: spelled out, titlesec's before-code was looked up as
// @tsbc@SECTION and dropped.
func TestAnUppercaseTitleformatKeepsItsBeforeCode(t *testing.T) {
	for name, tc := range map[string]struct{ setup, heading string }{
		"numbered":   {"", `\section{Title}`},
		"unnumbered": {`\setcounter{secnumdepth}{0}`, `\section{Title}`},
		"starred":    {"", `\section*{Title}`},
	} {
		t.Run(name, func(t *testing.T) {
			got := strings.Join(pageWords(t, `\documentclass{article}\usepackage{titlesec}
\def\wrap#1{Pre #1 Post}
\titleformat{\section}{\normalfont\uppercase}{\thesection}{1em}{\wrap}
`+tc.setup+`\begin{document}
`+tc.heading+`
Body.
\end{document}
`), " ")
			for _, want := range []string{"Pre", "TITLE", "Post"} {
				if !strings.Contains(got, want) {
					t.Errorf("%q is missing from %q", want, got)
				}
			}
		})
	}
}

// Without a {group} there is nothing to change the case of, and the primitive
// takes no more than the token it looked at.
func TestACaseChangeWithoutAGroupLeavesWhatFollows(t *testing.T) {
	got := strings.Join(pageWords(t, `\documentclass{article}\makeatletter\begin{document}
{\gotex@textuppercase x tail} after
\end{document}
`), " ")
	if !strings.Contains(got, "tail") || !strings.Contains(got, "after") {
		t.Errorf("the text after the primitive changed: %q", got)
	}
}

// \MakeTextUppercase is textcase.sty's, and the package may be the one loaded.
func TestTheTextcasePackageLeavesAHeadingsKeysAlone(t *testing.T) {
	got := strings.Join(pageWords(t, `\documentclass{article}\usepackage{textcase}\makeatletter
\renewcommand\section{\@startsection{section}{1}{\z@}{12pt}{6pt}{\normalfont\MakeTextUppercase}}
\makeatother\begin{document}
\section{Intro $x+y$\label{sec:In}}
See \ref{sec:In}.
\end{document}
`), " ")
	if strings.Contains(got, "?") || !strings.Contains(got, "INTRO") || strings.Contains(got, "X") {
		t.Errorf("got %q", got)
	}
}

// A control sequence is not a brace, whatever its category field holds: the rule
// TestUnreadCountsOnlyRealBraces pins for alignments.
func TestBraceStepCountsOnlyRealBraces(t *testing.T) {
	for _, c := range []cat{catBegin, catEnd} {
		if d := braceStep(tok{cs_: true, cs: "x", cat: c}); d != 0 {
			t.Errorf("a control sequence of category %d moved the depth by %d", c, d)
		}
	}
}
