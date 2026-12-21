package engine

import "testing"

// A description is a \list, so its paragraphs are separated by \parsep as an
// itemize's are (latex.ltx \list: \parskip\parsep), with or without a parsep
// key. It set \parskip only when a parsep key was given, so a second paragraph
// in an item kept the outer \parskip.
func TestDescriptionParagraphsUseParsep(t *testing.T) {
	gap := func(src string) int {
		t.Helper()
		g := itemLeadGlue(runEI(t, src).mvl)
		if len(g) != 2 {
			t.Fatalf("%s: expected 2 lines, got %+v", src, g)
		}
		return g[1].glue
	}
	const outer = `\parskip=11pt\parsep=3pt `
	desc := gap(outer + `\begin{description}\item[A] x\par y\end{description}`)
	item := gap(outer + `\begin{itemize}\item x\par y\end{itemize}`)
	if desc != item {
		t.Errorf("description paragraph gap = %d sp, itemize = %d sp", desc, item)
	}
	plain := gap(outer + `x\par y`)
	if desc == plain {
		t.Errorf("description paragraph gap = %d sp, the outer \\parskip's", desc)
	}
}

// leftmargin has no default in enumitem.sty (\enitkv@key{}{leftmargin}{..},
// l.313): a bare "leftmargin" is not a value, and an earlier leftmargin=* stays.
func TestEnumitemBareLeftmarginKeepsStar(t *testing.T) {
	star := lineLeftskips(runEI(t, `\begin{enumerate}[leftmargin=*]\item a\end{enumerate}`).mvl)
	bare := lineLeftskips(runEI(t, `\begin{enumerate}[leftmargin=*,leftmargin]\item a\end{enumerate}`).mvl)
	plain := lineLeftskips(runEI(t, `\begin{enumerate}\item a\end{enumerate}`).mvl)
	if len(star) != 1 || len(bare) != 1 || len(plain) != 1 {
		t.Fatalf("lines: %+v %+v %+v", star, bare, plain)
	}
	if star[0].skip == plain[0].skip {
		t.Fatalf("leftmargin=* left the indent at %d sp", star[0].skip)
	}
	if bare[0].skip != star[0].skip {
		t.Errorf("leftmargin=*,leftmargin: indent %d sp, want %d (leftmargin=*)", bare[0].skip, star[0].skip)
	}
}

// An empty target in \setlist[itemize,] names nothing: it must not become the
// "every list" default, which would reach the enumerate.
func TestSetlistEmptyTargetIsNotEveryList(t *testing.T) {
	const pt = unity
	e := runEI(t, `\setlist[itemize,]{leftmargin=40pt}`+
		`\begin{itemize}\item a\end{itemize}\begin{enumerate}\item b\end{enumerate}`)
	plain := lineLeftskips(runEI(t, `\begin{enumerate}\item b\end{enumerate}`).mvl)
	lines := lineLeftskips(e.mvl)
	if len(lines) != 2 || len(plain) != 1 {
		t.Fatalf("lines: %+v %+v", lines, plain)
	}
	if lines[0].skip != 40*pt {
		t.Errorf("itemize indent = %d sp, want 40pt", lines[0].skip)
	}
	if lines[1].skip != plain[0].skip {
		t.Errorf("enumerate indent = %d sp, want %d (no \\setlist)", lines[1].skip, plain[0].skip)
	}
}

// An empty \setlist{} stores nothing to apply: the list's own options work as
// they do alone.
func TestSetlistEmptyOptions(t *testing.T) {
	alone := itemLeadGlue(runEI(t, `\begin{itemize}[nosep]\item a\item b\end{itemize}`).mvl)
	after := itemLeadGlue(runEI(t, `\setlist{}\begin{itemize}[nosep]\item a\item b\end{itemize}`).mvl)
	if len(alone) != 2 || len(after) != 2 {
		t.Fatalf("lines: %+v %+v", alone, after)
	}
	for i := range alone {
		if alone[i].glue != after[i].glue {
			t.Errorf("line %d glue = %d sp after \\setlist{}, %d alone", i, after[i].glue, alone[i].glue)
		}
	}
}

// \@enumitemopt with nothing after it (the input ends) leaves nothing behind.
func TestEnumitemOptAtEndOfInput(t *testing.T) {
	e := runEI(t, `\makeatletter\@enumitemopt{itemize}`)
	if got := mvlText(e.mvl); got != "" {
		t.Errorf("typeset %q, want nothing", got)
	}
}
