// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"math"
	"slices"
	"strings"
	"testing"
)

// A theorem that opens a center, flushleft, quote or item finds the label still
// pending, so amsthm gives it a line of its own (\deferred@thm@head,
// \indent\par), and \endtrivlist adds nothing for it. tectonic, with
// \usepackage{amsthm}:
//
//	CASE center ht=70.5pt; CASE flushleft ht=70.5pt; CASE remcenter ht=66.5pt;
//	CASE quote ht=70.5pt; CASE descfirst ht=90.5pt; CASE itemnext ht=90.5pt;
//	CASE centertext ht=70.5pt; CASE centerafter ht=82.5pt;
//	CASE itemafter ht=106.5pt;
func TestAmsthmTheoremOpeningAnItem(t *testing.T) {
	env := func(name, body string) string { return `\begin{` + name + `}` + body + `\end{` + name + `}` }
	thm := env("thm", `\R`)
	checkHeights(t, `\usepackage{amsthm}\newtheorem{thm}{T}\theoremstyle{remark}\newtheorem{rem}{R}`, []heightCase{
		{"center", env("center", thm), 70.5},
		{"flushleft", env("flushleft", thm), 70.5},
		{"remcenter", env("center", env("rem", `\R`)), 66.5},
		{"quote", env("quote", thm), 70.5},
		{"descfirst", env("description", `\item[A]\R \item[B] `+thm), 90.5},
		{"itemnext", env("itemize", `\item `+thm+`\item \R`), 90.5},
		// The list's \@noparlist: nothing is added after the theorem.
		{"centerafter", env("center", thm+`\R`), 82.5},
		{"itemafter", env("itemize", `\item `+thm+`\R\item \R`), 106.5},
		// The control: text before the theorem, so nothing is pending.
		{"centertext", env("center", `\R `+thm), 70.5},
	})
}

// checkTypedHeights is checkHeights with a font set: a theorem head then makes
// its line, which the fontless engine drops.
func checkTypedHeights(t *testing.T, preamble string, cases []heightCase) {
	t.Helper()
	for _, c := range cases {
		e := New()
		e.SetFont(spMock{})
		if got := vboxHeightIn(t, e, preamble, c.body); math.Abs(got-c.want) > 0.001 {
			t.Errorf("%s: ht = %vpt, want %vpt", c.name, got, c.want)
		}
	}
}

// Lists nested two and three deep around a theorem share one pending line, and
// ones with no theorem set none. tectonic's values.
func TestAmsthmTheoremInNestedLists(t *testing.T) {
	env := func(name, body string) string { return `\begin{` + name + `}` + body + `\end{` + name + `}` }
	thm, center := env("thm", `\R`), func(body string) string { return env("center", body) }
	quote := func(body string) string { return env("quote", body) }
	checkTypedHeights(t, `\usepackage{amsthm}\newtheorem{thm}{T}`, []heightCase{
		{"center-quote", center(quote(thm)), 70.5},
		{"center-list", center(env("list", `{}{}\item `+thm)), 70.5},
		{"item-quote", env("itemize", `\item `+quote(thm)), 66.5},
		{"center-center", center(center(thm)), 70.5},
		{"center-center-center", center(center(center(thm))), 70.5},
		{"thm-quote-thm", env("thm", quote(thm)), 66.5},
		{"thm-center-thm", env("thm", center(thm)), 66.5},
		{"center-quote-text", center(quote(`\R`)), 50.5},
		{"center-center-text", center(center(`\R`)), 50.5},
		{"center-itemize-text", center(env("itemize", `\item \R`)), 50.5},
		{"thm-itemize", env("thm", env("itemize", `\item \R`)), 46.5},
		{"thm-center", env("thm", center(`\R`)), 46.5},
	})
}

