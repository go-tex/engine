package engine

import (
	"strings"
	"testing"
)

// Expected values below were read from pdflatex (TeX Live, article class, with
// hyperref and caption) on this input:
//
//	\section[Short \label{s1} S]{Long \label{s2} L}
//	\begin{figure}\caption[Short \label{d} D]{Long \label{e} E}\end{figure}
//	\captionof{figure}[CapShort]{CapLong \label{g}}
//
// .toc    \contentsline {section}{\numberline {1}Short S}{1}{section.1}
// .lof    \contentsline {figure}{\numberline {1}{\ignorespaces Short D}}{1}{...}
//
//	\contentsline {figure}{\numberline {2}{\ignorespaces CapShort}}{1}{...}
//
// .aux    \newlabel{e}{{1}{1}{Short  D}{figure.caption.3}{}}   (nameref = Short)
//
//	\newlabel{s2}{{1}{1}{Short  S}{section.1}{}}
//	\newlabel{g}{{2}{1}{CapShort}{figure.2}{}}
//
// and \ref{s1}, \ref{d} undefined: a \label in the short text is not defined, it
// is dropped (\label is not protected, and writes nothing there).
func TestLabelInShortTextIsDropped(t *testing.T) {
	const fig = `\makeatletter\def\@captype{figure}\makeatother`
	for _, tc := range []struct {
		name, body, want string
		names            map[string]string // \label -> \nameref text
		undefined        []string
	}{
		{"caption short and long labels",
			fig + `\caption[Short \label{d} D]{Long \label{e} E}\listoffigures`,
			"Figure1:LongEListofFigures1ShortD1",
			map[string]string{"e": "Short D"}, []string{"d"}},
		{"caption label in the only text",
			fig + `\caption{Long \label{d} D}\listoffigures`,
			"Figure1:LongDListofFigures1LongD1",
			map[string]string{"d": "Long D"}, nil},
		{"captionof with a short title",
			`\captionof{figure}[CapShort]{CapLong \label{g}}\listoffigures`,
			"Figure1:CapLongListofFigures1CapShort1",
			map[string]string{"g": "CapShort"}, nil},
		{"captionof without one",
			`\captionof{figure}{CapLong \label{g}}\listoffigures`,
			"Figure1:CapLongListofFigures1CapLong1",
			map[string]string{"g": "CapLong"}, nil},
		{"section label in the title",
			`\section{Long \label{d} D}\tableofcontents`,
			"1LongDContents1LongD1",
			nil, nil},
	} {
		// Strict: the undefined \gotex that the label's expansion left in the list
		// was an error here.
		e, err := compile([]byte(`\documentclass{article}\begin{document}`+tc.body+`\end{document}`), Options{})
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if got := mvlText(e.mvl); got != tc.want {
			t.Errorf("%s: page text %q, want %q", tc.name, got, tc.want)
		}
		for k, want := range tc.names {
			if got := strings.Join(strings.Fields(e.refNames[k]), " "); got != want {
				t.Errorf("%s: \\nameref{%s} = %q, want %q", tc.name, k, got, want)
			}
		}
		for _, k := range tc.undefined {
			if _, ok := e.labels[k]; ok {
				t.Errorf("%s: label %q is defined; pdflatex drops it", tc.name, k)
			}
		}
	}
}
