// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"bytes"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// runTOC runs a document body under the loaded LaTeX kernel.
func runTOC(t *testing.T, src string) *Engine {
	t.Helper()
	e := New()
	e.LoadLaTeX()
	e.SetFont(spMock{})
	if _, err := e.Run(`\hsize=300pt ` + src); err != nil {
		t.Fatal(err)
	}
	return e
}

func listedTitles(e *Engine) []string {
	var out []string
	for _, en := range e.tocList("toc") {
		out = append(out, en.number+"|"+en.title)
	}
	return out
}

// A heading deeper than secnumdepth is still in the contents, without a number:
// ltsect.dtx's \@sect writes \addcontentsline whether or not it numbers, for a
// display heading and for a run-in one, and tocdepth alone decides what shows.
func TestUnnumberedHeadingIsListed(t *testing.T) {
	const body = `\setcounter{secnumdepth}{1}\setcounter{tocdepth}{4}` +
		`\section{Alpha}\subsection{Beta}\subsection[Short]{Long}` +
		`\paragraph{Run in}Text.\par\subparagraph{Too deep}Text.\par`
	e := New()
	e.LoadLaTeX()
	e.SetFont(spMock{})
	if _, err := e.Run(`\documentclass{article}\begin{document}` + body + `\end{document}`); err != nil {
		t.Fatal(err)
	}
	want := []string{"1|Alpha", "|Beta", "|Short", "|Run in"}
	if got := listedTitles(e); !slices.Equal(got, want) {
		t.Errorf("contents = %q, want %q", got, want)
	}
	// The one tocdepth hides is recorded, and marked as having no bookmark.
	last := e.tocEntries[len(e.tocEntries)-1]
	if last.title != "Too deep" || !last.beyondDepth {
		t.Errorf("last entry = %+v, want the subparagraph, beyond tocdepth", last)
	}
}

// hyperref's bookmarksdepth is tocdepth: a heading deeper than that has no
// outline item, numbered or not.
func TestOutlineStopsAtTocdepth(t *testing.T) {
	const doc = `\documentclass{article}\setcounter{secnumdepth}{1}\setcounter{tocdepth}{2}` +
		`\begin{document}\section{Alpha}\subsection{Beta}Text.` +
		`\subsubsection{Gamma}Text.\end{document}`
	var buf bytes.Buffer
	if _, err := CompileToPDF([]byte(doc), Options{}, &buf); err != nil {
		t.Fatal(err)
	}
	for title, want := range map[string]bool{"(Alpha)": true, "(Beta)": true, "(Gamma)": false} {
		if got := strings.Contains(buf.String(), title); got != want {
			t.Errorf("outline holds %s = %v, want %v", title, got, want)
		}
	}
}

// The structure sink reports every unstarred heading, numbered or not, whatever
// tocdepth shows.
func TestStructureSinkReportsUnnumberedHeadings(t *testing.T) {
	const doc = `\documentclass{article}\setcounter{secnumdepth}{1}\setcounter{tocdepth}{1}` +
		`\begin{document}\section{Alpha}\subsection{Beta}\paragraph{Gamma}Text.` +
		`\section*{Star}Text.\end{document}`
	sink := &recordingSink{}
	if _, err := CompileToPDF([]byte(doc), Options{Structure: sink}, io.Discard); err != nil {
		t.Fatal(err)
	}
	want := []StructureEvent{
		{Kind: StructHeading, Level: 1, Number: "1", Text: "Alpha"},
		{Kind: StructHeading, Level: 2, Text: "Beta"},
		{Kind: StructHeading, Level: 4, Text: "Gamma"},
	}
	if !reflect.DeepEqual(sink.got, want) {
		t.Errorf("events:\n got %+v\nwant %+v", sink.got, want)
	}
}

// \addcontentsline{toc}{appendix} is written whatever the class. With an
// \l@appendix that is a \@dottedtocline, its first argument is what tocdepth is
// measured against; any other definition hides it at no depth of 0 or more.
func TestAppendixContentsLine(t *testing.T) {
	const line = `\addcontentsline{toc}{appendix}{Extra}`
	for _, c := range []struct {
		name, def string
		depth     string
		listed    bool
	}{
		{"no class macro", ``, "0", true},
		{"negative depth", ``, "-1", false},
		{"dotted, shown", `\def\l@appendix{\@dottedtocline{1}{0em}{2em}}`, "1", true},
		{"dotted, hidden", `\def\l@appendix{\@dottedtocline{2}{0em}{2em}}`, "1", false},
		{"not dotted", `\def\l@appendix#1#2{#1}`, "0", true},
		{"dotted without a level", `\def\l@appendix{\@dottedtocline}`, "0", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := runTOC(t, c.def+`\setcounter{tocdepth}{`+c.depth+`}`+line)
			if len(e.tocEntries) != 1 {
				t.Fatalf("recorded %+v, want the appendix line", e.tocEntries)
			}
			if got := len(e.tocList("toc")) == 1; got != c.listed {
				t.Errorf("listed = %v, want %v", got, c.listed)
			}
		})
	}
}

// Without \l@appendix, \contentsline{appendix} is \relax followed by its
// arguments: title and page run into the surrounding text, with no line of their
// own. With one, the entry is a line like any other.
func TestAppendixEntryShape(t *testing.T) {
	entry := []tocEntry{{kind: "toc", title: "Extra", page: 3, list: "appendix"}}
	emit := func(e *Engine, entries []tocEntry) string {
		b := tocTokens{e: e}
		e.emitTOCEntryTokens(&b, entries)
		return e.toksToString(b.ts)
	}
	// What every list ends with.
	const tail = `\par \medskip `
	e := runTOC(t, ``)
	if got := emit(e, entry); got != "Extra3"+tail {
		t.Errorf("no \\l@appendix: %q, want the bare title and page", got)
	}
	unpaged := []tocEntry{{kind: "toc", title: "Extra", list: "appendix"}}
	if got := emit(e, unpaged); got != "Extra"+tail {
		t.Errorf("first pass: %q, want the bare title", got)
	}
	e = runTOC(t, `\def\l@appendix{\@dottedtocline{1}{0em}{2em}}`)
	if got := emit(e, entry); got == "Extra3"+tail || !strings.Contains(got, "Extra") {
		t.Errorf("with \\l@appendix: %q, want a shaped line", got)
	}
}

// dottedLevel reads a level only where \l@<name> really is a \@dottedtocline.
func TestDottedLevel(t *testing.T) {
	e := runTOC(t, `\documentclass{article}\makeatletter`+
		`\def\l@dotted{\@dottedtocline{2}{0em}{0em}}`+
		// A hand-written entry that happens to open with a group.
		`\def\l@hand#1#2{{9}#1#2}`+
		// \@dottedtocline with no argument in the body.
		`\def\l@bare{\@dottedtocline}`+
		`\makeatother\begin{document}x\end{document}`)
	for name, want := range map[string]int{"dotted": 2, "hand": 0, "bare": 0, "undefined": 0} {
		if got := e.dottedLevel(name); got != want {
			t.Errorf("dottedLevel(%q) = %d, want %d", name, got, want)
		}
	}
	// With no level to read, nothing is parsed: parsing "" would allocate an error.
	if n := testing.AllocsPerRun(100, func() { e.dottedLevel("bare") }); n != 0 {
		t.Errorf("dottedLevel(\"bare\") allocates %v times, want 0", n)
	}
}