// A theorem head is pending until the paragraph really starts (LaTeX's
// \@inlabel, cleared by \everypar), not until something is read: a list or
// display environment right after the head joins its line, and \leavevmode,
// \hfill, "\ ", \noindent or \mbox{} give the head a line of its own, while a
// \label does not. Every value is tectonic's.
func TestTheoremHeadPendingUntilTheParagraphStarts(t *testing.T) {
	env := func(name, body string) string { return `\begin{` + name + `}` + body + `\end{` + name + `}` }
	openings := []struct {
		name, tex string
		starts    bool // the opening starts the head's paragraph
	}{
		{"none", ``, false},
		{"label", `\label{x}`, false},
		{"leavevmode", `\leavevmode`, true},
		{"hfill", `\hfill`, true},
		{"controlspace", `\ `, true},
		{"noindent", `\noindent`, true},
		{"mbox", `\mbox{}`, true},
		{"leavevmode-label", `\leavevmode\label{y}`, true},
		{"label-leavevmode", `\label{z}\leavevmode`, true},
	}
	lists := map[string]string{
		"enumerate": env("enumerate", `\item \R`),
		"itemize":   env("itemize", `\item \R`),
		"center":    env("center", `\R`),
		"quote":     env("quote", `\R`),
	}
	for _, class := range []struct {
		preamble        string
		pending, opened float64
	}{
		{`\usepackage{amsthm}\newtheorem{thm}{T}`, 46.5, 66.5},
		{`\newtheorem{thm}{T}`, 50.5, 70.5},
	} {
		var cases []heightCase
		for _, o := range openings {
			want := class.pending
			if o.starts {
				want = class.opened
			}
			for name, list := range lists {
				cases = append(cases, heightCase{o.name + "-" + name, env("thm", o.tex+list), want})
			}
		}
		checkTypedHeights(t, class.preamble, cases)
		// Something between a center and its theorem starts center's paragraph.
		thm := env("thm", `\R`)
		checkTypedHeights(t, class.preamble, []heightCase{
			{"center-noindent", env("center", `\noindent`+thm), 70.5},
			{"center-hspace", env("center", `\hspace{1cm}`+thm), 70.5},
			{"center-leavevmode", env("center", `\leavevmode`+thm), 70.5},
		})
	}
	checkTypedHeights(t, `\usepackage{amsthm}\newtheorem{thm}{T}`, []heightCase{
		{"quote-thm-itemize", env("quote", env("thm", env("itemize", `\item \R`))), 70.5},
		{"note-leavevmode", `\begin{thm}[n]\leavevmode` + lists["enumerate"] + `\end{thm}`, 66.5},
	})
	checkTypedHeights(t, `\newtheorem{thm}{T}`, []heightCase{
		{"quote-thm-itemize", env("quote", env("thm", env("itemize", `\item \R`))), 50.5},
	})
}

// A display opening a theorem meets the head still waiting: \[ gives it a line of
// its own (latex.ltx's \makebox[.6\linewidth]{}) and $$ starts its paragraph.
// tectonic's values.
func TestTheoremHeadBeforeAnOpeningDisplay(t *testing.T) {
	for _, class := range []struct {
		preamble                        string
		bracket, bracketText, otherText float64
	}{
		{`\usepackage{amsthm}`, 68, 88, 76.5},
		{``, 70, 92, 80.5},
	} {
		// The line \[ makes is as tall as the head itself, so the head gets a
		// rule taller than any glyph, real or spMock's.
		preamble := class.preamble + `\newtheorem{thm}{\vrule width0pt height8pt\relax T}`
		checkTypedHeights(t, preamble, []heightCase{
			{"bracket", `\begin{thm}\[a=b\]\end{thm}`, class.bracket},
			{"bracket-text", `\begin{thm}\[a=b\]\R\end{thm}`, class.bracketText},
			{"dollar", `\begin{thm}$$a=b$$\R\end{thm}`, class.otherText},
			{"equation", `\begin{thm}\begin{equation}a=b\end{equation}\R\end{thm}`, class.otherText},
		})
	}
}

// amsthm.sty defines \@endtheorem over a class's own.
func TestAmsthmReplacesAClassEndTheorem(t *testing.T) {
	checkTypedHeights(t, `\makeatletter\def\@endtheorem{\endtrivlist\vskip20pt\relax}\makeatother`+
		`\usepackage{amsthm}\newtheorem{thm}{T}`, []heightCase{
		{"own", `\begin{thm}\R\end{thm}`, 46.5},
	})
}

