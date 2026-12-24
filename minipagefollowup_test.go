// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strconv"
	"strings"
	"testing"
)

// \@iiiminipage ends its preamble with \@setminipage (latex.ltx:11867), so a list
// that opens a minipage takes no \topsep above it, and one after a paragraph does.
func TestAListOpeningAMinipageTakesNoTopsep(t *testing.T) {
	height := func(body string) int {
		e := New()
		if err := e.LoadLaTeX(); err != nil {
			t.Fatal(err)
		}
		src := `\documentclass{article}\newbox\b \begin{document}` +
			`\setbox\b\hbox{` + body + `}` +
			`\message{H=\the\ht\b,\the\dp\b;}\end{document}`
		log, err := e.Run(src)
		if err != nil {
			t.Fatal(err)
		}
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
	const line = `\rule{1pt}{8pt}`
	list := `\begin{itemize}\item` + line + `\end{itemize}`
	box := func(body string) string { return `\begin{minipage}{200pt}` + body + `\end{minipage}` }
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
		{hsize: 0, sep: -max, n: 20, want: (-max + max) / 20, tooLarge: true},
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
