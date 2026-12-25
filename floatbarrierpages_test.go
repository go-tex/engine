// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// The values below are pdfTeX's, measured with pdflatex (TeX Live 2025, placeins 2.2) on
// the very sources built here. They pin what the first #1072 review found: a barrier with
// nothing to flush leaves no node in the vertical list (so the glue after it stays a legal
// break), a deferred float goes to the top of the next page that holds text (placeins
// ends the page with \newpage first), and the [below] / [above] / [section] options act.

// placeinsSty is placeins.sty 2.2 (lines 9-47) with the options chosen by hand, so the
// test does not depend on a TeX tree: below empties \@fb@botlist, above empties
// \@fb@topbarrier, section is the \section renewal of the [section] option.
func placeinsSty(below, above, section bool) string {
	s := `\def\@fb@botlist{\@botlist}\def\@fb@topbarrier{\suppressfloats[t]}`
	if below {
		s += `\def\@fb@botlist{}`
	}
	if above {
		s += `\def\@fb@topbarrier{}`
	}
	s += `\def\FloatBarrier{\par\begingroup \let\@elt\relax` +
		`\edef\@tempa{\@fb@botlist\@deferlist\@dbldeferlist}` +
		`\ifx\@tempa\@empty\else` +
		`\ifx\@fltovf\relax\if@firstcolumn \clearpage\else \null\newpage\FloatBarrier \fi` +
		`\else \newpage \let\@fltovf\relax \FloatBarrier` +
		`\fi\fi \endgroup \@fb@topbarrier }` + "\n"
	if section {
		s += `\AtBeginDocument{\let\@fb@osec\section` +
			`\renewcommand\section{\FloatBarrier` +
			`\gdef\@fb@afterHHook{\@fb@topbarrier \gdef\@fb@afterHHook{}}\@fb@osec}` +
			`\g@addto@macro\@afterheading{\@fb@afterHHook}\gdef\@fb@afterHHook{}}` + "\n"
	}
	return s + "\\endinput\n"
}

var lastWordRE = regexp.MustCompile(`W[0-9]+Z`)

// lastWords returns, for each page, the number of the last W<n> word on it (0: none).
func lastWords(e *Engine) []int {
	var out []int
	for _, p := range e.Pages() {
		var b strings.Builder
		collectChars([]node{p}, &b)
		n := 0
		if m := lastWordRE.FindAllString(b.String(), -1); len(m) > 0 {
			fmt.Sscanf(m[len(m)-1], "W%dZ", &n)
		}
		out = append(out, n)
	}
	return out
}

func wlines(from, to int, sep string) string {
	var b strings.Builder
	for i := from; i <= to; i++ {
		fmt.Fprintf(&b, "W%dZ\\par%s\n", i, sep)
	}
	return b.String()
}

func TestFloatBarrierKeepsTheBreakAfterIt(t *testing.T) {
	const pre = `\usepackage{placeins}\begin{document}` + "\n"
	cases := []struct {
		name string
		head string // \documentclass line
		body string
		want []int // last W<n> of each page
	}{
		// One-line paragraphs each followed by \FloatBarrier: the barrier leaves nothing in
		// the list, so the page breaks where it does without it (pdflatex: 3 pages).
		{"paragraphs", `\documentclass{article}`, wlines(1, 95, `\FloatBarrier`), []int{46, 92, 95}},
		// A single barrier after 46 lines: the page still breaks after W46, not W45.
		{"oneBarrier", `\documentclass{article}`, wlines(1, 46, "") + `\FloatBarrier` + "\n" + wlines(47, 60, ""), []int{46, 60}},
		// pdflatex breaks these after W92 and W86; the engine's column height is one line
		// short there with or without the barrier (a separate gap), so only the barrier's
		// own effect is pinned: the same pages as without it, 2 as in pdflatex.
		{"twocolumn", `\documentclass[twocolumn]{article}`, wlines(1, 95, `\FloatBarrier`), []int{91, 95}},
		{"twocolumnRegion", `\documentclass{article}`, `\twocolumn[\section*{T}]` + "\n" + wlines(1, 95, `\FloatBarrier`), []int{85, 95}},
		{"amsart", `\documentclass{amsart}`, wlines(1, 95, `\FloatBarrier`), []int{48, 95}},
	}
	run := func(t *testing.T, head, body string) []int {
		var got []int
		withTempDir(t, map[string]string{"placeins.sty": placeinsSty(false, false, false)}, func() {
			e, err := compile([]byte(head+pre+body+`\end{document}`), Options{Lenient: true})
			if err != nil {
				t.Fatal(err)
			}
			got = lastWords(e)
		})
		return got
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := run(t, c.head, c.body)
			if fmt.Sprint(got) != fmt.Sprint(c.want) {
				t.Errorf("last word per page %v, want %v", got, c.want)
			}
			// pdflatex's pages are the same without the barrier: it is not a break.
			if base := run(t, c.head, strings.ReplaceAll(c.body, `\FloatBarrier`, "")); fmt.Sprint(got) != fmt.Sprint(base) {
				t.Errorf("with the barrier %v, without %v", got, base)
			}
		})
	}
}