// The kernel's theorem right after a heading takes \@nbitem's space in place of
// \@topsep, a \label's whatsit notwithstanding. tectonic:
//
//	CASE kheadthm ht=62.4pt;
func TestKernelTheoremAfterAHeading(t *testing.T) {
	checkHeights(t, `\newtheorem{thm}{T}`+
		`\makeatletter\def\H{\par\noindent\R\par\nobreak\vskip9.9pt \@afterheading}\makeatother`,
		[]heightCase{{"kheadthm", `\H\label{a}\par\begin{thm}\R\end{thm}`, 62.4}})
}

// \samepage sets \@endparpenalty locally, inside the theorem or list: LaTeX's
// \endtrivlist opens no group, so \@endparenv reads it there.
func TestSamepageHoldsAtTheEndOfATheorem(t *testing.T) {
	for _, c := range []struct{ name, pre, body string }{
		{"kernel", ``, `\begin{thm}\samepage a\end{thm}`},
		{"amsthm", `\usepackage{amsthm}`, `\begin{thm}\samepage a\end{thm}`},
		{"trivlist", ``, `\begin{center}\samepage a\end{center}`},
	} {
		e := New()
		if err := e.LoadLaTeX(); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Run(`\documentclass{article}` + c.pre + `\newtheorem{thm}{T}` +
			`\begin{document}x\par ` + c.body + `y\par`); err != nil {
			t.Fatal(err)
		}
		var got []int
		for i, n := range e.mvl {
			if p, ok := n.(penaltyNode); ok && i+1 < len(e.mvl) && (p.penalty == -51 || p.penalty == 10000) {
				if _, ok := e.mvl[i+1].(glueNode); ok {
					got = append(got, p.penalty)
				}
			}
		}
		if want := []int{-51, 10000}; !slices.Equal(got, want) {
			t.Errorf("%s: penalties before a skip = %v, want %v", c.name, got, want)
		}
	}
}

// \addpenalty after a skip takes a \prevdepth of -1000pt (\nointerlineskip) as
// zero (ltspace.dtx): no glue of -1000pt around the penalty.
func TestAddPenaltyAfterASkipIgnoresIgnoreDepth(t *testing.T) {
	e := New()
	if err := e.LoadLaTeX(); err != nil {
		t.Fatal(err)
	}
	// \relax: \vskip would otherwise expand \addpenalty while looking for "plus".
	if _, err := e.Run(`\documentclass{article}\begin{document}\noindent\rule{1pt}{8pt}\par` +
		`\prevdepth=-1000pt \vskip8pt\relax\addpenalty{-53}\par`); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(e.mvl, func(n node) bool {
		p, ok := n.(penaltyNode)
		return ok && p.penalty == -53
	})
	if i < 1 || i+1 >= len(e.mvl) {
		t.Fatalf("penalty at %d of %d: %+v", i, len(e.mvl), e.mvl)
	}
	before, ok1 := e.mvl[i-1].(glueNode)
	after, ok2 := e.mvl[i+1].(glueNode)
	if !ok1 || !ok2 || before.spec.width != -8*65536 || after.spec.width != 8*65536 {
		t.Errorf("around the penalty: %+v, %+v; want -8pt and 8pt", e.mvl[i-1], e.mvl[i+1])
	}
}

// Nothing that marks a pending head stays in the list: \label and \index find
// the head's glue last and swallow the space after them, as tectonic does.
func TestNoSpaceAfterALabelOpeningATheorem(t *testing.T) {
	xOfZ := func(body string) (x float64) {
		e := New()
		e.SetFont(spMock{})
		if err := e.LoadLaTeX(); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Run(`\documentclass{article}\usepackage{amsthm}\newtheorem{thm}{T}` +
			`\begin{document}\global\setbox0\vbox{\hsize200pt \begin{thm}` + body + `\end{thm}}\end{document}`); err != nil {
			t.Fatal(err)
		}
		var find func(b *boxNode) bool
		find = func(b *boxNode) bool {
			at := 0.0
			for _, c := range b.list {
				switch v := c.(type) {
				case charNode:
					if v.ch == 'Z' {
						x += at
						return true
					}
					at += spToPt(v.width)
				case *boxNode:
					if find(v) {
						if b.kind == hbox {
							x += at
						}
						return true
					}
					at += spToPt(v.width)
				case kernNode:
					at += spToPt(v.width)
				case glueNode:
					at += spToPt(b.setWidth(v.spec))
				}
			}
			return false
		}
		if !find(e.box[0]) {
			t.Fatalf("no Z in %q", body)
		}
		return x
	}
	for _, c := range []struct{ plain, marked string }{
		{`Z`, `\label{a} Z`},
		{`Z`, "\n\\label{a}\nZ"},
		{`Z`, `\index{a} Z`},
		{`[N]Z`, `[N]\label{a} Z`},
	} {
		if plain, got := xOfZ(c.plain), xOfZ(c.marked); got != plain {
			t.Errorf("%q: Z at %vpt, want %vpt as in %q", c.marked, got, plain, c.plain)
		}
	}
}

