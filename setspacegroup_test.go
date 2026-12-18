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
		if !strings.Contains(out, "[BS17.9945pt]") {
			t.Errorf("%s: %q, want [BS17.9945pt] (pdfTeX 17.99446pt)", name, out)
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
		"p22": {pre + `\doublespacing\begin{document}\begin{spacing}{1}\singlespacing x\end{spacing}` + mk + `\end{document}`, "[M23.9975pt/23.9975pt]"},
		"p11": {pre + `\onehalfspacing\begin{document}{\doublespacing x\par}` + mk + `\end{document}`, "[M17.9945pt/17.9945pt]"},
	} {
		out, _ := runLaTeX(t, c.src)
		if !strings.Contains(out, c.want) {
			t.Errorf("%s: %q, want %s", name, out, c.want)
		}
	}
}
