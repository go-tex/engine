// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strconv"
	"strings"
	"testing"
)

// runArticle runs body in an article document with a box register \b, and
// returns the log.
func runArticle(t *testing.T, body string) string {
	t.Helper()
	e := New()
	if err := e.LoadLaTeX(); err != nil {
		t.Fatal(err)
	}
	log, err := e.Run(`\documentclass{article}\newbox\b \begin{document}` + body + `\end{document}`)
	if err != nil {
		t.Fatal(err)
	}
	return log
}

// boxTotal is the height plus depth of \hbox{body} in an article document.
func boxTotal(t *testing.T, body string) int {
	t.Helper()
	log := runArticle(t, `\setbox\b\hbox{`+body+`}\message{H=\the\ht\b,\the\dp\b;}`)
	i := strings.Index(log, "H=")
	if i < 0 {
		t.Fatalf("no height in %q", log)
	}
	var total float64
	for _, s := range strings.Split(strings.SplitN(log[i+2:], ";", 2)[0], ",") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "pt"), 64)
		if err != nil {
			t.Fatal(err)
		}
		total += v
	}
	return int(total)
}

// Rules, not letters: no font is loaded here.
const boxRule = `\rule{1pt}{8pt}`

func inMinipage(body string) string {
	return `\begin{minipage}{200pt}` + body + `\end{minipage}`
}

// \endminipage is \par\unskip (ltboxes.dtx:1357-1358; latex.ltx:11871): glue ending
// the body, a list's closing \topsep included, does not lengthen the box. The
// wanted totals are tectonic's.
func TestEndminipageRemovesTheTrailingGlue(t *testing.T) {
	list := `\begin{itemize}\item` + boxRule + `\end{itemize}`
	for _, c := range []struct {
		body string
		want int
	}{
		{boxRule, 8},
		{boxRule + `\par\vskip20pt`, 8},
		{list, 8},
		{`\begin{center}` + boxRule + `\end{center}`, 8},
		{inMinipage(list), 8},
		{list + list, 30},
		{boxRule + list, 28},
	} {
		if got := boxTotal(t, inMinipage(c.body)); got != c.want {
			t.Errorf("minipage{%s}: %dpt, want %d", c.body, got, c.want)
		}
	}
}

// \@trivlist does not clear the minipage switch (ltlists.dtx:596-627), \@item does
// (:964-965): an \addvspace before the first item is suppressed, a later one is not.
// The totals are tectonic's.
func TestTheMinipageSwitchIsClearedByTheItem(t *testing.T) {
	trivlist := `\begin{trivlist}\addvspace{30pt}\item\relax` + boxRule + `\end{trivlist}`
	if got := boxTotal(t, inMinipage(trivlist)); got != 8 {
		t.Errorf("\\addvspace before the first item: %dpt, want 8", got)
	}
	if got := boxTotal(t, inMinipage(boxRule+`\par`+trivlist)); got != 50 {
		t.Errorf("after a line: %dpt, want 50", got)
	}
	// Both items: \@gotexitem (trivlist) and \list's \gotex@listitem clear it.
	for _, env := range [][2]string{
		{`\begin{trivlist}`, `\end{trivlist}`},
		{`\begin{list}{}{}`, `\end{list}`},
	} {
		items := func(between string) int {
			return boxTotal(t, inMinipage(env[0]+`\item\relax`+boxRule+`\par`+between+`\item\relax`+boxRule+env[1]))
		}
		if plain, spaced := items(""), items(`\addvspace{30pt}`); spaced < plain+20 {
			t.Errorf("%s: \\addvspace after the first item adds %dpt, want it kept", env[0], spaced-plain)
		}
	}
}

