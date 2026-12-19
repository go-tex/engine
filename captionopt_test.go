package engine

import "testing"

// \caption[Short]{Long} is \@dblarg{\@caption\@captype} in latex.ltx: Long is
// typeset under the float ("Figure 1: Long text") and Short alone goes to the
// list of figures. The engine's one-argument \caption bound "[" to the argument,
// so the page read "Figure 1: [ Short]Long text" and the list entry was "[".
//
// The caption is set outside a float here (\@captype given by hand) so that it
// stays on the page the test reads.
func TestCaptionOptionalArgument(t *testing.T) {
	const fig = `\makeatletter\def\@captype{figure}\makeatother`
	const tab = `\makeatletter\def\@captype{table}\makeatother`
	for _, tc := range []struct{ name, body, want string }{
		{"short and long", fig + `\caption[Short]{Long text}\listoffigures`,
			"Figure1:LongtextListofFigures1Short1"},
		{"long only", fig + `\caption{Long text}\listoffigures`,
			"Figure1:LongtextListofFigures1Longtext1"},
		{"bracket inside braces", fig + `\caption[{a]b}]{Long text}\listoffigures`,
			"Figure1:LongtextListofFigures1a]b1"},
		{"table", tab + `\caption[Short]{Long text}\listoftables`,
			"Table1:LongtextListofTables1Short1"},
	} {
		e, err := compile([]byte(`\documentclass{article}\begin{document}`+tc.body+`\end{document}`), Options{Lenient: true})
		if err != nil {
			t.Fatal(err)
		}
		if got := mvlText(e.mvl); got != tc.want {
			t.Errorf("%s: page text %q, want %q", tc.name, got, tc.want)
		}
	}
}
