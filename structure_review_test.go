// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"bytes"
	"io"
	"reflect"
	"regexp"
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
			number, title, lead, ok := e.splitClassNumber("section", b.ts)
			switch {
			case groups < 3 && (ok || number != nil || title != nil || lead != ""):
				t.Errorf("%d groups: split into %v, %v, %q", groups, number, title, lead)
			case groups == 3 && (!ok || e.toksToString(number) != "2" || e.toksToString(title) != "x" || lead != "S 2. "):
				t.Errorf("3 groups: got %v, %v, %q, %v", number, title, lead, ok)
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

var outlineTitle = regexp.MustCompile(`/Title *[(<][^\r\n]*`)

// The bookmark keeps the number hyperref keeps: \HyPsd@tocsection writes
// "<name> <number>. <title>" for an amsart entry, and \@part's \hspace{1em}
// becomes a space after \thepart. The structure event holds the title alone.
func TestStructureClassNumberInBookmark(t *testing.T) {
	const amsart = `\documentclass{amsart}\begin{document}\part{P title}\section{Intro}\subsection{Sub}\section*{Thanks}\end{document}`
	var pdf bytes.Buffer
	if _, err := CompileToPDF([]byte(amsart), Options{}, &pdf); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"(1. Intro)", "(1.1. Sub)", "(Thanks)"} {
		if !strings.Contains(pdf.String(), "/Title "+want) {
			t.Errorf("no bookmark %s; outline %q", want, outlineTitle.FindAllString(pdf.String(), -1))
		}
	}
	// A \part (level -1) is not in the PDF outline, which starts at level 1, so
	// its bookmark string is checked on the recorded entry.
	for src, want := range map[string]string{
		amsart: "Part 1. P title",
		`\documentclass{article}\begin{document}\part{P title}\end{document}`: "I P title",
	} {
		e := robustToc(t, src)
		if len(e.tocEntries) == 0 {
			t.Fatalf("%s: no entry", src)
		}
		if got := e.tocEntries[0].bookmarkTitle(); got != want {
			t.Errorf("%s: bookmark %q, want %q", src, got, want)
		}
	}
}

// hyperref's threshold for \hskip and \kern is 1ex (4.3pt at 10pt), while any
// positive \hspace is a space. A kern takes no stretch or shrink, so "plus" and
// "minus" after it are text. So is a unit TeX refuses there, with the number read
// in pt (§459): "mu" outside \mkern and \mskip, "fil" in a kern or in the width
// of a glue. \mkern and \mskip refuse any other unit and read mu (§456).
func TestPlainTitleSpaceThreshold(t *testing.T) {
	for title, want := range map[string]string{
		`a\hskip 2pt b\kern 4pt c`:          "abc",
		`a\hskip 5pt b\kern 1ex c`:          "a bc",
		`a\hskip 1.1ex b\kern 1.1ex c`:      "a b c",
		`a\hskip 1em b\kern .1in c`:         "a b c",
		`a\hskip 1mm b\kern 2mm c`:          "ab c",
		`a\hskip 300000sp b\kern 9mu c`:     "a b mu c",
		`a\kern 1mu b`:                      "amu b",
		`a\kern 9fil b`:                     "a fil b",
		`a\hskip 1fil b`:                    "afil b",
		`a\hskip 0pt plus 1fil b`:           "ab",
		`a\hskip 1pt minus 1filll b`:        "ab",
		`a\hskip 9 b`:                       "a b",
		`a\hskip -8pt b\hspace{1pt}c`:       "ab c",
		`a\hskip\myskip b\kern\mydim c`:     "a b c",
		`a\hskip .5\mydim b\kern 2\mydim c`: "ab c",
		`a\hskip\parindent b`:               "a b",
		`a\hspace{\fill}b`:                  "ab",
		`a\hskip 99999999999999999999pt b`:  "a b",
		`Q\enspace plus ultra`:              "Q plus ultra",
		`Q\kern.5em plus ultra`:             "Q plus ultra",
		`Q\hskip 5pt plus -\mydim b`:        "Q b",
		`Q\kern 1pt minus ultra`:            "Qminus ultra",
		// An amount follows, which glue would take (TeX §1061).
		`A\kern 5pt plus 1pt B`:    "A plus 1pt B",
		`a\kern1pt plus 2pt b`:     "aplus 2pt b",
		`a$\mkern1mu plus 2mu b$`:  "aplus 2mu b",
		`Q$\mkern 3mu$ plus ultra`: "Q plus ultra",
	} {
		got := structureEventsOf(t, `\documentclass{article}
\newdimen\mydim \mydim=5pt \newskip\myskip \myskip=6pt plus 1pt
\begin{document}
\section{`+title+`}
\end{document}
`)
		wantEvents(t, got, []StructureEvent{{Kind: StructHeading, Level: 1, Number: "1", Text: want}})
	}
}

// The glue and dimension that follow a skip or a kern are not text.
func TestPlainTitleSkipsDimensions(t *testing.T) {
	got := structureEventsOf(t, `\documentclass{article}
\newdimen\mydim \mydim=5pt
\begin{document}
\section{a\hskip 1.5em plus 2pt minus -1pt b\kern-.1em c\hskip\mydim d\vspace{2pt}e\hspace*{3pt}f\vskip 0pt plus 1fil g\hskip -2true mm $h\mkern 3mu\mskip 3mu i$}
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
