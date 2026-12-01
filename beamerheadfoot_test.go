// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"

	"github.com/go-tex/texmf"
)

// treeChars is every character under ns, wrapped content included: a
// beamercolorbox sets its content inside a frameNode and beamer's section names
// are \hyperlink's, neither of which pageChars enters.
func treeChars(ns []node) string {
	var b strings.Builder
	var walk func(ns []node)
	walk = func(ns []node) {
		for _, n := range ns {
			var inner *boxNode
			switch v := n.(type) {
			case charNode:
				b.WriteRune(v.ch)
			case *boxNode:
				walk(v.list)
			case frameNode:
				inner = v.inner
			case *frameNode:
				inner = v.inner
			case linkNode:
				inner = v.inner
			case internalLinkNode:
				inner = v.inner
			case decoNode:
				inner = v.inner
			case transformNode:
				inner = v.inner
			}
			if inner != nil {
				walk([]node{inner})
			}
		}
	}
	walk(ns)
	return b.String()
}

// headAndFoot splits an assembled page into its running head (the first box),
// its text block and its running foot (the last box).
func headAndFoot(t *testing.T, p *boxNode) (head, foot string) {
	t.Helper()
	var boxes []*boxNode
	for _, n := range p.list {
		if b, ok := n.(*boxNode); ok {
			boxes = append(boxes, b)
		}
	}
	if len(boxes) < 3 {
		t.Fatalf("page holds %d boxes, want head, text block and foot", len(boxes))
	}
	return treeChars([]node{boxes[0]}), treeChars([]node{boxes[len(boxes)-1]})
}

const splitWitness = `\documentclass{beamer}
\usepackage{beamerthemeshadow}
\begin{document}
\section{One}
\subsection{Sub}
\begin{frame}{Title}AAAA one\end{frame}
\section{Two}
\begin{frame}{Second}BBBB two\end{frame}
\end{document}`

// The split outer theme draws its section names only when \beamer@sectionmax
// is positive (beamerouterthemesplit.sty:46-51), and \beamer@lastminutepatches
// sets it LOCALLY at \begin{document} (beamerbasemisc.sty:96-99). The heads were
// typeset after the run, with that group closed and the count back at 0, so
// the headline kept its height and drew nothing (go-tex/engine#934).
//
// The run is STRICT on purpose: the navigation symbols in the same head called
// an undefined \Acrobatmenu, which abandoned the whole head in a strict run
// whatever the headline held.
func TestSplitHeadlineDrawsSectionNames(t *testing.T) {
	withTeXMF(t, texmf.Beamer)
	e, err := compile([]byte(splitWitness), Options{})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	pages := e.Pages()
	if len(pages) != 2 {
		t.Fatalf("%d pages, want 2", len(pages))
	}
	for i, p := range pages {
		head, _ := headAndFoot(t, p)
		one, two := strings.Index(head, "One"), strings.Index(head, "Two")
		if one < 0 || two < one {
			t.Errorf("page %d: head reads %q, want the section names One then Two", i+1, head)
		}
		// hyperref.sty:2087: the menu action is not text.
		if strings.Contains(treeChars(p.list), "GoToPage") {
			t.Errorf("page %d: a navigation symbol printed its menu action: %q", i+1, treeChars(p.list))
		}
	}
	if e.err != nil {
		t.Errorf("the page assembly left an error behind: %v", e.err)
	}
}

// beamer draws its footline from \@oddfoot (beamerbaseframecomponents.sty:115-118),
// which a page with a running head never read, and packs its text block to the
// \vsize \beamer@calculateheadfoot sets locally at \begin{document} (:178-183).
// Packed to the preamble's \vsize instead, the block was 16pt too tall and the
// footline fell off the paper. tectonic draws TheAuthor at y=254.71 and TheTitle
// at y=264.33 on a 272.13bp page.
func TestBeamerFootlineIsDrawnOnThePaper(t *testing.T) {
	withTeXMF(t, texmf.Beamer)
	e, err := compile([]byte(`\documentclass{beamer}
\usetheme{Berlin}
\title{TheTitle}\author{TheAuthor}
\begin{document}
\section{One}
\begin{frame}{Title}AAAA one\end{frame}
\end{document}`), Options{})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	pages := e.Pages()
	if len(pages) != 1 {
		t.Fatalf("%d pages, want 1", len(pages))
	}
	_, foot := headAndFoot(t, pages[0])
	if !strings.Contains(foot, "TheAuthor") || !strings.Contains(foot, "TheTitle") {
		t.Errorf("foot reads %q, want TheAuthor and TheTitle", foot)
	}
	ph, ok := e.namedDimen("paperheight")
	if !ok {
		t.Fatal("no \\paperheight")
	}
	top := ptToSP(e.renderVMargin(0))
	if got := top + pages[0].height + pages[0].depth; got > ph {
		t.Errorf("the page runs to %.2fpt on a %.2fpt paper: the footline is cut off",
			spToPt(got), spToPt(ph))
	}
}

