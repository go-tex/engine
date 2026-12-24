// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"io"
	"reflect"
	"strings"
	"testing"
)

// structureEventsOf compiles src with a recording sink.
func structureEventsOf(t *testing.T, src string) []StructureEvent {
	t.Helper()
	sink := &recordingSink{}
	if _, err := CompileToPDF([]byte(src), Options{Structure: sink}, io.Discard); err != nil {
		t.Fatal(err)
	}
	return sink.got
}

func wantEvents(t *testing.T, got, want []StructureEvent) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("events:\n got %+v\nwant %+v", got, want)
	}
}

// amsart's \toc<name>{Name}{number}{title} is split only when all three groups
// are there; a shorter one is left as it is. Declared first: a compile test that
// meets a short entry would otherwise take the run down before this one says why.
func TestStructureShortClassEntry(t *testing.T) {
	e := New()
	group := func(b *tocTokens, s string) {
		b.begin()
		b.ts = append(b.ts, chTok(rune(s[0]), catLetter))
		b.end()
	}
	for groups := 0; groups <= 3; groups++ {
		b := &tocTokens{e: e}
		b.cs("tocsection")
		for _, s := range []string{"S", "2", "x"}[:groups] {
			group(b, s)
		}
		func() {
			defer func() {
				if recover() != nil {
					t.Errorf("%d groups: the split did not refuse a short entry", groups)
				}
			}()
			number, title, ok := e.splitClassNumber("section", b.ts)
			switch {
			case groups < 3 && (ok || number != nil || title != nil):
				t.Errorf("%d groups: split into %v, %v", groups, number, title)
			case groups == 3 && (!ok || e.toksToString(number) != "2" || e.toksToString(title) != "x"):
				t.Errorf("3 groups: got %v, %v, %v", number, title, ok)
			}
		}()
	}
}

// natbib redefines every cite command (natbib.sty, \citep, \citet, \citenum,
// \citeauthor, \nocite), so none reaches the engine's own primitives. All of them
// write \citation to the .aux, as BibTeX requires (\NAT@sort@cites, \nocite).
func TestStructureNatbibCitations(t *testing.T) {
	got := structureEventsOf(t, `\documentclass{article}
\usepackage{natbib}
\begin{document}
\citep{a,b} \citet{c} \cite{d} \citenum{e} \citeauthor{f} \nocite{g,h} \nocite{*}
\begin{thebibliography}{9}\bibitem[A(2001)]{a}x\end{thebibliography}
\end{document}
`)
	cite := func(k ...string) StructureEvent { return StructureEvent{Kind: StructCite, Keys: k} }
	no := func(k string) StructureEvent {
		return StructureEvent{Kind: StructCite, Keys: []string{k}, Nocite: true}
	}
	wantEvents(t, got, []StructureEvent{cite("a", "b"), cite("c"), cite("d"), cite("e"), cite("f"), no("g"), no("h"), no("*")})
}

// amsart hands the contents list \tocsection{name}{number}{title} (amsart.cls,
// \@tocwriteb) and article's \@part hands it \thepart\hspace{1em}title
// (classes.dtx). The number and the title are separated, and the 1em of \quad and
// \hspace is a space, not text (hyperref.sty, \HyPsd@tocsection, \HyPsd@hspace,
// \HyPsd@AfterSkipRemove).
func TestStructureClassNumberedEntries(t *testing.T) {
	head := func(level int, n, text string) StructureEvent {
		return StructureEvent{Kind: StructHeading, Level: level, Number: n, Text: text}
	}
	wantEvents(t, structureEventsOf(t, `\documentclass{amsart}
\begin{document}
\part{P title}
\section{Intro}\subsection{Sub}\subsubsection{Deep\quad er}
\section*{Thanks}
\end{document}
`), []StructureEvent{head(-1, "1", "P title"), head(1, "1", "Intro"), head(2, "1.1", "Sub"), head(3, "1.1.1", "Deep er"), head(1, "", "Thanks")})

	for _, class := range []string{"article", "report", "book"} {
		t.Run(class, func(t *testing.T) {
			wantEvents(t, structureEventsOf(t, `\documentclass{`+class+`}
\begin{document}
\part{P title}
\end{document}
`), []StructureEvent{head(-1, "I", "P title")})
		})
	}
}

// Only \thepart in front of \hspace{1em} is a part's number.
func TestStructureHandWrittenPartSpace(t *testing.T) {
	wantEvents(t, structureEventsOf(t, `\documentclass{article}
\begin{document}
\part*{x}
\addcontentsline{toc}{part}{Front\hspace{1em}Matter}
\end{document}
`), []StructureEvent{{Kind: StructHeading, Level: -1, Text: "Front Matter"}})
}

