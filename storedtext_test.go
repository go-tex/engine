package engine

import (
	"strings"
	"testing"
)

// The spacing commands are robust in latex.ltx, so a stored text keeps their
// name and typesets them where it is used. None of the engine's internals, and no
// command name, may reach the page through any of the stored texts.
func TestSpacingCommandsInStoredText(t *testing.T) {
	leaks := []string{`\`, "kern", "gotex", "leavevmode", "hskip", "em1", ".16667", "thinspace", "THINSPACE"}
	for _, c := range []struct{ name, src, want string }{
		{"ref and equation tag", `\def\theequation{S\,1}\begin{equation}x\label{a}\end{equation}see \ref{a} end`, "seeS1"},
		{"eqref", `\def\theequation{S\thinspace 1}\begin{equation}x\label{a}\end{equation}see \eqref{a} end`, "see(S1)"},
		{"autoref", `\def\thesection{S\;1}\section{T}\label{a}see \autoref{a} end`, "seesectionS1"},
		{"cref name", `\crefname{section}{Sec\!}{Secs}\section{T}\label{a}see \cref{a} end`, "seeSec1"},
		{"cref other case", `\crefname{section}{sec\thinspace x}{secs}\section{T}\label{a}see \Cref{a} end`, "seeSECX1"},
		{"cref format", `\def\thesection{S\:1}\crefformat{section}{Part #2#1#3}\section{T}\label{a}see \cref{a} end`, "seePartS1"},
		{"nameref", `\section{Alpha\,Beta}\label{a}see \nameref{a} end`, "seeAlphaBeta"},
		{"cite", `\begin{thebibliography}{1}\bibitem[K\,L]{a} t\end{thebibliography}see \cite[p.\,5]{a} end`, "see[1,p.5]"},
		{"contents", `\section{Alpha\, Beta}\tableofcontents`, "AlphaBeta"},
		{"list of figures", `\begin{figure}\caption{Alpha\enspace Beta}\end{figure}\listoffigures`, "AlphaBeta"},
		{"formula", `$\def\x{a\thinspace b\negthinspace c\enspace d}\x$ end`, "end"},
	} {
		e := newTypedRefEngine()
		if _, err := e.Run(`\hsize=300pt ` + c.src); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		got := pageText(e)
		if !strings.Contains(got, c.want) {
			t.Errorf("%s: %q not in %q", c.name, c.want, got)
		}
		for _, l := range leaks {
			if strings.Contains(got, l) {
				t.Errorf("%s: %q reached the page: %q", c.name, l, got)
			}
		}
	}
}

// A number set from a stored string keeps the width of the command in it: a thin
// space is a positive kern, a negative one is not a space to a reader.
func TestStoredSpaceKern(t *testing.T) {
	for _, c := range []struct {
		name  string
		width int
		space bool
	}{
		{"enspace", 5 * unity, true},
		{"!", -109228, false},
	} {
		if got := storedSpaceKern(c.name, 10); got.width != c.width || got.space != c.space {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
}

// The outline and the contents keep the space the source wrote after the command.
func TestSpacingCommandInATitle(t *testing.T) {
	e := newTypedRefEngine()
	if _, err := e.Run(`\hsize=300pt \section{Alpha\, Beta\enspace G}`); err != nil {
		t.Fatal(err)
	}
	if got := e.tocEntries[0].title; got != `Alpha\, Beta\enspace G` {
		t.Errorf("stored title = %q", got)
	}
	if got := e.tocEntries[0].bookmarkTitle(); got != "Alpha Beta G" {
		t.Errorf("outline title = %q", got)
	}
}

func TestStoredSpacingLeavesOtherCharactersAlone(t *testing.T) {
	for _, s := range []string{`a\b`, `a\\,b`, `a\`, `\thinspac`, `\thinspacex`} {
		got := storedSpacing(otherToks(s))
		for _, tk := range got {
			if tk.cs_ {
				t.Errorf("%q: read a command %q", s, tk.cs)
			}
		}
		if len(got) != len([]rune(s)) {
			t.Errorf("%q: %d tokens", s, len(got))
		}
	}
}