// Between two items \@item does \addvspace\itemsep (ltlists.dtx:959-960), so a
// glue already on the list is merged by maximum, and the \parsep comes from the
// next paragraph's \parskip; \trivlist sets \parsep to the outer \parskip
// (ltlists.dtx:636), which is 0pt in a minipage.
//
// Totals are ht+dp from tectonic 0.17.0 (article), \hbox{<body>}:
//
//	M trivlist-plain ht=14.5pt dp=9.5pt        24
//	M trivlist-add30 ht=27.5pt dp=22.5pt       50
//	M trivlist-itemsep10 ht=17.5pt dp=12.5pt   30
//	M trivlist-parskip6 ht=17.5pt dp=12.5pt    30
//	M everypar-add30 ht=27.5pt dp=22.5pt       50
//	M list-plain ht=16.5pt dp=11.5pt           28
//	M list-add30 ht=29.5pt dp=24.5pt           54
//	M list-add2 ht=16.5pt dp=11.5pt            28
//	M vbox-trivlist-plain ht=56.0pt dp=0.0pt   56
//	M vbox-trivlist-add30 ht=82.0pt dp=0.0pt   82
//	M vbox-list-plain ht=60.0pt dp=0.0pt       60
//	M vbox-list-add30 ht=86.0pt dp=0.0pt       86
func TestTheSpaceBetweenItemsIsAddvspace(t *testing.T) {
	item := `\item\relax` + boxRule
	in := func(env, before, between string) string {
		return `\begin{` + env + `}` + map[string]string{"list": `{}{}`}[env] +
			before + item + `\par` + between + item + `\end{` + env + `}`
	}
	mini := func(env, before, between string) string { return inMinipage(in(env, before, between)) }
	vbox := func(env, between string) string {
		return `\vbox{\hsize200pt ` + boxRule + `\par` + in(env, "", between) + `}`
	}
	const add30 = `\addvspace{30pt}`
	for _, c := range []struct {
		body string
		want int
	}{
		{mini("trivlist", "", ""), 24},
		{mini("trivlist", "", add30), 50},
		{mini("trivlist", `\itemsep10pt `, ""), 30},
		{inMinipage(`\parskip6pt ` + in("trivlist", "", "")), 30},
		// Here only \@gotexitem's own \@minipagefalse clears the switch: the
		// document's \everypar{} removed the one that \@setminipage set.
		{inMinipage(`\everypar{}` + in("trivlist", "", add30)), 50},
		{mini("list", "", ""), 28},
		{mini("list", "", add30), 54},
		{mini("list", "", `\addvspace{2pt}`), 28},
		{vbox("trivlist", ""), 56},
		{vbox("trivlist", add30), 82},
		{vbox("list", ""), 60},
		{vbox("list", add30), 86},
	} {
		if got := boxTotal(t, c.body); got != c.want {
			t.Errorf("%s: %dpt, want %d", c.body, got, c.want)
		}
	}
}

// \@vspace and \@vspacer end with \vskip\z@skip, so a following \addvspace (a
// trivlist's or a list's \item) adds to the space instead of merging with it. The
// nested \list rows hold the same total on the reference.
//
// Totals are ht+dp from tectonic 0.17.0 (article) of
// \hbox{\vbox{\hsize200pt \noindent\R\par <body>\par\noindent\R}}, R = \rule{1pt}{8pt}:
//
//	trivvspace ht=78.0pt dp=0.0pt; trivvspaceneg ht=63.0pt dp=0.0pt;
//	itemvspace ht=82.0pt dp=0.0pt; vsadd ht=60.0pt dp=0.0pt; starvsadd ht=60.0pt dp=0.0pt;
//	listnested ht=108.0pt dp=0.0pt; listnestedend ht=108.0pt dp=0.0pt;
//	itemizeinlist ht=108.0pt dp=0.0pt;
func TestVSpaceEndsWithAZeroSkip(t *testing.T) {
	r := boxRule
	env := func(name, body string) string { return `\begin{` + name + `}` + body + `\end{` + name + `}` }
	list := func(body string) string { return `\begin{list}{}{}` + body + `\end{list}` }
	two := `\item` + r + `\item` + r
	spaced := func(d string) string { return `\item` + r + `\par\vspace{` + d + `}\item` + r }
	for _, c := range []struct {
		name, body string
		want       int
	}{
		{"trivvspace", env("trivlist", spaced("10pt")), 78},
		{"trivvspaceneg", env("trivlist", spaced("-5pt")), 63},
		{"itemvspace", env("itemize", spaced("10pt")), 82},
		{"vsadd", r + `\par\vspace{10pt}\addvspace{6pt}\noindent` + r, 60},
		{"starvsadd", r + `\par\vspace*{10pt}\addvspace{6pt}\noindent` + r, 60},
		{"listnested", list(`\item` + r + ` ` + list(two) + ` \item` + r), 108},
		{"listnestedend", list(`\item` + r + ` ` + list(two) + `\item` + r), 108},
		{"itemizeinlist", list(`\item` + r + ` ` + env("itemize", two) + ` \item` + r), 108},
	} {
		got := boxTotal(t, `\vbox{\hsize200pt \noindent`+r+`\par `+c.body+`\par\noindent`+r+`}`)
		if got != c.want {
			t.Errorf("%s: ht+dp = %dpt, want %dpt", c.name, got, c.want)
		}
	}
}

