// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// \parsep inside list environments (latex.ltx:14223-14244 \list sets \parskip to
// \parsep after the level's \@list<n> defaults; l.14354-14374 \@item). pdfTeX
// 1.40.26 on offload-ccdps-4, article class; yMin of each text line in big
// points, the page number last. The engine's baselines are TeX points, so each
// gap is scaled by 72.27/72.
func TestListParsep(t *testing.T) {
	cases := []struct {
		name, opt, body string
		yMin            []float64
	}{
		{"itemize 10pt", "10pt",
			`Aaaa\par\begin{itemize}\item Bbbb\par Bbb2\item Cccc\end{itemize}\noindent Dddd`,
			[]float64{127.850956, 149.768956, 165.708956, 185.633956, 207.551956}},
		{"itemize 11pt", "11pt",
			`Aaaa one\par\begin{itemize}\item Bbbb two\par Bbb2 two\item Cccc three\end{itemize}\noindent Dddd four`,
			[]float64{133.171085, 158.676085, 176.708085, 199.224085, 224.728085}},
		{"itemize 12pt", "12pt",
			`Aaaa one\par\begin{itemize}\item Bbbb two\par Bbb2 two\item Cccc three\end{itemize}\noindent Dddd four`,
			[]float64{129.457091, 156.854091, 176.281091, 200.690091, 228.087091}},
		{"nested itemize", "10pt",
			`Aaaa\par\begin{itemize}\item Bbbb\par Bbb2\begin{itemize}\item Cccc\par Ccc2\item Dddd\end{itemize}\item Eeee\end{itemize}\noindent Ffff`,
			[]float64{127.850956, 149.768956, 165.708956, 185.633956, 199.581956, 215.521956, 235.446956, 257.364956}},
		{"nested enumerate itemize enumerate", "10pt",
			`Aaaa\par\begin{enumerate}\item Bbbb\par Bbb2\begin{itemize}\item Cccc\par Ccc2\begin{enumerate}\item Dddd\par Ddd2\item Eeee\end{enumerate}\item Ffff\end{itemize}\item Gggg\end{enumerate}\noindent Hhhh`,
			[]float64{127.850956, 149.768956, 165.708956, 185.633956, 199.581956, 215.521956, 227.476956, 241.424956, 257.364956, 277.289956, 299.207956}},
		// \parsep changed inside the list comes too late: \list has set \parskip.
		{"parsep changed in the list", "10pt",
			`Aaaa\par\begin{itemize}\setlength\parsep{10pt}\item Bbbb\par Bbb2\item Cccc\end{itemize}\noindent Dddd`,
			[]float64{127.850956, 149.768956, 165.708956, 185.633956, 207.551956}},
		{"parskip changed in the list", "10pt",
			`Aaaa\par\begin{itemize}\setlength\parskip{10pt}\item Bbbb\par Bbb2\item Cccc\end{itemize}\noindent Dddd`,
			[]float64{127.850956, 149.768956, 171.686956, 197.588956, 219.506956}},
		{"negative vskip before item", "10pt",
			`Aaaa\par\begin{itemize}\item Bbbb\vskip-5pt\item Cccc\vskip-5pt\item Dddd\end{itemize}\noindent Eeee`,
			[]float64{127.850956, 149.768956, 169.693956, 189.618956, 211.536956}},
		{"positive vskip before item", "10pt",
			`Aaaa\par\begin{itemize}\item Bbbb\vskip5pt\item Cccc\vskip2pt\item Dddd\end{itemize}\noindent Eeee`,
			[]float64{127.850956, 149.768956, 170.689956, 190.615956, 212.532956}},
		// enumitem zeroes \parsep, and \list's \parskip follows it.
		{"enumitem noitemsep", "10pt,enumitem",
			`Aaaa\par\begin{itemize}[noitemsep]\item Bbbb\par Bbb2\item Cccc\end{itemize}\noindent Dddd`,
			[]float64{127.850956, 149.768956, 161.723956, 173.678956, 195.596956}},
		// itemsep=<dim> sets \itemsep alone (enumitem.sty l.247): \parsep and \parskip
		// keep the level's value, so the paragraph break inside the item stays 15.94.
		{"enumitem itemsep 10pt", "10pt,enumitem",
			`Aaaa\par\begin{itemize}[itemsep=10pt]\item Bbbb\par Bbb2\item Cccc\end{itemize}\noindent Dddd`,
			[]float64{127.850956, 149.768956, 165.708956, 191.611956, 213.529956}},
		{"enumitem nosep", "10pt,enumitem",
			`Aaaa\par\begin{itemize}[nosep]\item Bbbb\par Bbb2\item Cccc\end{itemize}\noindent Dddd`,
			[]float64{127.850956, 139.805956, 151.760956, 163.715956, 175.671956}},
		{"description", "10pt",
			`Aaaa\par\begin{description}\item[X] Bbbb\par Bbb2\item[Y] Cccc\end{description}\noindent Dddd`,
			[]float64{127.850956, 149.768956, 165.708956, 185.633956, 207.551956}},
		{"list with \\listparindent and \\parsep", "10pt",
			`Aaaa\par\begin{list}{}{\listparindent 20pt \setlength\parsep{6pt}}\item Bbbb\par Bbb2\item Cccc\end{list}\noindent Dddd`,
			[]float64{127.850956, 149.768956, 167.700956, 189.618956, 211.536956}},
		{"quote quotation center verse", "10pt",
			`Aaaa\par\begin{quote}Bbbb\par Bbb2\end{quote}\noindent Cccc\par\begin{quotation}Dddd\par Ddd2\end{quotation}\noindent Eeee\par\begin{center}Ffff\par Fff2\end{center}\noindent Gggg\par\begin{verse}Hhhh\\ Hhh2\end{verse}\noindent Iiii`,
			[]float64{127.850956, 149.768956, 165.708956, 187.626956, 209.544956, 221.499956, 243.417956, 265.334956, 277.290956, 299.207956, 321.125956, 333.080956, 354.998956}},
		// An OUTER \parskip (colm2026 sets .5pc) is part of a \list's opening space
		// (itemize, description) but not of center's: adding it to center opened it
		// 6pt too far and pushed 2604.01487's Figure 1 caption off its page. (quote and
		// verse are bespoke here and do not take it: a gap that predates this change.)
		{"outer parskip .5pc", "10pt",
			`\parskip .5pc Aaaa\par\begin{center}Bbbb\end{center}\noindent Cccc\par\begin{description}\item[X] Dddd\par Dd2\item[Y] Dd3\end{description}\noindent Eeee\par\begin{itemize}\item Hhhh\par Hh2\item Hh3\end{itemize}\noindent Iiii`,
			[]float64{127.850956, 155.745956, 183.641956, 211.536956, 227.476956, 247.402956, 275.297956, 303.192956, 319.133956, 339.058956, 366.953956}},
	}
	for _, c := range cases {
		opt, pkg, _ := strings.Cut(c.opt, ",")
		if pkg != "" {
			pkg = `\usepackage{` + pkg + `}`
		}
		src := `\documentclass[` + opt + `]{article}` + pkg + `\begin{document}\noindent ` + c.body + `\end{document}`
		pages, err := CompileToSVGPages([]byte(src), Options{})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		ys := baselineYs(t, pages[0])
		if len(ys) != len(c.yMin)+1 { // the text lines, then the page number
			t.Errorf("%s: %d baselines %v, want %d", c.name, len(ys), ys, len(c.yMin)+1)
			continue
		}
		for i := 1; i < len(c.yMin); i++ {
			want := (c.yMin[i] - c.yMin[i-1]) * 72.27 / 72
			if got := ys[i] - ys[i-1]; got < want-0.02 || got > want+0.02 {
				t.Errorf("%s: gap %d = %.3fpt, want %.3f (baselines %v)", c.name, i, got, want, ys)
			}
		}
	}
}
