// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import "testing"

// A longtable carries its own \caption, and it is a TABLE's. The real package is
// a float-like environment that sets \@captype (longtable.sty's \LT@array), but
// here the body is collected and typeset as cells, so nothing set it:
// \csname the\@captype\endcsname froze over an UNDEFINED \@captype and the
// literal text "\the@captype" reached the page. Every \ref to such a table
// printed it too — 2303.18017 reads "more details in Table \the@captype" six
// times. Five corpus papers write a longtable, eight in all.
//
// tectonic renders the witness below "A: 1".
func TestLongtableCaptionIsATable(t *testing.T) {
	e := New()
	e.LoadLaTeX()
	e.SetFont(spMock{})
	src := `\documentclass{article}\hsize=300pt
\begin{document}
\begin{longtable}{ll}
\caption{a long table}
\label{t}
\\
a & b \\
\end{longtable}
\end{document}`
	if _, err := e.Run(src); err != nil {
		t.Fatal(err)
	}
	if got, want := e.labels["t"], "1"; got != want {
		t.Errorf("\\ref = %q, want %q", got, want)
	}
	if got, want := e.refTypes["t"], "table"; got != want {
		t.Errorf("type = %q, want %q", got, want)
	}
}

// The binding is SCOPED: a longtable inside a figure must not leave "table"
// behind for the figure's own caption.
func TestLongtableCaptypeIsScoped(t *testing.T) {
	e := New()
	e.LoadLaTeX()
	e.SetFont(spMock{})
	src := `\documentclass{article}\hsize=300pt
\begin{document}
\begin{figure}
\begin{longtable}{ll}
\caption{inner}\label{t}
\\
a & b \\
\end{longtable}
\caption{outer}\label{f}
\end{figure}
\end{document}`
	if _, err := e.Run(src); err != nil {
		t.Fatal(err)
	}
	if got, want := e.refTypes["t"], "table"; got != want {
		t.Errorf("inner type = %q, want %q", got, want)
	}
	if got, want := e.refTypes["f"], "figure"; got != want {
		t.Errorf("outer type = %q, want %q — the longtable's binding leaked", got, want)
	}
	// And the two counters are separate.
	if e.labels["t"] != "1" || e.labels["f"] != "1" {
		t.Errorf("numbers %q / %q, want 1 / 1 (a table counter and a figure counter)",
			e.labels["t"], e.labels["f"])
	}
}

// lineBoxes returns the width of every box that directly holds characters, that
// is every typeset line of text on the pages.
func lineBoxes(nodes []node, out *[]int) {
	for _, n := range nodes {
		b, ok := n.(*boxNode)
		if !ok {
			continue
		}
		direct := false
		for _, c := range b.list {
			switch c.(type) {
			case charNode, *charNode:
				direct = true
			}
		}
		if direct {
			*out = append(*out, b.width)
		}
		lineBoxes(b.list, out)
	}
}

// longtable.sty sets a longtable's caption in a \parbox[t] of \LTcapwidth, 4in by
// default (longtable.dtx, \LT@makecaption, read from latex3/latex2e
// required/tools). A caption longer than that wraps; left as a cell of column 1 it
// was ONE line as wide as the text and ran off the page. On 2303.18017 the
// reference wraps Table 3's caption to 9 lines, and the unwrapped one made the
// table 8 lines too short, so the next table landed a page early.
func TestLongtableCaptionWrapsAtLTcapwidth(t *testing.T) {
	e := New()
	e.LoadLaTeX()
	e.SetFont(spMock{})
	words := ""
	for i := 0; i < 60; i++ {
		words += "word "
	}
	src := `\documentclass{article}
\begin{document}
\begin{longtable}{ll}
\caption{` + words + `}\label{t}\\
a & b \\
\end{longtable}
\end{document}`
	if _, err := e.Run(src); err != nil {
		t.Fatal(err)
	}
	const fourIn = 289.08 * 65536 // 4in, in sp
	var widths []int
	for _, p := range e.Pages() {
		lineBoxes([]node{p}, &widths)
	}
	lines := 0
	for _, w := range widths {
		if d := float64(w) - fourIn; d > -65536 && d < 65536 {
			lines++
		}
	}
	if lines < 4 {
		t.Errorf("%d caption lines of width \\LTcapwidth (4in), want the caption wrapped over several: widths %v", lines, widths)
	}
	if got := e.labels["t"]; got != "1" {
		t.Errorf("\\ref = %q, want 1", got)
	}
}