// Inside an \hbox the \unskip ending a minipage acts on the minipage, not on the
// box's own list. tectonic 0.17.0: M width ht=6.5pt dp=1.5pt wd=220.0pt.
func TestAMinipageInAnHboxKeepsItsWidth(t *testing.T) {
	log := runArticle(t, `\setbox\b\hbox{\hskip20pt`+inMinipage(boxRule)+`}\message{W=\the\wd\b;}`)
	if !strings.Contains(log, "W=220.0pt;") {
		t.Errorf("log %q, want W=220.0pt", log)
	}
}

// A subfigure panel is a minipage (subcaption.sty), so a list opening one takes no
// \topsep either and its closing glue is removed.
func TestAListOpeningASubfigureTakesNoTopsep(t *testing.T) {
	panel := func(body string) int {
		return boxTotal(t, `\begin{subfigure}{200pt}`+body+`\end{subfigure}`)
	}
	bare := panel(boxRule)
	if got := panel(`\begin{itemize}\item` + boxRule + `\end{itemize}`); got != bare {
		t.Errorf("list opening a subfigure: %dpt, one rule is %dpt", got, bare)
	}
}

// Without the LaTeX format \subfigure is undefined, as in plain TeX, and says so
// rather than naming the first LaTeX macro it would need.
func TestSubfigureWithoutLaTeXIsRefused(t *testing.T) {
	for _, src := range []string{
		`\subfigure{abc}`,
		`\subtable[c]{abc}`,
		`\catcode64=11 \def\@currenvir{subfigure}\subfigure{100pt}abc\end{subfigure}`,
	} {
		name := `\subfigure`
		if strings.HasPrefix(src, `\subtable`) {
			name = `\subtable`
		}
		_, err := New().Run(src)
		if err == nil || !strings.Contains(err.Error(), `Undefined control sequence `+name) {
			t.Errorf("%s: error %v, want %s refused as undefined", src, err, name)
		}
		e := New()
		e.lenient = true
		if _, err := e.Run(src); err != nil {
			t.Errorf("%s lenient: %v", src, err)
		}
	}
}

// The budget belongs to a run: a spent one does not outlive it.
func TestPendingScanBudgetIsPerRun(t *testing.T) {
	e := New()
	e.pendingScanned = pendingScanBudget
	if _, err := e.Run(""); err != nil {
		t.Fatal(err)
	}
	if e.pendingScanned != 0 {
		t.Errorf("after Run: %d visits still counted", e.pendingScanned)
	}
}

// pendingHoldsEnd shares the budget: it stops there, and then refuses to read the
// file ahead for an undefined environment.
func TestPendingHoldsEndIsBounded(t *testing.T) {
	long := make([]tok, pendingScanBudget/8)
	for i := range long {
		long[i] = chTok('x', catLetter)
	}
	e := &Engine{lists: [][]tok{long}}
	for i := 0; i < 20; i++ {
		e.pendingHoldsEnd()
	}
	if e.pendingScanned != pendingScanBudget {
		t.Errorf("visited %d, want exactly the budget %d", e.pendingScanned, pendingScanBudget)
	}
	e = New()
	e.base = []rune(`$\end{code}`)
	e.lists = [][]tok{{chTok('x', catLetter)}} // no \end among what is pending
	e.pendingScanned = pendingScanBudget
	e.undefinedEnvAsCode("code")
	if e.bpos != 0 {
		t.Errorf("a spent budget read %d characters of the file", e.bpos)
	}
}

// Only a pending \end is an end, and only a whole \end{name} closes name: another
// control sequence, or an \end whose name was cut short, does not.
func TestPendingEndMatching(t *testing.T) {
	group := func(cs, name string) []tok {
		l := []tok{csTok(cs), chTok('{', catBegin)}
		for _, r := range name {
			l = append(l, chTok(r, catLetter))
		}
		return append(l, chTok('}', catEnd))
	}
	whole := group("end", "verbatim")
	for _, c := range []struct {
		name            string
		pending         []tok
		anyEnd, thisEnd bool
	}{
		{"an \\end of the name", whole, true, true},
		{"another control sequence", group("begin", "verbatim"), false, false},
		{"no control sequence", []tok{chTok('x', catLetter)}, false, false},
		{"a name cut short", whole[:3:3], true, false},
		// Every letter, no closing brace: one token short of a whole \end{name}.
		{"a name with no closing brace", whole[:10:10], true, false},
	} {
		e := &Engine{lists: [][]tok{c.pending}}
		if got := e.pendingHoldsEnd(); got != c.anyEnd {
			t.Errorf("%s: pendingHoldsEnd = %v, want %v", c.name, got, c.anyEnd)
		}
		if got := e.pendingHoldsEndOf("verbatim"); got != c.thisEnd {
			t.Errorf("%s: pendingHoldsEndOf = %v, want %v", c.name, got, c.thisEnd)
		}
	}
}

