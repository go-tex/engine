package engine

import (
	"strings"
	"testing"
)

// A direct assignment to \baselineskip is not a line-spacing request: the next
// size command (\selectfont) replaces it with \baselinestretch times the size's own
// skip. The engine recovers the stretch as the ratio of \baselineskip to the
// single-spaced reference, so a direct 18pt read as a 1.5 stretch and multiplied
// every later size. pdfTeX (TeX Live 2025), 12pt report + setspace, \the\baselineskip:
// A 18.0pt after \setlength{\baselineskip}{18pt}; B 13.6pt after \small; C 14.5pt
// after \normalsize; D 13.6pt after a group's assignment and \small; E 14.5pt after
// the group; F 16.87756pt after \onehalfspacing, a direct 30pt and \small; G 17.99446pt
// after \normalsize; H 29.0pt after \setstretch{2}. F is 0.00005pt off (16.87761pt):
// the engine's stretch is rounded to scaled points before it multiplies.
func TestDirectBaselineskipIsNotAStretch(t *testing.T) {
	src := `\documentclass[12pt]{report}\usepackage{setspace}\begin{document}` +
		`\setlength{\baselineskip}{18pt}\typeout{[A\the\baselineskip]}` +
		`\small\typeout{[B\the\baselineskip]}\par\normalsize\typeout{[C\the\baselineskip]}` +
		`{\setlength{\baselineskip}{18pt}\small x\par\typeout{[D\the\baselineskip]}}` +
		`\typeout{[E\the\baselineskip]}` +
		`\onehalfspacing\setlength{\baselineskip}{30pt}\small\typeout{[F\the\baselineskip]}` +
		`\normalsize\typeout{[G\the\baselineskip]}\setstretch{2}\typeout{[H\the\baselineskip]}\end{document}`
	out, _ := runLaTeX(t, src)
	for _, w := range []string{"[A18.0pt]", "[B13.6pt]", "[C14.5pt]", "[D13.6pt]", "[E14.5pt]", "[F16.87761pt]", "[G17.9945pt]", "[H29.0pt]"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %s in %q", w, out)
		}
	}
}