// The glue and dimension that follow a skip or a kern are not text.
func TestPlainTitleSkipsDimensions(t *testing.T) {
	got := structureEventsOf(t, `\documentclass{article}
\newdimen\mydim \mydim=5pt
\begin{document}
\section{a\hskip 1.5em plus 2pt minus -1pt b\kern-.1em c\hskip\mydim d\vspace{2pt}e\hspace*{3pt}f\vskip 1fil g\hskip -2true mm $h\mkern 3mu\mskip 3mu i$}
\end{document}
`)
	wantEvents(t, got, []StructureEvent{{Kind: StructHeading, Level: 1, Number: "1", Text: "a bc de fgh i"}})
}

// A factor of a register is one dimension, and an entry command short of its
// three groups is read as ordinary text.
func TestStructureOddEntries(t *testing.T) {
	wantEvents(t, structureEventsOf(t, `\documentclass{article}
\newdimen\mydim \mydim=5pt
\begin{document}
\section{a\kern.5\mydim b}
\addcontentsline{toc}{section}{\tocsection{x}}
\end{document}
`), []StructureEvent{
		{Kind: StructHeading, Level: 1, Number: "1", Text: "ab"},
		{Kind: StructHeading, Level: 1, Text: "x"},
	})
}

// Each kind has its own name, the one a test failure prints.
func TestStructureKindNames(t *testing.T) {
	for kind, want := range map[StructureKind]string{
		StructHeading: "heading",
		StructCaption: "caption",
		StructCite:    "cite",
		0:             "unknown",
	} {
		if got := kind.String(); got != want {
			t.Errorf("StructureKind(%d) = %q, want %q", kind, got, want)
		}
	}
}

// With no sink a contents list is queued as it stands: nothing to mute.
func TestStructureContentsNotWrappedWithoutSink(t *testing.T) {
	e := New()
	e.pushContents(tocTokens{e: e, ts: []tok{csTok("relax")}})
	got := e.lists[len(e.lists)-1]
	if len(got) != 1 || got[0].cs != "relax" {
		t.Errorf("queued %d tokens (%v), want the one given", len(got), got)
	}
}

// A citation of no key is not an event.
func TestStructureNoKeysNoEvent(t *testing.T) {
	sink := &recordingSink{}
	e := New()
	e.structure, e.structureDirect = sink, true
	e.emitCiteStructure(nil)
	wantEvents(t, sink.got, nil)
}

// A contents list sets the stored titles again; that is not a second occurrence.
func TestStructureContentsListsRaiseNothing(t *testing.T) {
	cite := func(k string) StructureEvent { return StructureEvent{Kind: StructCite, Keys: []string{k}} }
	for _, pkg := range []string{"", `\usepackage{natbib}`} {
		got := structureEventsOf(t, `\documentclass{article}
`+pkg+`
\begin{document}
\tableofcontents \listoffigures \listoftables
\section{Work of \cite{k}}
\begin{figure}\caption{By \cite{f}}\end{figure}
\begin{table}\caption{By \cite{t}}\end{table}
\cite{after}
\end{document}
`)
		var keys []StructureEvent
		for _, ev := range got {
			if ev.Kind == StructCite {
				keys = append(keys, ev)
			}
		}
		wantEvents(t, keys, []StructureEvent{cite("k"), cite("f"), cite("t"), cite("after")})
	}
}

// The buffer is bounded: a loop over \nocite is refused rather than held.
func TestStructureBufferBounded(t *testing.T) {
	saved := maxStructureBytes
	defer func() { maxStructureBytes = saved }()
	maxStructureBytes = 4096
	sink := &recordingSink{}
	_, err := CompileToPDF([]byte(`\documentclass{article}
\begin{document}
x\newcount\n
\loop\nocite{alpha,beta,gamma}\advance\n1 \ifnum\n<1000 \repeat
\end{document}
`), Options{Structure: sink}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "capacity exceeded: the structure export") {
		t.Fatalf("err = %v, want a capacity refusal", err)
	}
	if len(sink.got) != 0 {
		t.Errorf("a refused compile delivered %d events", len(sink.got))
	}
}

// NewDocument has no passes: a document run through it reaches the sink as each
// citation is raised. It is plain TeX, so citations are all there is to raise.
func TestStructureNewDocumentRun(t *testing.T) {
	sink := &recordingSink{}
	e, err := NewDocument(Options{Structure: sink})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Run(`See \cite{a}. \nocite{b} \bye`); err != nil {
		t.Fatal(err)
	}
	wantEvents(t, sink.got, []StructureEvent{
		{Kind: StructCite, Keys: []string{"a"}},
		{Kind: StructCite, Keys: []string{"b"}, Nocite: true},
	})
	if len(e.structureEvents) != 0 {
		t.Errorf("buffered %d events", len(e.structureEvents))
	}
}
