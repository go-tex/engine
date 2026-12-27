package engine

import (
	"fmt"
	"regexp"
	"strconv"
	"testing"
)

// \vspace in horizontal mode is \vadjust (ltspace.dtx, \@vspace and \@vspacer):
// the line it is written on goes on, and the space lands under that line.
// tectonic sets "AAA\vspace{10pt} BBB" as one line, the next one 10pt lower.
func TestVspaceInAParagraphDoesNotEndIt(t *testing.T) {
	tspan := regexp.MustCompile(`<tspan x="([0-9.]+)" y="([0-9.]+)"[^>]*>([^<]*)`)
	words := func(body string) (map[string]float64, map[string]float64) {
		pages, err := CompileToSVGPages([]byte(body), Options{})
		if err != nil {
			t.Fatal(err)
		}
		xs, ys := map[string]float64{}, map[string]float64{}
		for _, m := range tspan.FindAllStringSubmatch(pages[0], -1) {
			xs[m[3]], _ = strconv.ParseFloat(m[1], 64)
			ys[m[3]], _ = strconv.ParseFloat(m[2], 64)
		}
		for _, w := range []string{"AAA", "BBB", "CCC"} {
			if _, ok := ys[w]; !ok {
				t.Fatalf("%q: no %s on the page: %v", body, w, ys)
			}
		}
		return xs, ys
	}
	bx, by := words(`AAA BBB\par CCC\par`)
	for _, src := range []string{
		`AAA\vspace{10pt} BBB\par CCC\par`,
		`AAA \vspace{10pt} BBB\par CCC\par`, // \@esphack: still one space
		`AAA \vspace*{10pt} BBB\par CCC\par`,
	} {
		x, y := words(src)
		if y["AAA"] != y["BBB"] {
			t.Errorf("%q: AAA at y=%.2f and BBB at y=%.2f, want one line", src, y["AAA"], y["BBB"])
		}
		if d := x["BBB"] - bx["BBB"]; d < -0.1 || d > 0.1 {
			t.Errorf("%q: BBB is %.2fpt off the position one space gives", src, d)
		}
		added := (y["CCC"] - y["BBB"]) - (by["CCC"] - by["BBB"])
		if added < 9.9 || added > 10.1 {
			t.Errorf("%q: %.2fpt more above the next line, want 10", src, added)
		}
	}
}

// Where LaTeX is still (or again) in vertical mode, the space goes ABOVE: an
// \item with nothing after its label, and a line ended by \\ in centred text.
// tectonic moves AAA (the item) or BBB (the centred line) down by 10pt.
func TestVspaceWhereTeXIsInVerticalMode(t *testing.T) {
	tspan := regexp.MustCompile(`<tspan x="([0-9.]+)" y="([0-9.]+)"[^>]*>([^<]*)`)
	words := func(body string) map[string]float64 {
		pages, err := CompileToSVGPages([]byte(body), Options{})
		if err != nil {
			t.Fatal(err)
		}
		ys := map[string]float64{}
		for _, m := range tspan.FindAllStringSubmatch(pages[0], -1) {
			ys[m[3]], _ = strconv.ParseFloat(m[2], 64)
		}
		return ys
	}
	for _, c := range []struct{ src, moved, still string }{
		{`\begin{itemize}\item %sAAA\item BBB\end{itemize}CCC`, "AAA", "ZZZ"},
		{`\begin{enumerate}\item %sAAA\item BBB\end{enumerate}CCC`, "AAA", "ZZZ"},
		{`\begin{itemize}\item[x] %sAAA\item BBB\end{itemize}CCC`, "AAA", "ZZZ"},
		{`\begin{description}\item[x] %sAAA\item BBB\end{description}CCC`, "AAA", "ZZZ"},
		{`\begin{center}%sAAA\par BBB\end{center}CCC`, "AAA", "ZZZ"},
		{`\begin{center}AAA\\ %sBBB\end{center}CCC`, "BBB", "AAA"},
		{`{\centering AAA\\%sBBB\par}CCC`, "BBB", "AAA"},
		{`{\raggedright AAA\\ %sBBB\par}CCC`, "BBB", "AAA"},
		// In justified text \\ only breaks the line: the paragraph goes on, and
		// the space is under the line BBB is set on.
		{`AAA\\ %sBBB\par CCC`, "CCC", "BBB"},
		// A box that set a paragraph of its own between the label and \vspace
		// does not make the item forget its label,
		{`\begin{itemize}\item \footnotetext{n}%sAAA\item BBB\end{itemize}CCC`, "AAA", "ZZZ"},
		{`\begin{itemize}\item \setbox0\vbox{x}%sAAA\item BBB\end{itemize}CCC`, "AAA", "ZZZ"},
		// The mark does not outlive its paragraph: here the next one holds, at
		// the same place, a space and nothing else.
		{`\begin{itemize}\item AAA\par\noindent\hbox{Q}\hbox{BBB} %sDDD\par CCC\end{itemize}`, "CCC", "BBB"},
	} {
		doc := func(v string) string {
			return "\\documentclass{article}\\begin{document}ZZZ\\par " + fmt.Sprintf(c.src, v) + "\\end{document}"
		}
		base := words(doc(""))
		for _, v := range []string{`\vspace{10pt}`, `\vspace*{10pt}`} {
			got := words(doc(v))
			for _, w := range []string{c.moved, c.still} {
				if _, ok := got[w]; !ok || base[w] == 0 {
					t.Fatalf("%q with %s: no %s on the page: %v", c.src, v, w, got)
				}
			}
			added := (got[c.moved] - got[c.still]) - (base[c.moved] - base[c.still])
			if added < 9.9 || added > 10.1 {
				t.Errorf("%q with %s: %s moved %.2fpt further from %s, want 10", c.src, v, c.moved, added, c.still)
			}
		}
	}
	// A paragraph that holds \\'s own three nodes and nothing else is ended too:
	// tectonic sets BBB one \baselineskip and the 10pt under ZZZ.
	got := words(`\documentclass{article}\begin{document}ZZZ\par {\centering\noindent\\\vspace{10pt}BBB\par}\end{document}`)
	if d := got["BBB"] - got["ZZZ"]; d < 21.9 || d > 22.1 {
		t.Errorf("BBB is %.2fpt under ZZZ, want 22", d)
	}
}
