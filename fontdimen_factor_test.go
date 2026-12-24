// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"slices"
	"strings"
	"testing"
)

// TeX takes a factor before an internal dimen (tex.web §448, §455), \fontdimen among them:
// 0.5\fontdimen2\font is half the space. Before, .5\fontdimen2\font gave 0.5pt and
// 2\fontdimen2\font 2.0pt, because neither coerceInternalDimen nor isInternalDimen knew
// \fontdimen. The values are tectonic 0.17.0's on lmodern T1 at 10pt (\fontdimen2 =
// 3.33333pt, \fontdimen6 = 10.0pt).
func TestFactorBeforeFontdimen(t *testing.T) {
	e, err := compile([]byte(`\documentclass{article}\usepackage{lmodern}\usepackage[T1]{fontenc}\begin{document}`+
		`\makeatletter\normalfont\fontsize{10}{12}\selectfont`+
		`\dimen0=\fontdimen2\font \typeout{ROW:base=\the\dimen0}`+
		`\dimen0=0.5\fontdimen2\font \typeout{ROW:half=\the\dimen0}`+
		`\dimen0=.5\fontdimen2\font \typeout{ROW:dot=\the\dimen0}`+
		`\dimen0=2\fontdimen2\font \typeout{ROW:twice=\the\dimen0}`+
		`\dimen0=-3\fontdimen6\font \typeout{ROW:neg=\the\dimen0}`+
		`x\end{document}`), Options{Lenient: true})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range strings.Split(e.Diagnostics().Messages, "ROW:")[1:] {
		got = append(got, strings.TrimSpace(r))
	}
	want := []string{"base=3.33333pt", "half=1.66666pt", "dot=1.66666pt", "twice=6.66666pt", "neg=-30.0pt"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %q, tectonic %q", got, want)
	}
}