// \@iiiminipage ends its preamble with \@setminipage (latex.ltx:11867), so a list
// that opens a minipage takes no \topsep above it, and one after a paragraph does.
func TestAListOpeningAMinipageTakesNoTopsep(t *testing.T) {
	height := func(body string) int { return boxTotal(t, body) }
	const line = boxRule
	list := `\begin{itemize}\item` + line + `\end{itemize}`
	box := inMinipage
	bare, first := height(box(line)), height(box(list))
	if first > bare+12 {
		t.Errorf("list opening a minipage is %dpt tall, one line is %dpt: \\topsep was added", first, bare)
	}
	// The switch is cleared by the first paragraph, also from inside a group
	// (\@minipagefalse is global, latex.ltx:11838): a later list takes its
	// \topsep, on top of the second line.
	for _, lead := range []string{line, `{` + line + `\par}`} {
		got := height(box(lead + list))
		if got < first+15 {
			t.Errorf("list after %q: box %dpt, want at least %d (\\topsep kept)", lead, got, first+15)
		}
	}
	// \endminipage leaves the switch false (latex.ltx:11878).
	e := New()
	if err := e.LoadLaTeX(); err != nil {
		t.Fatal(err)
	}
	src := `\documentclass{article}\begin{document}\makeatletter\begin{minipage}{9pt}\end{minipage}` +
		`\message{\if@minipage T\else F\fi}\end{document}`
	got, err := e.Run(src)
	if err != nil {
		t.Fatal(err)
	}
	if got = strings.TrimSpace(got); got != "F" {
		t.Errorf("\\if@minipage after an empty minipage = %q, want F", got)
	}
}

func TestPendingScanIsBounded(t *testing.T) {
	long := make([]tok, pendingScanBudget/8)
	for i := range long {
		long[i] = chTok('x', catLetter)
	}
	e := &Engine{lists: [][]tok{long}}
	// Every call walks the whole list until the budget is spent, and no further.
	for i := 0; i < 1000; i++ {
		e.pendingHoldsEndOf("verbatim")
	}
	if e.pendingScanned != pendingScanBudget {
		t.Errorf("visited %d, want exactly the budget %d", e.pendingScanned, pendingScanBudget)
	}
	if !e.pendingHoldsEndOf("verbatim") {
		t.Error("a spent budget must answer true: no source is read raw on a guess")
	}
	// Empty lists count too.
	e = &Engine{lists: make([][]tok, 10), pendingScanned: pendingScanBudget - 3}
	e.pendingHoldsEndOf("verbatim")
	if e.pendingScanned != pendingScanBudget {
		t.Errorf("empty lists: visited %d", e.pendingScanned)
	}
}

func TestPendingScanStartsAtTheListBeingRead(t *testing.T) {
	end := []tok{csTok("end"), chTok('{', catBegin)}
	for _, r := range "verbatim" {
		end = append(end, chTok(r, catLetter))
	}
	end = append(end, chTok('}', catEnd))
	e := &Engine{lists: [][]tok{make([]tok, 1000), end}}
	if !e.pendingHoldsEndOf("verbatim") || e.pendingScanned > 3 {
		t.Errorf("visited %d tokens to find an \\end at the head of the top list", e.pendingScanned)
	}
}

func TestMulticolumnWidthDoesNotWrap(t *testing.T) {
	const max = maxDimenSP
	for _, c := range []struct {
		hsize, sep, n, want int
		tooLarge            bool
	}{
		{hsize: 345 * unity, sep: 10 * unity, n: 2, want: (345*unity - 10*unity) / 2},
		{hsize: 345 * unity, sep: max, n: 20, want: (345 * unity) / 20, tooLarge: true},
		{hsize: max, sep: max, n: 20, want: max / 20, tooLarge: true},
		{hsize: 0, sep: -max, n: 20, want: (-max - max) / 20, tooLarge: true},
		{hsize: max, sep: max, n: 2, want: (max + max - max) / 2, tooLarge: true},
		{hsize: -max, sep: max / 20, n: 20, want: int((int64(-max) - 19*int64(max/20)) / 20)},
	} {
		for _, lenient := range []bool{true, false} {
			e := &Engine{hsize: c.hsize, columnsep: c.sep, lenient: lenient}
			got := e.multicolWidth(c.n)
			if failed := e.err != nil; failed != (c.tooLarge && !lenient) {
				t.Errorf("%+v lenient=%v: error %v", c, lenient, e.err)
			} else if !failed && got != c.want {
				t.Errorf("%+v: width %d, want %d", c, got, c.want)
			}
		}
	}
}