// A \pagestyle given in the body defines \@oddhead locally: \ps@<name> is a run
// of \def's. The output routine reads it inside the document group; this engine
// asked whether there was a head after the run, and the answer came from the
// preamble.
func TestBodyPageStyleDrawsItsHead(t *testing.T) {
	e, err := compile([]byte(`\documentclass{article}
\makeatletter
\def\ps@mine{\def\@oddhead{BODYHEAD\hfil}\let\@oddfoot\@empty}
\makeatother
\begin{document}
\pagestyle{mine}
Text.
\end{document}`), Options{})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	pages := e.Pages()
	if len(pages) != 1 {
		t.Fatalf("%d pages, want 1", len(pages))
	}
	if got := treeChars(pages[0].list); !strings.HasPrefix(got, "BODYHEAD") {
		t.Errorf("page reads %q, want the body's head BODYHEAD first", got)
	}
}

// LaTeX sets \@oddhead as \hb@xt@\textwidth{\@thehead}: a \vbox in it is a
// paragraph \textwidth wide. The head was typeset at \hsize = 2^30sp, so beamer's
// right sidebar, placed with \hskip\textwidth, landed at x=32796pt.
func TestLatexHeadRunsAtTextwidth(t *testing.T) {
	e, err := compile([]byte(`\documentclass{article}
\makeatletter
\def\ps@mine{\def\@oddhead{\vbox{\noindent HX\par}\hfil}\let\@oddfoot\@empty}
\makeatother
\pagestyle{mine}
\begin{document}
Text.
\end{document}`), Options{})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	pages := e.Pages()
	if len(pages) != 1 {
		t.Fatalf("%d pages, want 1", len(pages))
	}
	var widest int
	var walk func(ns []node)
	walk = func(ns []node) {
		for _, n := range ns {
			if b, ok := n.(*boxNode); ok {
				if b.width > widest {
					widest = b.width
				}
				walk(b.list)
			}
		}
	}
	walk(pages[0].list)
	if widest > e.hsize {
		t.Errorf("a box on the page is %.2fpt wide, \\textwidth is %.2fpt", spToPt(widest), spToPt(e.hsize))
	}
}

// \@outputpage packs the head to \textwidth, so a body \hsize, a paragraph's
// measure, does not reach it: the body's state is reinstated for the heads, its
// \hsize is not.
func TestBodyHsizeDoesNotNarrowTheHead(t *testing.T) {
	e, err := compile([]byte(`\documentclass{article}
\pagestyle{headings}
\begin{document}
\section{Alfa}
\setlength{\hsize}{200pt}
Text.
\end{document}`), Options{})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	pages := e.Pages()
	if len(pages) != 1 {
		t.Fatalf("%d pages, want 1", len(pages))
	}
	var head *boxNode
	for _, n := range pages[0].list {
		if b, ok := n.(*boxNode); ok {
			head = b
			break
		}
	}
	if head == nil || head.width != e.hsize {
		w := 0
		if head != nil {
			w = head.width
		}
		t.Errorf("the head is %.2fpt wide, want the text width %.2fpt", spToPt(w), spToPt(e.hsize))
	}
}

// A \global assignment a head makes outlives the head, as in TeX: reinstating the
// body's state around each head must not undo it afterwards. The body's \hc=0 is
// local, so \hc is a key the body state carries.
func TestAGlobalAssignmentInAHeadPersists(t *testing.T) {
	e, err := compile([]byte(`\documentclass{article}
\newcount\hc
\makeatletter
\def\ps@mine{\def\@oddhead{\global\advance\hc1 H\the\hc\hfil}\let\@oddfoot\@empty}
\makeatother
\pagestyle{mine}
\begin{document}
\hc=0
A\newpage B\newpage C
\end{document}`), Options{})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	pages := e.Pages()
	if len(pages) != 3 {
		t.Fatalf("%d pages, want 3", len(pages))
	}
	for i, p := range pages {
		want := "H" + string(rune('1'+i))
		if got := treeChars(p.list); !strings.HasPrefix(got, want) {
			t.Errorf("page %d reads %q, want %s first", i+1, got, want)
		}
	}
}

