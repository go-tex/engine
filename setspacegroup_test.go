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