// A penalty the document writes is kept, whatever its value: these two forbid
// the only break between the rules. tectonic's values.
func TestUserPenaltiesAboveInfinityAreKept(t *testing.T) {
	par := func(penalty string) string {
		return `{\rightskip0pt plus1fil \def\A{\leavevmode\vrule width120pt height6.5pt depth1.5pt\relax}` +
			`\A\penalty` + penalty + ` \hskip5pt \A\par}`
	}
	checkTypedHeights(t, "", []heightCase{
		{"10002", par("10002"), 30.5},
		{"10003", par("10003"), 30.5},
	})
}

// A \par that a macro brings into a formula or an \edef is not expanded for
// ever: after a list it is \def\par{\@par}, and an expansion does not run the
// \let that ends it. Each of these stopped as "runaway expansion".
func TestAParFromAMacroDoesNotRunAway(t *testing.T) {
	const preamble = `\usepackage{amsmath}\def\zz{\par}\newtheorem{thm}{T}`
	for name, body := range map[string]string{
		"theorem-equation":   `\begin{thm}e\begin{equation*}W\zz\end{equation*}\end{thm}`,
		"theorem-bracket":    `\begin{thm}e\[W\zz\]\end{thm}`,
		"after-list-bracket": `\begin{itemize}\item a\end{itemize}\[W\zz\]`,
		"theorem-edef":       `\begin{thm}e \edef\x{\zz}\end{thm}`,
	} {
		t.Run(name, func(t *testing.T) {
			e := New()
			e.SetFont(spMock{})
			vboxHeightIn(t, e, preamble, body)
		})
	}
}

// A list opening after a full-width box and two spaces: LaTeX's \unskip\par
// leaves no glue on the line, so they do not make a second, empty one.
func TestAListAfterABoxAndSpacesTakesNoBlankLine(t *testing.T) {
	body := func(space, env, item string) string {
		return `\noindent\vrule width\hsize height6.5pt depth1.5pt\relax` + space +
			`\begin{` + env + `}` + item + `\R\end{` + env + `}`
	}
	for _, c := range []struct{ env, item string }{{"quote", ""}, {"itemize", `\item `}} {
		height := func(space string) float64 {
			e := New()
			e.SetFont(spMock{})
			return vboxHeightIn(t, e, "", body(space, c.env, c.item))
		}
		if got, want := height(`\space\space`), height(""); math.Abs(got-want) > 0.001 {
			t.Errorf("%s: ht = %vpt with a space, %vpt without", c.env, got, want)
		}
	}
}

// A class may defer its own heads: amsart.cls's \deferred@thm@head sets
// \if@inlabel and never \if@gotexhead. A display right after one gives it its
// line, so the next theorem finds no label pending and keeps its skips.
// tectonic's values.
func TestClassDeferredHeadBeforeADisplay(t *testing.T) {
	preamble := `\usepackage{amsthm}\newtheorem{thm}{T}` +
		`\makeatletter\def\H{\par\global\@inlabeltrue` +
		`\everypar{\global\@inlabelfalse{\setbox\z@\lastbox}\unhbox\@labels\everypar{}}` +
		`\sbox\@labels{\vrule width0pt height8pt\relax H }}\makeatother`
	checkTypedHeights(t, preamble, []heightCase{
		{"bracket", `\H\[a=b\]\begin{thm}\R\end{thm}`, 80},
		{"dollar", `\H$$a=b$$\begin{thm}\R\end{thm}`, 70.5},
		{"equation", `\H\begin{equation}a=b\end{equation}\begin{thm}\R\end{thm}`, 70.5},
	})
}

