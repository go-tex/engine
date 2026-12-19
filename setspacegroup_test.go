package engine

import (
	"strings"
	"testing"
)

// setspace.sty defines \singlespacing, \onehalfspacing and \doublespacing with
// \renewcommand{\baselinestretch}, which is group-local: a use inside a group, or inside
// the titlepage environment (wsemclassic's \maketitle ends its titlepage with
// \doublespacing), ends with the group. pdfTeX (TeX Live 2025) \the\baselineskip after
// [12pt]{report} + setspace + \onehalfspacing, with \doublespacing used in a group or in
// a titlepage: 17.99446pt, as before the group. The engine leaked 23.9975pt.
func TestNamedSetspaceCommandEndsWithItsGroup(t *testing.T) {
	pre := `\documentclass[12pt]{report}\usepackage{setspace}\onehalfspacing`
	for name, body := range map[string]string{
		"begingroup": `\begingroup\doublespacing\endgroup`,
		"titlepage":  `\begin{titlepage}\singlespacing x\par\vskip 1em\doublespacing y\end{titlepage}`,
		"braces":     `{\singlespacing x}`,
	} {
		out, _ := runLaTeX(t, pre+`\begin{document}`+body+`\typeout{[BS\the\baselineskip]}\end{document}`)
		if !strings.Contains(out, "[BS17.99446pt]") {
			t.Errorf("%s: %q, want [BS17.99446pt]", name, out)
		}
	}
}

// A named command inside the spacing environment: the environment is a group and
// the command is group-local, so both restores replay LIFO and the skip after
// \end{spacing} is the one before \begin{spacing}. pdfTeX (TeX Live 2025), 12pt
// report, \the\baselineskip / \the\normalbaselineskip after the environment:
// p09 14.5pt / 14.5pt, p22 23.99748pt / 23.99748pt; after a group holding
// \doublespacing, \normalbaselineskip is back too (p11 17.99446pt).
func TestSpacingEnvironmentWithNamedCommandInside(t *testing.T) {
	pre := `\documentclass[12pt]{report}\usepackage{setspace}`
	mk := `\typeout{[M\the\baselineskip/\the\normalbaselineskip]}`
	for name, c := range map[string]struct{ src, want string }{
		"p09": {pre + `\begin{document}\begin{spacing}{2}\onehalfspacing x\end{spacing}` + mk + `\end{document}`, "[M14.5pt/14.5pt]"},
		"p22": {pre + `\doublespacing\begin{document}\begin{spacing}{1}\singlespacing x\end{spacing}` + mk + `\end{document}`, "[M23.99748pt/23.99748pt]"},
		"p11": {pre + `\onehalfspacing\begin{document}{\doublespacing x\par}` + mk + `\end{document}`, "[M17.99446pt/17.99446pt]"},
	} {
		out, _ := runLaTeX(t, c.src)
		if !strings.Contains(out, c.want) {
			t.Errorf("%s: %q, want %s", name, out, c.want)
		}
	}
}

// setspace.sty:525-531 puts the group inside the environment's own code, \spacing
// being \par\begingroup\setstretch{#1} and \endspacing closing it through
// \restore@spacing, so the bare commands restore without a \begin around them.
// pdfTeX (TeX Live 2025), 12pt report: \the\baselineskip after
// \spacing{2}x\par\endspacing is 14.5pt, and inside it 29.0pt.
func TestBareSpacingCommandsRestore(t *testing.T) {
	pre := `\documentclass[12pt]{report}\usepackage{setspace}\begin{document}`
	out, _ := runLaTeX(t, pre+`\spacing{2}\typeout{[IN\the\baselineskip]}x\par\endspacing\typeout{[OUT\the\baselineskip]}\end{document}`)
	for _, want := range []string{"[IN29.0pt]", "[OUT14.5pt]"} {
		if !strings.Contains(out, want) {
			t.Errorf("%q, want %s", out, want)
		}
	}
}

// The factor is multiplied the way TeX does it: the decimal is rounded to a 16.16
// number first (tex.web round_decimals), so 14.5pt x 1.241 is 1179285sp and
// x 1.655 is 1572699sp — pdfTeX's 17.99446pt and 23.99748pt, not what a float gives.
func TestStretchUsesTeXDecimalArithmetic(t *testing.T) {
	for _, c := range []struct {
		v    int
		s    string
		want int
	}{
		{950272, "1.241", 1179285},
		{950272, "1.655", 1572699},
		{950272, "1", 950272},
		{950272, "2", 1900544},
		{950272, ".5", 475136},
		{950272, "1.5", 1425408},
	} {
		if got, ok := texMulDecimal(c.v, c.s); !ok || got != c.want {
			t.Errorf("texMulDecimal(%d, %q) = %d, %v; want %d", c.v, c.s, got, ok, c.want)
		}
	}
	// "16383" is the largest integer part TeX accepts; the rest are not decimals.
	if got, ok := texMulDecimal(1, "16383"); !ok || got != 16383 {
		t.Errorf("texMulDecimal(1, 16383) = %d, %v", got, ok)
	}
	for _, s := range []string{"1e3", "", ".", "16384", "99999999999999999999", "1.2.3", "-1", "a"} {
		if _, ok := texMulDecimal(1, s); ok {
			t.Errorf("texMulDecimal accepted %q", s)
		}
	}
}