// A float deferred to the next page by \FloatBarrier goes to the TOP of the page that
// holds the text after it (placeins: \newpage, then the float is placed, then the text),
// not alone on a float page. pdflatex: [t] and [ht] give 2 pages, [htbp] 3 (a [p] float
// is a float page of its own, with or without the barrier).
func TestFloatBarrierDeferredFloatJoinsTheNextTextPage(t *testing.T) {
	for _, c := range []struct {
		place string
		want  []int
	}{
		{"t", []int{40, 50}},
		{"ht", []int{40, 50}},
		{"htbp", []int{40, 0, 50}},
	} {
		t.Run(c.place, func(t *testing.T) {
			withTempDir(t, map[string]string{"placeins.sty": placeinsSty(false, false, false)}, func() {
				src := `\documentclass{article}\usepackage{placeins}\begin{document}` + "\n" + wlines(1, 30, "") +
					`\begin{figure}[` + c.place + `]\rule{1cm}{300pt}\caption{f}\end{figure}` + "\n" +
					wlines(31, 40, "") + `\FloatBarrier` + "\n" + wlines(41, 50, "") + `\end{document}`
				e, err := compile([]byte(src), Options{Lenient: true})
				if err != nil {
					t.Fatal(err)
				}
				if got := lastWords(e); fmt.Sprint(got) != fmt.Sprint(c.want) {
					t.Errorf("last word per page %v, pdflatex gives %v", got, c.want)
				}
			})
		})
	}
}

// A barrier that flushes onto float pages still runs placeins' \suppressfloats[t] once
// they are shipped (placeins.sty:47): a [t] float met after it must not take the top of
// the page where the text resumes, whether text comes first or the float follows the
// barrier directly. The pages are tectonic's. With the [above] option there is no
// suppression and the float does take that top.
func TestFloatBarrierFlushStillClosesTheTopOfTheNextPage(t *testing.T) {
	const fig = `\begin{figure}[t]\rule{1cm}{0.45\textheight}\caption{f}\end{figure}` + "\n"
	const tab = `\begin{table}[t]\rule{1cm}{40pt}\caption{TABMARK}\end{table}` + "\n"
	const big = `\begin{table}[tp]\rule{1cm}{0.6\textheight}\caption{TABMARK}\end{table}` + "\n"
	const bar = `\FloatBarrier` + "\n"
	textFirst := bar + wlines(1, 3, "") + tab + wlines(4, 60, "")
	floatFirst := bar + tab + wlines(1, 60, "")
	for _, c := range []struct {
		name        string
		above       bool
		rest        string // what follows the three figures
		text, table int    // the pages of W1Z and of the table
	}{
		{"textFirst", false, textFirst, 4, 5},
		{"textFirstAbove", true, textFirst, 4, 4},
		{"floatFirst", false, floatFirst, 4, 5},
		{"floatFirstAbove", true, floatFirst, 4, 4},
		// A float page candidate written after the barrier is not set ahead of the text.
		{"floatFirstPage", false, bar + big + wlines(1, 5, ""), 4, 5},
		// A second barrier right behind the float ships it before the text.
		{"twoBarriers", false, bar + tab + bar + wlines(1, 5, ""), 5, 4},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := `\documentclass{article}\usepackage{placeins}\begin{document}` + "\nx\\par\n" +
				fig + fig + fig + c.rest + `\end{document}`
			withTempDir(t, map[string]string{"placeins.sty": placeinsSty(false, c.above, false)}, func() {
				e, err := compile([]byte(src), Options{Lenient: true})
				if err != nil {
					t.Fatal(err)
				}
				text, table := 0, 0
				for i, p := range e.Pages() {
					var b strings.Builder
					collectChars([]node{p}, &b)
					if text == 0 && strings.Contains(b.String(), "W1Z") {
						text = i + 1
					}
					if strings.Contains(b.String(), "TABMARK") {
						table = i + 1
					}
				}
				if text != c.text || table != c.table {
					t.Errorf("W1Z on page %d and the table on page %d, want %d and %d", text, table, c.text, c.table)
				}
			})
		})
	}
}

