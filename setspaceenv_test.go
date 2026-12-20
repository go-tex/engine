// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"fmt"
	"testing"
)

// The singlespace, singlespace*, onehalfspace and doublespace environments
// (setspace.sty:489-546). pdfTeX 1.40.26 on offload-ccdps-4, article 10pt +
// setspace; yMin of each text line in big points (the engine's baselines are TeX
// points, so the gaps are scaled by 72.27/72). Each document is
//
//	Aaaa one \par <env> Bbbb two \par Bbb2 two </env> \noindent Cccc three \par \noindent Dddd four
//
// and each line lists the lines' yMin, one per baseline.
func TestSpacingEnvironments(t *testing.T) {
	const doc = `\noindent Aaaa one\par%s Bbbb two\par Bbb2 two%s\noindent Cccc three\par\noindent Dddd four`
	cases := []struct {
		name, pre, begin, end string
		yMin                  []float64
	}{
		{"doublespace", "", `\begin{doublespace}`, `\end{doublespace}`,
			[]float64{127.850956, 147.779956, 167.709956, 187.638956, 199.593956}},
		{"onehalfspace", "", `\begin{onehalfspace}`, `\end{onehalfspace}`,
			[]float64{127.850956, 142.794956, 157.738956, 172.682956, 184.637956}},
		{"onehalfspace with parskip 10pt", `\setlength\parskip{10pt}`, `\begin{onehalfspace}`, `\end{onehalfspace}`,
			[]float64{127.850956, 152.756956, 177.663956, 202.570956, 224.487956}},
		{"singlespace in \\doublespacing", `\doublespacing`, `\begin{singlespace}`, `\end{singlespace}`,
			[]float64{127.850956, 147.779956, 159.734956, 179.664956, 199.593956}},
		// singlespace* has no \par at its start: Bbbb joins Aaaa's line.
		{"singlespace* in \\doublespacing", `\doublespacing`, `\begin{singlespace*}`, `\end{singlespace*}`,
			[]float64{127.850956, 139.805956, 153.757956, 173.686956}},
	}
	for _, c := range cases {
		src := `\documentclass{article}\usepackage{setspace}` + c.pre + `\begin{document}` +
			fmt.Sprintf(doc, c.begin, c.end) + `\end{document}`
		pages, err := CompileToSVGPages([]byte(src), Options{})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		ys := baselineYs(t, pages[0])
		if len(ys) != len(c.yMin)+1 { // the text lines, then the page number
			t.Fatalf("%s: %d baselines %v, want %d", c.name, len(ys), ys, len(c.yMin)+1)
		}
		for i := 1; i < len(c.yMin); i++ {
			want := (c.yMin[i] - c.yMin[i-1]) * 72.27 / 72
			if got := ys[i] - ys[i-1]; got < want-0.02 || got > want+0.02 {
				t.Errorf("%s: gap %d = %.3fpt, want %.3f (baselines %v)", c.name, i, got, want, ys)
			}
		}
	}
}
