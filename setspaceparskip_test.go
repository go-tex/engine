// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import "testing"

// \par in an \hbox does nothing, and \spacing's \par is that one. pdfTeX 1.40.26:
// Aaaa, BbbbCccc and Dddd share one line (yMin 127.850956), Eeee follows at
// 139.805956 (12pt), then the page number.
func TestParInAnHboxDoesNothing(t *testing.T) {
	src := `\documentclass{article}\begin{document}\noindent
Aaaa \hbox{Bbbb\par Cccc} Dddd\par\noindent Eeee\end{document}`
	pages, err := CompileToSVGPages([]byte(src), Options{})
	if err != nil {
		t.Fatal(err)
	}
	ys := baselineYs(t, pages[0])
	if len(ys) != 3 {
		t.Fatalf("%d baselines %v, want 3 (one line, Eeee, the page number)", len(ys), ys)
	}
	if got := ys[1] - ys[0]; got < 11.98 || got > 12.02 {
		t.Errorf("gap = %.3fpt, want 12 (baselines %v)", got, ys)
	}
}

// \restore@spacing reads \vskip-\parskip AFTER \endgroup (setspace.sty:521), so it
// is the OUTER \parskip, and its \par is the primitive's, which forgets the
// \parskip a display suppressed (doPar). pdfTeX 1.40.26 on
// offload-ccdps-4, article 10pt + setspace, \parskip 10pt where stated; yMin of the
// text lines in big points, converted here to TeX points (x 72.27/72):
//
//	inner       Aaaa 127.850956 Bbbb 161.723956 Cccc 195.596956 Dddd 207.551956  -> 34 34 12
//	outer       Aaaa 127.850956 Bbbb 151.760956 Cccc 175.671956 Dddd 197.588956  -> 24 24 22
//	display in  Aaaa 127.850956 x 139.805956 Wbb 179.656956 Cccc 213.529956      -> 12 40 34
//	display out Aaaa 127.850956 x 139.805956 Wee 167.700956 Cccc 189.618956      -> 12 28 22
func TestSpacingEnvironmentParskipAndDisplay(t *testing.T) {
	const pre = `\documentclass{article}\usepackage{setspace}\begin{document}`
	cases := []struct {
		name, body string
		want       []float64
	}{
		{"parskip set inside only",
			`\noindent Aaaa one\par\begin{spacing}{2}\setlength\parskip{10pt}Bbbb two\par\end{spacing}\noindent Cccc three\par\noindent Dddd four`,
			[]float64{34, 34, 12}},
		{"parskip set outside only",
			`\setlength\parskip{10pt}\noindent Aaaa one\par\begin{spacing}{2}\setlength\parskip{0pt}Bbbb two\par\end{spacing}\noindent Cccc three\par\noindent Dddd four`,
			[]float64{24, 24, 22}},
		{"display just before begin",
			`\setlength\parskip{10pt}\noindent Aaaa one\[x\]\begin{spacing}{2}Wbb two\par\end{spacing}\noindent Cccc three`,
			[]float64{12, 40, 34}},
		{"display just before end",
			`\setlength\parskip{10pt}\noindent \begin{spacing}{1}Aaaa one\[x\]\end{spacing}Wee two\par\noindent Cccc three`,
			[]float64{12, 28, 22}},
	}
	for _, c := range cases {
		pages, err := CompileToSVGPages([]byte(pre+c.body+`\end{document}`), Options{})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		ys := baselineYs(t, pages[0])
		if len(ys) < len(c.want)+1 {
			t.Fatalf("%s: %d baselines %v", c.name, len(ys), ys)
		}
		for i, w := range c.want {
			if got := ys[i+1] - ys[i]; got < w-0.02 || got > w+0.02 {
				t.Errorf("%s: gap %d = %.3fpt, want %.3f (baselines %v)", c.name, i+1, got, w, ys)
			}
		}
	}
}