// The package options: [below] keeps the barrier from flushing bottom floats (pdflatex:
// 1 page, 2 without the option), [above] keeps it from closing the top of the page to
// new floats (1 page, 2 without the option).
func TestFloatBarrierOptions(t *testing.T) {
	const line = " one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty.\\par\n"
	doc := func(fig string, second bool) string {
		s := `\documentclass{article}\usepackage{placeins}\begin{document}` + "\n" +
			"Alpha" + line + `\begin{figure}[` + fig + `]\rule{1cm}{60pt}\caption{one}\end{figure}` + "\n" +
			"Beta" + line + `\FloatBarrier` + "\n"
		if second {
			s += `\begin{figure}[t]\rule{1cm}{60pt}\caption{two}\end{figure}` + "\n"
		}
		return s + "Gamma" + line + `\end{document}`
	}
	for _, c := range []struct {
		name         string
		fig          string
		second       bool
		below, above bool
		pages        int
	}{
		{"below", "b", false, true, false, 1},
		{"belowOff", "b", false, false, false, 2},
		{"above", "t", true, false, true, 1},
		{"aboveOff", "t", true, false, false, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			withTempDir(t, map[string]string{"placeins.sty": placeinsSty(c.below, c.above, false)}, func() {
				e, err := compile([]byte(doc(c.fig, c.second)), Options{Lenient: true})
				if err != nil {
					t.Fatal(err)
				}
				if n := len(e.Pages()); n != c.pages {
					t.Errorf("%d pages, pdflatex gives %d", n, c.pages)
				}
			})
		})
	}
}

// The [section] option: each \section starts with a barrier and, once its heading is
// set, closes the top of the page to new floats. pdflatex: 3 pages; without the option
// the second section's [t] float takes the top of page 1 and there are 2.
func TestFloatBarrierSectionOption(t *testing.T) {
	src := `\documentclass{article}\usepackage{placeins}\begin{document}` + "\n" + `\section{A}` + "\n" + wlines(1, 20, "") +
		`\begin{figure}[t]\rule{1cm}{60pt}\caption{one}\end{figure}` + "\n" + `\section{B}` + "\n" +
		`\begin{figure}[t]\rule{1cm}{60pt}\caption{two}\end{figure}` + "\n" + wlines(21, 30, "") + `\end{document}`
	for _, c := range []struct {
		name    string
		section bool
		pages   int
	}{{"section", true, 3}, {"off", false, 2}} {
		t.Run(c.name, func(t *testing.T) {
			withTempDir(t, map[string]string{"placeins.sty": placeinsSty(false, false, c.section)}, func() {
				e, err := compile([]byte(src), Options{Lenient: true})
				if err != nil {
					t.Fatal(err)
				}
				if n := len(e.Pages()); n != c.pages {
					t.Errorf("%d pages, pdflatex gives %d", n, c.pages)
				}
			})
		})
	}
}

