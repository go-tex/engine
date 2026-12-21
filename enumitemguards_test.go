package engine

import (
	"strconv"
	"strings"
	"testing"
)

// \setlist[<kind>,<n>] is looked up by the kind's own depth, \setlist[<n>] by
// the depth among all lists (enumitem.sty \enit@preset, l.957-960). Reviews of
// b3d06b2: both used \@listdepth, so an enumerate inside an itemize missed its
// level-1 label and an itemize inside an enumerate took the level-2 one.
// tectonic prints "• O", "(a) E", "(a) P", "[x] I", "• Q", "ZZ L" for this
// source (measured 2026-12-21): the itemize inside an itemize is at itemize
// level 2, so [itemize,2] applies after [2]; the one inside an enumerate is at
// itemize level 1 and keeps [2]'s "[x]".
func TestSetlistKindLevelIsTheKindsOwnDepth(t *testing.T) {
	e := runEI(t, `\setlist[enumerate,1]{label=(\alph*)}\setlist[itemize,2]{label=ZZ}`+
		`\setlist[2]{label=[x]}`+
		`\begin{itemize}\item O\begin{enumerate}\item E\end{enumerate}\end{itemize}`+
		`\begin{enumerate}\item P\begin{itemize}\item I\end{itemize}\end{enumerate}`+
		`\begin{itemize}\item Q\begin{itemize}\item L\end{itemize}\end{itemize}`)
	const want = "•O(a)E(a)P[x]I•QZZL"
	if got := mvlText(e.mvl); got != want {
		t.Errorf("labels = %q, want %q (tectonic)", got, want)
	}
}

// A description has its own depth too: \setlist[description,1] reaches a
// description nested in an itemize, which is list level 2.
func TestSetlistDescriptionLevelIsItsOwnDepth(t *testing.T) {
	const pt = unity
	e := runEI(t, `\setlist[description,1]{leftmargin=40pt}`+
		`\begin{itemize}\item a\begin{description}\item[T] d\end{description}\end{itemize}`)
	plain := runEI(t, `\begin{itemize}\item a\begin{description}\item[T] d\end{description}\end{itemize}`)
	lines, base := lineLeftskips(e.mvl), lineLeftskips(plain.mvl)
	if len(lines) != 2 || len(base) != 2 {
		t.Fatalf("lines: %+v %+v", lines, base)
	}
	if lines[1].skip == base[1].skip {
		t.Errorf("description indent = %d sp with and without \\setlist[description,1]", lines[1].skip)
	}
	if lines[1].skip != lines[0].skip+40*pt {
		t.Errorf("description indent = %d sp, want the itemize's %d + 40pt", lines[1].skip, lines[0].skip)
	}
}

// \setlist[<names>]{<opts>} copies the options once per name and level, so a
// short input is quadratic: 1100 names x 1100 levels is 1.2 million copies.
// Review A of b3d06b2 measured 595 MB of RSS for 1374 bytes. It is refused as
// any replacement text past maxTokenList is, before it is built.
func TestSetlistTargetProductIsBounded(t *testing.T) {
	var src strings.Builder
	src.WriteString(`\setlist[`)
	for i := range 1100 {
		src.WriteString("k" + strconv.Itoa(i))
		src.WriteString(",")
	}
	for i := range 1100 {
		src.WriteString(strconv.Itoa(i + 1))
		src.WriteString(",")
	}
	src.WriteString(`]{nosep}`)
	e := New()
	e.LoadLaTeX()
	e.SetFont(spMock{})
	_, err := e.Run(src.String())
	if err == nil {
		t.Fatal("a \\setlist of 1.2 million targets was accepted")
	}
	if !strings.Contains(err.Error(), "replacement text") {
		t.Errorf("the run stopped on %q, want the token capacity refusal", err)
	}
}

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
