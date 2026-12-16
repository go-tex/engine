package engine

import (
	"strings"
	"testing"
)

// \ProcessOptions runs the class's DECLARED options in declaration order (ltclass.dtx
// \@options), whatever order the document wrote them in; \ProcessOptions* runs them in
// the order the document wrote them. Options the class never declared come after, in
// the document's order, through \DeclareOption*.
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