// The page numbers (\pageref, the table of contents) come from the same list the pages are
// cut from: a barrier with nothing to flush moves neither. The label and the heading sit
// on page 3, as in pdflatex.
func TestFloatBarrierKeepsPageNumbers(t *testing.T) {
	body := wlines(1, 92, `\FloatBarrier`) + `\subsection*{S}\addcontentsline{toc}{subsection}{Tail}` +
		`W93Z\label{x}\par\FloatBarrier` + "\n" + wlines(94, 95, `\FloatBarrier`) + `P=\pageref{x}.`
	src := `\documentclass{article}\usepackage{placeins}\begin{document}` + "\n" + body + `\end{document}`
	withTempDir(t, map[string]string{"placeins.sty": placeinsSty(false, false, false)}, func() {
		e, err := compile([]byte(src), Options{Lenient: true})
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		for _, p := range e.Pages() {
			collectChars([]node{p}, &b)
		}
		if !strings.Contains(b.String(), "P=3.") {
			t.Errorf("\\pageref of a label on page 3: %q", b.String()[max(0, b.Len()-40):])
		}
		if len(e.tocEntries) != 1 || e.pageOfIndex(e.tocEntries[0].marker) != 3 {
			t.Errorf("TOC entries %+v, want one on page 3", e.tocEntries)
		}
	})
}

// An [h] float between two barriers at a page start is set where it is written: nothing
// waits and there is no bottom float, so neither barrier flushes. At a natural page break
// both barriers run before TeX breaks the page, so a [t] float written between them keeps
// the top of the next one. tectonic's pages.
func TestFloatBarrierHereFloatAtPageStart(t *testing.T) {
	for _, c := range []struct {
		name, place string
		before      string // what precedes the barriers
		first, page int    // the text after them: its first line and the page it shares with the table
	}{
		{"docStartH", "h", "", 1, 1},
		{"docStartHT", "ht", "", 1, 1},
		{"docStartHTBP", "htbp", "", 1, 1},
		{"newpageHTBP", "htbp", wlines(1, 5, "") + `\newpage`, 6, 2},
		{"clearpageHTBP", "htbp", wlines(1, 5, "") + `\clearpage`, 6, 2},
		{"naturalHTBP", "htbp", wlines(1, 46, ""), 47, 2},
		{"naturalT", "t", wlines(1, 46, ""), 47, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := `\documentclass{article}\usepackage{placeins}\begin{document}` + "\n" + c.before +
				`\FloatBarrier` + "\n" + `\begin{table}[` + c.place + `]\rule{1cm}{40pt}\caption{TABMARK}\end{table}` + "\n" +
				`\FloatBarrier` + "\n" + wlines(c.first, c.first+9, "") + `\end{document}`
			withTempDir(t, map[string]string{"placeins.sty": placeinsSty(false, false, false)}, func() {
				e, err := compile([]byte(src), Options{Lenient: true})
				if err != nil {
					t.Fatal(err)
				}
				text, table := 0, 0
				for i, p := range e.Pages() {
					var b strings.Builder
					collectChars([]node{p}, &b)
					if text == 0 && strings.Contains(b.String(), fmt.Sprintf("W%dZ", c.first)) {
						text = i + 1
					}
					if strings.Contains(b.String(), "TABMARK") {
						table = i + 1
					}
				}
				if text != c.page || table != c.page {
					t.Errorf("W%dZ on page %d and the table on page %d, want both on %d", c.first, text, table, c.page)
				}
			})
		})
	}
}

