package engine

import "testing"

// `$$` met in VERTICAL mode — the first thing after a \par, or the first thing in a
// \vbox — is not a bare display. tex.web §1138 turns it into the start of a paragraph
// (back_input, then new_graf), so the paragraph opens with its \parindent box, and
// init_math (§1145) ends it with line_break because head≠tail: the indent box alone
// makes one EMPTY line, which takes \baselineskip like any other line. Only
// `\noindent$$` (head=tail, pop_nest) has no such line. The engine skipped the line,
// so a display after a \par came out 12pt short, and a display first in a box 7.6pt.
//
// \ht of the \vbox, hsize 345pt, \abovedisplayshortskip=0pt, \belowdisplayshortskip=6pt:
//
//	                                 tectonic 0.17.0   before    after
//	AAA \par $$x$$ BBB                    49.16        37.16    49.16
//	$$x$$ \noindent BBB                   30.0         22.42    30.0
//	\noindent AAA$$x$$ BBB (short)        37.16        37.16    37.16   (control)
//	\noindent AAA\hbox to 345pt{}$$x$$    51.16        51.16    51.16   (control, long skips)
//
// The two controls start the paragraph themselves, so they must not move.
// gotex:reference tectonic 0.17.0 -- \ht of the \vbox: 49.16pt (display after \par), 30.0pt (display first), controls 37.16pt / 51.16pt (go-tex/engine#677)
func TestDisplayInVboxStartsAParagraph(t *testing.T) {
	const src = `\documentclass{article}\newbox\bx\begin{document}` +
		`\setbox\bx=\vbox{\hsize=345pt\noindent AAA\par$$x$$\noindent BBB\par}APAR=\the\ht\bx\par` +
		`\setbox\bx=\vbox{\hsize=345pt$$x$$\noindent BBB\par}FRST=\the\ht\bx\par` +
		`\setbox\bx=\vbox{\hsize=345pt\noindent AAA$$x$$\noindent BBB\par}SHRT=\the\ht\bx\par` +
		`\setbox\bx=\vbox{\hsize=345pt\noindent AAA\hbox to 345pt{}$$x$$\noindent BBB\par}LONG=\the\ht\bx\par` +
		`\end{document}`
	got := printedDimens(t, onePage(t, src))
	t.Logf("%v", got)
	for _, c := range []struct {
		name string
		want float64
	}{{"APAR", 49.16}, {"FRST", 30.0}, {"SHRT", 37.16}, {"LONG", 51.16}} {
		v, ok := got[c.name]
		if !ok {
			t.Errorf("%s= was not printed", c.name)
			continue
		}
		if d := v - c.want; d > 0.01 || d < -0.01 {
			t.Errorf("%s: \\ht = %.2fpt, tectonic says %.2fpt", c.name, v, c.want)
		}
	}
}