// With the caption package loaded, ltcaption sets the caption in a
// \parbox[t]\linewidth (ltcaption.dtx, \caption@LT@make) and \LTcapwidth is not
// consulted: the caption runs the text width. 2303.18017 loads subcaption, and its
// reference wraps Table 3's caption to 9 lines at 370pt, not 12 at 4in.
func TestLongtableCaptionUnderCaptionPackageIsLinewidth(t *testing.T) {
	e := New()
	e.LoadLaTeX()
	e.SetFont(spMock{})
	words := ""
	for i := 0; i < 60; i++ {
		words += "word "
	}
	src := `\documentclass{article}
\usepackage{subcaption}
\begin{document}
\begin{longtable}{ll}
\caption{` + words + `}\\
a & b \\
\end{longtable}
\end{document}`
	if _, err := e.Run(src); err != nil {
		t.Fatal(err)
	}
	var widths []int
	for _, p := range e.Pages() {
		lineBoxes([]node{p}, &widths)
	}
	full, narrow := 0, 0
	for _, w := range widths {
		switch {
		case w == 345*65536:
			full++
		case w > 289*65536-65536 && w < 289*65536+65536*2:
			narrow++
		}
	}
	if narrow != 0 || full < 3 {
		t.Errorf("%d lines at 4in, %d at the text width, want the caption at \\linewidth: widths %v", narrow, full, widths)
	}
}

// fourInLines counts the lines of a typeset document whose box is 4in wide, the
// width longtable.sty gives a caption parbox (\LTcapwidth).
func fourInLines(t *testing.T, body string) int {
	t.Helper()
	e := New()
	e.LoadLaTeX()
	e.SetFont(spMock{})
	src := "\\documentclass{article}\n\\begin{document}\n\\begin{longtable}{ll}\n" + body + "\n\\end{longtable}\n\\end{document}"
	if _, err := e.Run(src); err != nil {
		t.Fatal(err)
	}
	const fourIn = 289.08 * 65536
	var widths []int
	for _, p := range e.Pages() {
		lineBoxes([]node{p}, &widths)
	}
	n := 0
	for _, w := range widths {
		if d := float64(w) - fourIn; d > -65536 && d < 65536 {
			n++
		}
	}
	return n
}

// Only a row that is a \caption alone is the caption. Any other row stays in the
// body, set as the table sets it: a cell, never a 4in parbox.
func TestLongtableOnlyACaptionRowIsLifted(t *testing.T) {
	long := ""
	for i := 0; i < 60; i++ {
		long += "word "
	}
	cases := map[string]string{
		"first row is data":           "a & b \\\\\n\\caption{" + long + "}\\\\",
		"first row is one data cell":  "a \\\\\nb & c \\\\",
		"caption beside another cell": "\\caption{" + long + "} & x \\\\\na & b \\\\",
		"empty first row":             "\\\\\na & b \\\\",
	}
	for name, body := range cases {
		if n := fourInLines(t, body); n != 0 {
			t.Errorf("%s: %d lines of 4in, want the row left in the body", name, n)
		}
	}
	if n := fourInLines(t, "\\caption{"+long+"}\\\\\na & b \\\\"); n < 4 {
		t.Errorf("control: a lone caption row gave %d lines of 4in, want it lifted and wrapped", n)
	}
}