// A fancyhdr style that sets only head fields keeps fancyhdr's (empty) foot:
// pageFoot falls back to \@oddfoot only when no fancy field is set at all.
func TestAFancyHeadOnlyStyleDrawsNoOddfoot(t *testing.T) {
	e, err := compile([]byte(`\documentclass{article}
\usepackage{fancyhdr}
\makeatletter\def\ps@fancy{}\def\@oddfoot{FOOTX\hfil}\makeatother
\pagestyle{fancy}
\fancyhf{}\fancyhead[L]{HX}
\begin{document}
Text.
\end{document}`), Options{})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	pages := e.Pages()
	if len(pages) != 1 {
		t.Fatalf("%d pages, want 1", len(pages))
	}
	got := treeChars(pages[0].list)
	if !strings.Contains(got, "HX") || strings.Contains(got, "FOOTX") {
		t.Errorf("page reads %q, want the fancy head HX and no \\@oddfoot", got)
	}
}

// A page style with no \ps@ macro has no foot to read: a page with a running head
// draws none, rather than the engine's stand-in folio.
func TestAHeadUnderAnUndefinedStyleDrawsNoFolio(t *testing.T) {
	e, err := compile([]byte(`\documentclass{article}
\makeatletter\def\@oddhead{HD\hfil}\makeatother
\pagestyle{zzz}
\begin{document}
Text.
\end{document}`), Options{Lenient: true})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	pages := e.Pages()
	if len(pages) != 1 {
		t.Fatalf("%d pages, want 1", len(pages))
	}
	if got := treeChars(pages[0].list); !strings.HasPrefix(got, "HD") || strings.Contains(got, "1") {
		t.Errorf("page reads %q, want the head HD and no folio", got)
	}
}

// currentSaved cannot express an \sfcode the table never stored: restoring it
// would write an explicit 0 where the default applied.
func TestCurrentSavedRefusesAnAbsentSfcode(t *testing.T) {
	e := New()
	if e.sfcode == nil {
		e.sfcode = map[rune]int{}
	}
	delete(e.sfcode, 'Q')
	if _, ok := e.currentSaved(saveItem{kind: saveSfcode, idx: 'Q'}); ok {
		t.Error("an absent \\sfcode was read as a value")
	}
	e.sfcode['Q'] = 999
	if c, ok := e.currentSaved(saveItem{kind: saveSfcode, idx: 'Q'}); !ok || c.oldi != 999 {
		t.Errorf("a stored \\sfcode read as %d, %v; want 999, true", c.oldi, ok)
	}
}

// \Acrobatmenu{<action>}{<text>} typesets its text and nothing else
// (hyperref.sty:2087).
func TestAcrobatmenuTypesetsItsText(t *testing.T) {
	e, err := compile([]byte(`\documentclass{article}
\begin{document}
A\Acrobatmenu{GoBack}{B}C
\end{document}`), Options{})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if got := pageChars(e); !strings.Contains(got, "ABC") || strings.Contains(got, "GoBack") {
		t.Errorf("page reads %q, want ABC and no GoBack", got)
	}
}

// withBodyState reinstates what the body assigned locally and puts the post-run
// value back afterwards, for every kind of key: a macro, a count, a dimen.
func TestWithBodyStateRoundTrip(t *testing.T) {
	e, err := compile([]byte(`\documentclass{article}
\newcount\bodycount \newdimen\bodydimen
\def\bodymacro{pre}
\begin{document}
\def\bodymacro{body}\bodycount=7 \bodydimen=3pt
\def\bodyonly{x}
Text.
\end{document}`), Options{})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	read := func() (string, int, int, bool) {
		m := e.eq["bodymacro"]
		s := ""
		if m != nil {
			s = e.toksToString(m.body)
		}
		_, only := e.eq["bodyonly"]
		return s, e.getCount(e.eq["bodycount"].code), e.getDimen(e.eq["bodydimen"].code), only
	}
	m0, c0, d0, o0 := read()
	if m0 != "pre" || c0 != 0 || d0 != 0 || o0 {
		t.Fatalf("after the run: %q %d %d %v, want the preamble's values", m0, c0, d0, o0)
	}
	var m1 string
	var c1, d1 int
	var o1 bool
	e.withBodyState(func() { m1, c1, d1, o1 = read() })
	if m1 != "body" || c1 != 7 || d1 != 3*unity || !o1 {
		t.Errorf("in the body's state: %q %d %v %v, want body 7 3pt and \\bodyonly defined", m1, c1, spToPt(d1), o1)
	}
	if m2, c2, d2, o2 := read(); m2 != m0 || c2 != c0 || d2 != d0 || o2 != o0 {
		t.Errorf("after withBodyState: %q %d %d %v, want the post-run values back", m2, c2, d2, o2)
	}
}
