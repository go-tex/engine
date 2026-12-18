// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"io"
	"reflect"
	"testing"
)

type recordingSink struct{ got []StructureEvent }

func (r *recordingSink) Structure(ev StructureEvent) { r.got = append(r.got, ev) }

// structureDoc reaches its first heading through a document macro, cross-refers
// (so compile runs more than one pass), captions a figure and a table, and cites
// both in the text and with \nocite.
const structureDoc = `\documentclass{article}
\newcommand\mysec[1]{\section{#1}}
\begin{document}
\mysec{Intro}\label{s:intro}
See Section~\ref{s:intro} and \cite{knuth84,lamport94}.
\subsection{Caf\'e details}
\begin{figure}[h]\centering x\caption{A figure}\end{figure}
\begin{table}[h]\centering y\caption{A table}\end{table}
\nocite{extra}
\section*{Unlisted}
\addcontentsline{toc}{section}{Unlisted}
\end{document}
`

func TestStructureEventsFinalPassInOrder(t *testing.T) {
	if !needsTwoPass([]byte(structureDoc)) {
		t.Fatal("the fixture must take the multi-pass route, or it tests nothing about passes")
	}
	sink := &recordingSink{}
	if _, err := CompileToPDF([]byte(structureDoc), Options{Structure: sink}, io.Discard); err != nil {
		t.Fatal(err)
	}
	want := []StructureEvent{
		{Kind: StructHeading, Level: 1, Number: "1", Text: "Intro"},
		{Kind: StructCite, Keys: []string{"knuth84", "lamport94"}},
		{Kind: StructHeading, Level: 2, Number: "1.1", Text: "Café details"},
		{Kind: StructCaption, Float: "figure", Number: "1", Text: "A figure"},
		{Kind: StructCaption, Float: "table", Number: "1", Text: "A table"},
		{Kind: StructCite, Keys: []string{"extra"}, Nocite: true},
		{Kind: StructHeading, Level: 1, Text: "Unlisted"},
	}
	if !reflect.DeepEqual(sink.got, want) {
		t.Errorf("events:\n got %+v\nwant %+v", sink.got, want)
	}
}

// A nil sink is the default; it must not change the output.
func TestStructureNilSinkSameOutput(t *testing.T) {
	a, err := CompileToSVGPages([]byte(structureDoc), Options{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := CompileToSVGPages([]byte(structureDoc), Options{Structure: &recordingSink{}})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Error("attaching a sink changed the typeset pages")
	}
}

// NewDocument has no passes: each event reaches the sink as it is raised.
func TestStructureNewDocumentDirect(t *testing.T) {
	sink := &recordingSink{}
	e, err := NewDocument(Options{Structure: sink})
	if err != nil {
		t.Fatal(err)
	}
	e.emitCiteStructure([]string{"k"})
	if len(sink.got) != 1 || len(e.structureEvents) != 0 {
		t.Fatalf("delivered %d, buffered %d; want 1 and 0", len(sink.got), len(e.structureEvents))
	}
}

// With no sink the hooks are one nil test: no allocation, whatever the input.
func TestStructureNilSinkAllocatesNothing(t *testing.T) {
	e := New()
	keys := []string{"a", "b"}
	en := tocEntry{kind: "toc", level: 1, number: "1", plainTitle: "T"}
	if n := testing.AllocsPerRun(1000, func() {
		e.emitCiteStructure(keys)
		e.emitTOCStructure(en)
		e.emitStructure(StructureEvent{Kind: StructHeading, Text: "direct"})
	}); n != 0 {
		t.Errorf("nil sink: %v allocations per run, want 0", n)
	}
	if len(e.structureEvents) != 0 {
		t.Errorf("nil sink buffered %d events", len(e.structureEvents))
	}
}

// BenchmarkStructureHooks measures the hooks themselves, nil sink against a
// buffering one: the nil case is the cost every compile now pays per heading,
// caption and citation.
func BenchmarkStructureHooks(b *testing.B) {
	keys := []string{"a", "b"}
	en := tocEntry{kind: "toc", level: 1, number: "1", plainTitle: "T"}
	b.Run("nil", func(b *testing.B) {
		e := New()
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			e.emitCiteStructure(keys)
			e.emitTOCStructure(en)
		}
	})
	b.Run("sink", func(b *testing.B) {
		e := New()
		e.structure = &recordingSink{}
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			e.emitCiteStructure(keys)
			e.emitTOCStructure(en)
			if len(e.structureEvents) > 1024 {
				e.structureEvents = e.structureEvents[:0]
			}
		}
	})
}

// BenchmarkStructureCompile is the whole-document view: the same compile with
// and without a sink.
func BenchmarkStructureCompile(b *testing.B) {
	src := []byte(structureDoc)
	for _, c := range []struct {
		name string
		opt  func() Options
	}{
		{"nil", func() Options { return Options{} }},
		{"sink", func() Options { return Options{Structure: &recordingSink{}} }},
	} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := CompileToPDF(src, c.opt(), io.Discard); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