// A list's \item label is left pending past a display that opens the item.
// LaTeX sets it first; doing so here costs the next item its indentation.
func TestListItemLabelStaysPendingAtADisplay(t *testing.T) {
	e := New()
	e.SetFont(spMock{})
	if err := e.LoadLaTeX(); err != nil {
		t.Fatal(err)
	}
	log, err := e.Run(`\documentclass{article}` +
		`\makeatletter\def\P{\message{label=\if@inlabel pending\else set\fi;}}\makeatother` +
		`\begin{document}\begin{list}{-}{}\item \[a=b\]\P x\end{list}\end{document}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log, "label=pending;") {
		t.Errorf("log = %q, want the label still pending", log)
	}
}

// A minipage or a float has its own \everypar: a head waiting outside is not set
// by a display inside it, which gets no line of its own for it.
func TestPendingHeadIsNotSetInsideABox(t *testing.T) {
	for name, box := range map[string][2]string{
		"minipage": {`\begin{minipage}{100pt}`, `\end{minipage}`},
		"parbox":   {`\parbox{100pt}{`, `}`},
	} {
		height := func(pending string) string {
			e := New()
			e.SetFont(spMock{})
			if err := e.LoadLaTeX(); err != nil {
				t.Fatal(err)
			}
			log, err := e.Run(`\documentclass{article}\begin{document}\makeatletter` + pending +
				`\setbox0\vbox{` + box[0] + `\[a=b\]` + box[1] + `}\message{height=\the\ht0+\the\dp0;}\end{document}`)
			if err != nil {
				t.Fatal(err)
			}
			_, after, ok := strings.Cut(log, "height=")
			if !ok {
				t.Fatalf("%s: log = %q, no height", name, log)
			}
			h, _, _ := strings.Cut(after, ";")
			return h
		}
		if got, want := height(`\global\@inlabeltrue`), height(``); got != want {
			t.Errorf("%s: height with a head waiting = %s, want %s", name, got, want)
		}
	}
}

// A theorem inside the box waits for the box's own paragraphs: the display sets
// its head.
func TestHeadInsideAMinipageIsSetAtADisplay(t *testing.T) {
	e := New()
	e.SetFont(spMock{})
	if err := e.LoadLaTeX(); err != nil {
		t.Fatal(err)
	}
	log, err := e.Run(`\documentclass{article}\newtheorem{thm}{Theorem}` +
		`\makeatletter\def\P{\message{label=\if@inlabel pending\else set\fi;}}\makeatother` +
		`\begin{document}\begin{minipage}{100pt}\begin{thm}\[a=b\]\P x\end{thm}\end{minipage}\end{document}`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log, "label=set;") {
		t.Errorf("log = %q, want the head set", log)
	}
}

// LaTeX rejects a group closed around a head still waiting; this engine goes on.
// The group takes the local \everypar with it, so the head is armed again
// outside: the next paragraph sets it, rather than a later list's label being
// pushed away behind it.
func TestTheoremHeadOutlivesAClosedGroup(t *testing.T) {
	for name, opening := range map[string]string{
		"one": `{\begin{thm}}`,
		"two": `{{\begin{thm}}}`,
	} {
		e := New()
		e.SetFont(spMock{})
		e.lenient = true
		if err := e.LoadLaTeX(); err != nil {
			t.Fatal(err)
		}
		log, err := e.Run(`\documentclass{article}\usepackage{amsthm}\newtheorem{thm}{T}` +
			`\makeatletter\def\P#1{\message{#1=\if@inlabel pending\else set\fi;}}\makeatother` +
			`\begin{document}` + opening + `\P{before}Body.\par\P{after}\end{thm}\end{document}`)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !strings.Contains(log, "before=pending;") || !strings.Contains(log, "after=set;") {
			t.Errorf("%s: log = %q, want the head pending, then set", name, log)
		}
	}
}
