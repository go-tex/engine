// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// \FloatBarrier at a page start flushes the floats \@doclearpage moved to \@deferlist
// (the top and bottom lists first) through \@makefcolumn, which packs them on float
// pages with neither the fraction test nor the p bit (latex.ltx \@makefcolumn:
// \@fpmin -\maxdimen, \@testfp \@gobble). Three [t] floats of 60pt+caption fit one float
// page together: pdflatex gives 3 pages for this source, the first review's 37
// regressions gave 4 (each top float on a page of its own).
func TestFloatBarrierPageStartPacksFloatsOnOneFloatPage(t *testing.T) {
	var b strings.Builder
	b.WriteString(`\documentclass{article}\usepackage{placeins}\begin{document}` + "\n")
	b.WriteString(wlines(1, 44, ""))
	for _, c := range []string{"A", "B", "C"} {
		b.WriteString(`\begin{figure}[t]\rule{1cm}{60pt}\caption{` + c + `}\end{figure}` + "\n")
	}
	b.WriteString(wlines(45, 46, ""))
	b.WriteString(`\FloatBarrier` + "\n")
	b.WriteString(wlines(47, 60, ""))
	b.WriteString(`\end{document}`)
	withTempDir(t, map[string]string{"placeins.sty": placeinsSty(false, false, false)}, func() {
		e, err := compile([]byte(b.String()), Options{Lenient: true})
		if err != nil {
			t.Fatal(err)
		}
		if n := len(e.Pages()); n != 3 {
			t.Errorf("%d pages, pdflatex gives 3", n)
		}
	})
}
