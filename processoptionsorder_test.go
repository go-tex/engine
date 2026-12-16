package engine

import (
	"strings"
	"testing"
)

// \ProcessOptions runs the class's DECLARED options in declaration order (ltclass.dtx
// \@options), whatever order the document wrote them in; \ProcessOptions* runs them in
// the order the document wrote them. Options the class never declared come after, in
// the document's order, through \DeclareOption*.
//
// The largest-declared-size rule follows the same switch: a class that calls
// \ProcessOptions* keeps the LAST size named. pdfTeX (TeX Live 2025) \the\baselineskip with
// memoir.cls (:702 \ProcessOptions*): [12pt,10pt] 12.0pt, [12pt,11pt] 13.6pt, [10pt,12pt]
// 14.5pt; with a plain \ProcessOptions the largest wins (article [12pt,10pt] 14.5pt).
func TestProcessOptionsStarKeepsTheLastSize(t *testing.T) {
	sizes := `\DeclareOption{10pt}{}\DeclareOption{11pt}{}\DeclareOption{12pt}{}`
	withTempDir(t, map[string]string{
		"plainsz.cls": sizes + `\ProcessOptions\relax`,
		"starsz.cls":  sizes + `\ProcessOptions*\relax`,
	}, func() {
		for _, c := range []struct{ class, opts, want string }{
			{"starsz", "12pt,10pt", "[BS12.0pt]"},
			{"starsz", "12pt,11pt", "[BS13.6pt]"},
			{"starsz", "10pt,12pt", "[BS14.5pt]"},
			{"plainsz", "12pt,10pt", "[BS14.5pt]"},
			{"plainsz", "12pt,11pt", "[BS14.5pt]"},
		} {
			out, _ := runLaTeX(t, `\documentclass[`+c.opts+`]{`+c.class+`}\begin{document}\typeout{[BS\the\baselineskip]}\end{document}`)
			if !strings.Contains(out, c.want) {
				t.Errorf("%s [%s]: %q, want %s", c.class, c.opts, out, c.want)
			}
		}
	})
}

func TestProcessOptionsOrder(t *testing.T) {
	decl := `\DeclareOption{a}{\message{[RUN-a]}}\DeclareOption{b}{\message{[RUN-b]}}` +
		`\DeclareOption*{\message{[RUN-\CurrentOption]}}`
	withTempDir(t, map[string]string{
		"plain.cls": decl + `\ProcessOptions\relax`,
		"star.cls":  decl + `\ProcessOptions*\relax`,
	}, func() {
		for _, c := range []struct{ class, want string }{
			{"plain", "[RUN-a][RUN-b][RUN-z]"},
			{"star", "[RUN-z][RUN-b][RUN-a]"},
		} {
			out, _ := runLaTeX(t, `\documentclass[z,b,a]{`+c.class+`}`)
			if got := strings.ReplaceAll(strings.ReplaceAll(out, "\n", ""), " ", ""); !strings.Contains(got, c.want) {
				t.Errorf("%s with [z,b,a]: %q, want %s in that order", c.class, out, c.want)
			}
		}
	})
}
