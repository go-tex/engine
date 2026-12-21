// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strconv"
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
		// \setlist (enumitem.sty \enit@setlist) stores options every later list
		// applies before its own; nolistsep is nosep's older spelling. The values
		// below are tectonic 0.17.0 (XeTeX, same article.cls and enumitem.sty).
		{"setlist nosep", "10pt,enumitem",
			`\setlist{nosep}Aaaa\par\begin{itemize}\item Bbbb\par Bbb2\item Cccc\end{itemize}\noindent Dddd`,
			[]float64{126.734742, 138.689912, 150.645082, 162.600252, 174.555422}},
		{"setlist noitemsep", "10pt,enumitem",
			`\setlist{noitemsep}Aaaa\par\begin{itemize}\item Bbbb\par Bbb2\item Cccc\end{itemize}\noindent Dddd`,
			[]float64{126.734742, 148.652552, 160.607722, 172.562892, 194.480702}},
		{"setlist parsep 0pt", "10pt,enumitem",
			`\setlist{parsep=0pt}Aaaa\par\begin{itemize}\item Bbbb\par Bbb2\item Cccc\end{itemize}\noindent Dddd`,
			[]float64{126.734742, 148.652552, 160.607722, 176.547942, 198.465752}},
		{"setlist for itemize only", "10pt,enumitem",
			`\setlist[enumerate]{nosep}Aaaa\par\begin{itemize}\item Bbbb\par Bbb2\item Cccc\end{itemize}\noindent Dddd`,
			[]float64{127.850956, 149.768956, 165.708956, 185.633956, 207.551956}},
		// \setlist* appends to what is stored for the SAME target, so noitemsep
		// survives (oracle s6.tex: [itemize,1]; same lists at level 1). topsep=0pt
		// keeps \partopsep 2pt.
		{"setlist star appends", "10pt,enumitem",
			`\setlist[itemize]{noitemsep}\setlist*[itemize]{topsep=0pt}Aaaa\par\begin{itemize}\item Bbbb\par Bbb2\item Cccc\end{itemize}\noindent Dddd`,
			[]float64{126.734742, 140.682442, 152.637612, 164.592782, 178.540482}},
		// Defaults for every list and for itemize COMBINE, most general first
		// (enumitem: same lists as s6.tex, so the same baselines).
		{"setlist all then kind", "10pt,enumitem",
			`\setlist{noitemsep}\setlist[itemize]{topsep=0pt}Aaaa\par\begin{itemize}\item Bbbb\par Bbb2\item Cccc\end{itemize}\noindent Dddd`,
			[]float64{126.734742, 140.682442, 152.637612, 164.592782, 178.540482}},
		{"enumitem nolistsep", "10pt,enumitem",
			`Aaaa\par\begin{itemize}[nolistsep]\item Bbbb\par Bbb2\item Cccc\end{itemize}\noindent Dddd`,
			[]float64{126.734742, 138.689912, 150.645082, 162.600252, 174.555422}},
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

// enumitem's leftmargin=* (enumitem.sty \enit@calcleft) sizes \leftmargin to the
// label's own width plus \labelsep, so the label starts at the outer margin and the
// text right after it. Before, the `*` was composed as a literal character. pdfTeX
// 1.40.26, article 10pt, x relative to an indented "Para" (\parindent 15pt): the
// label at -15.00, the text at -5.00 after \textbullet (5pt) and -2.22 after "1."
// (7.78pt).
//
// The engine's text-mode bullet is 7.78pt wide where pdflatex's \ensuremath\bullet
// is 5pt (a separate defect), so the itemize text is checked against the label
// width the engine itself measures: label at -15, text at -15 + W + \labelsep.
func TestEnumitemLeftmarginStar(t *testing.T) {
	src := `\documentclass{article}\usepackage{enumitem}\begin{document}Para\par` +
		`\begin{itemize}[leftmargin=*]\item Bbbb\end{itemize}` +
		`\begin{enumerate}[leftmargin=*]\item Dddd\end{enumerate}` +
		`\begin{itemize}[nosep,leftmargin=*]\item Ffff\end{itemize}` +
		`\setbox0\hbox{\labelitemi}\noindent W\the\wd0\end{document}`
	pages, err := CompileToSVGPages([]byte(src), Options{})
	if err != nil {
		t.Fatal(err)
	}
	xs := map[string]float64{}
	for _, m := range svgSpanX.FindAllStringSubmatch(pages[0], -1) {
		if _, ok := xs[m[2]]; ok {
			continue
		}
		v, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			t.Fatal(err)
		}
		xs[m[2]] = v
	}
	if strings.Contains(pages[0], ">*<") || strings.Contains(pages[0], "*Bbbb") {
		t.Errorf("a literal * was composed")
	}
	para, ok := xs["Para"]
	if !ok {
		t.Fatalf("no Para span in %v", xs)
	}
	bullet := -1.0
	for word := range xs {
		if num, ok := strings.CutPrefix(word, "W"); ok {
			if v, err := strconv.ParseFloat(strings.TrimSuffix(num, "pt"), 64); err == nil {
				bullet = v
			}
		}
	}
	if bullet <= 0 {
		t.Fatalf("no label width probe in %v", xs)
	}
	item := -15 + bullet + 5 // pdflatex: -5.00, with its 5pt bullet
	for _, w := range []struct {
		word string
		want float64
	}{{"Bbbb", item}, {"Dddd", -2.22}, {"Ffff", item}, {"1.", -15}, {"•", -15}} {
		x, ok := xs[w.word]
		if !ok {
			t.Errorf("no %q span in %v", w.word, xs)
			continue
		}
		if got := x - para; got < w.want-0.02 || got > w.want+0.02 {
			t.Errorf("%s at %.3fpt from Para, want %.2f", w.word, got, w.want)
		}
	}
}