// A row item with no cell at all (the parser does not build one today, but the
// item type allows it) is data: it is not a caption, and it must not be indexed.
func TestLongtableCaptionSurvivesACellessRow(t *testing.T) {
	items := []tabItem{{}}
	got, caption := longtableCaption(items)
	if caption != nil || len(got) != 1 {
		t.Errorf("got %d items and caption %v, want the row kept and no caption", len(got), caption)
	}
}

// glueWidth returns the width of a glue node, in either spelling the engine uses.
func glueWidth(n node) (int, bool) {
	switch g := n.(type) {
	case glueNode:
		return g.spec.width, true
	case *glueNode:
		return g.spec.width, true
	}
	return 0, false
}

// captionParboxes returns the vertical lists of the longtable caption parboxes:
// boxes 4in wide that hold typeset lines.
func captionParboxes(nodes []node, out *[]*boxNode) {
	for _, n := range nodes {
		b, ok := n.(*boxNode)
		if !ok {
			continue
		}
		if d := float64(b.width) - 289.08*65536; d > -65536 && d < 65536 {
			for _, c := range b.list {
				if cb, ok := c.(*boxNode); ok && cb.width == b.width {
					*out = append(*out, b)
					break
				}
			}
		}
		captionParboxes(b.list, out)
	}
}

// \LT@makecaption (longtable.dtx) ends the parbox with \vskip\baselineskip and has
// no \abovecaptionskip nor \belowcaptionskip, though the engine's \caption adds
// both: the box ends in 12pt of glue (article, 10pt) and holds no 10pt skip.
func TestLongtableCaptionBoxGlueIsThatOfLTmakecaption(t *testing.T) {
	e := New()
	e.LoadLaTeX()
	e.SetFont(spMock{})
	long := ""
	for i := 0; i < 60; i++ {
		long += "word "
	}
	src := "\\documentclass{article}\n\\begin{document}\n\\begin{longtable}{ll}\n\\caption{" + long + "}\\\\\na & b \\\\\n\\end{longtable}\n\\end{document}"
	if _, err := e.Run(src); err != nil {
		t.Fatal(err)
	}
	var boxes []*boxNode
	for _, p := range e.Pages() {
		captionParboxes([]node{p}, &boxes)
	}
	if len(boxes) == 0 {
		t.Fatal("no caption parbox found")
	}
	b := boxes[0]
	if w, ok := glueWidth(b.list[len(b.list)-1]); !ok || w != 12*65536 {
		t.Errorf("last node of the caption box = %T width %d, want glue of \\baselineskip (12pt)", b.list[len(b.list)-1], w)
	}
	for _, c := range b.list {
		if w, ok := glueWidth(c); ok && w == 10*65536 {
			t.Errorf("caption box holds a 10pt glue: \\abovecaptionskip must not be added")
		}
	}
}

// Rules and markers before the caption do not make the row any less the first
// one, and a \caption in a duplicate \endfoot group, which longtableRows drops, is
// not printed: one caption, counter 1, \ref 1.
func TestLongtableCaptionAfterRuleAndInDroppedFoot(t *testing.T) {
	long := ""
	for i := 0; i < 60; i++ {
		long += "word "
	}
	if n := fourInLines(t, "\\hline\n\\caption{"+long+"}\\\\\na & b \\\\"); n < 4 {
		t.Errorf("caption after \\hline gave %d lines of 4in, want it lifted", n)
	}
	e := New()
	e.LoadLaTeX()
	e.SetFont(spMock{})
	src := `\documentclass{article}
\begin{document}
\begin{longtable}{ll}
\caption{FootCap}\\
\endfoot
\caption{LastFootCap}\label{t}\\
\endlastfoot
a & b \\
\end{longtable}
\end{document}`
	if _, err := e.Run(src); err != nil {
		t.Fatal(err)
	}
	if got := e.labels["t"]; got != "1" {
		t.Errorf("\\ref = %q, want 1 (the dropped foot's caption must not count)", got)
	}
}