// An [h] float does not hide the floats written after it from the barrier that follows:
// the table waits, so that barrier flushes it to page 2. tectonic's pages.
func TestFloatBarrierSeesTheFloatAfterAHereOne(t *testing.T) {
	for _, c := range []struct {
		name, before string
		page         int // where the [h] figure lands; the table and the text follow it
	}{
		{"docStart", "", 1},
		{"newpage", wlines(1, 5, "") + `\newpage`, 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := `\documentclass{article}\usepackage{placeins}\begin{document}` + "\n" + c.before +
				`\FloatBarrier` + "\n" + `\begin{figure}[h]\rule{1cm}{40pt}\caption{FIGMARK}\end{figure}` + "\n" +
				`\begin{table}[t]\rule{1cm}{40pt}\caption{TABMARK}\end{table}` + "\n" +
				`\FloatBarrier` + "\n" + wlines(20, 29, "") + `\end{document}`
			withTempDir(t, map[string]string{"placeins.sty": placeinsSty(false, false, false)}, func() {
				e, err := compile([]byte(src), Options{Lenient: true})
				if err != nil {
					t.Fatal(err)
				}
				fig, table, text := 0, 0, 0
				for i, p := range e.Pages() {
					var b strings.Builder
					collectChars([]node{p}, &b)
					if strings.Contains(b.String(), "FIGMARK") {
						fig = i + 1
					}
					if strings.Contains(b.String(), "TABMARK") {
						table = i + 1
					}
					if text == 0 && strings.Contains(b.String(), "W20Z") {
						text = i + 1
					}
				}
				if fig != c.page || table != c.page+1 || text != c.page+1 {
					t.Errorf("figure on page %d, table %d, text %d; want %d, %d, %d", fig, table, text, c.page, c.page+1, c.page+1)
				}
			})
		})
	}
}

// Two barriers at a page start with a float written between them: the float is waiting
// (or on \@botlist) when the second one runs, so it flushes and the text starts on the
// next page. With [above] the first barrier leaves the top open: the [t] float is on
// \@toplist, which the barrier's test does not look at.
func TestFloatBarrierSecondAtPageStartSeesTheFloatsBetween(t *testing.T) {
	for _, c := range []struct {
		name, place string
		above       bool
		text, table int // the pages of W1Z and of the table
	}{
		{"bottom", "b", false, 2, 1},
		{"topOrBottom", "tb", false, 2, 1},
		{"top", "t", false, 2, 1},
		{"topAbove", "t", true, 1, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := `\documentclass{article}\usepackage{placeins}\begin{document}\FloatBarrier` + "\n" +
				`\begin{table}[` + c.place + `]\rule{1cm}{40pt}\caption{TABMARK}\end{table}` + "\n" +
				`\FloatBarrier` + "\n" + wlines(1, 10, "") + `\end{document}`
			withTempDir(t, map[string]string{"placeins.sty": placeinsSty(false, c.above, false)}, func() {
				e, err := compile([]byte(src), Options{Lenient: true})
				if err != nil {
					t.Fatal(err)
				}
				text, table := 0, 0
				for i, p := range e.Pages() {
					var b strings.Builder
					collectChars([]node{p}, &b)
					if text == 0 && strings.Contains(b.String(), "W1Z") {
						text = i + 1
					}
					if strings.Contains(b.String(), "TABMARK") {
						table = i + 1
					}
				}
				if text != c.text || table != c.table {
					t.Errorf("W1Z on page %d and the table on page %d, want %d and %d", text, table, c.text, c.table)
				}
			})
		})
	}
}

// The page loop asks about index len(list) on the last page of a document: an
// index outside the list is not a forced break.
func TestIsForcedBreakAt(t *testing.T) {
	list := []node{penaltyNode{penalty: -10000}, penaltyNode{penalty: -9999}}
	for _, c := range []struct {
		i    int
		want bool
	}{{0, true}, {1, false}, {-1, false}, {len(list), false}} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("isForcedBreakAt(list, %d) has no answer (%v), want %v", c.i, r, c.want)
				}
			}()
			if got := isForcedBreakAt(list, c.i); got != c.want {
				t.Errorf("isForcedBreakAt(list, %d) = %v, want %v", c.i, got, c.want)
			}
		}()
	}
}
