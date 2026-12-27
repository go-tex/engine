package engine

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// An \item with an empty label, which is what \begin{center} opens with
// (\trivlist\item\relax), leaves TeX in VERTICAL mode: the spaces that follow are
// ignored, and the first text starts the paragraph, not indented. pdfTeX centres
// AAA on the same point as the \centering line under it.
func TestSpaceAfterAnEmptyItemIsIgnored(t *testing.T) {
	tspan := regexp.MustCompile(`<tspan x="([0-9.]+)" y="([0-9.]+)"[^>]*>([^<]*)`)
	words := func(body string) (map[string]float64, map[string]float64) {
		pages, err := CompileToSVGPages([]byte("\\documentclass{article}\\begin{document}"+body+"\\end{document}"), Options{})
		if err != nil {
			t.Fatal(err)
		}
		xs, ys := map[string]float64{}, map[string]float64{}
		for _, m := range tspan.FindAllStringSubmatch(pages[0], -1) {
			xs[m[3]], _ = strconv.ParseFloat(m[1], 64)
			ys[m[3]], _ = strconv.ParseFloat(m[2], 64)
		}
		for _, w := range []string{"AAA", "BBB"} {
			if _, ok := ys[w]; !ok {
				t.Fatalf("%q: no %s on the page: %v", body, w, ys)
			}
		}
		return xs, ys
	}
	for _, c := range []struct{ got, want string }{
		{"\\begin{center}\nAAA\\par\\end{center}BBB", "{\\centering\\noindent AAA\\par}BBB"},
		{"\\begin{center} \\relax \nAAA\\par\\end{center}BBB", "{\\centering\\noindent AAA\\par}BBB"},
		{"\\begin{flushright}\nAAA\n\\end{flushright}BBB", "{\\raggedleft\\noindent AAA\\par}BBB"},
		{"\\begin{flushleft}\nAAA\n\\end{flushleft}BBB", "{\\raggedright\\noindent AAA\\par}BBB"},
		// The space TeX is asked for is kept: here it is \hskip that starts the
		// line, and the space after it is in horizontal mode.
		{"\\begin{flushleft}\\hskip20pt AAA\\par\\end{flushleft}BBB", "{\\raggedright\\noindent\\hskip20pt AAA\\par}BBB"},
		{"\\begin{flushleft}\\hspace{20pt} AAA\\par\\end{flushleft}BBB", "{\\raggedright\\noindent\\hspace{20pt} AAA\\par}BBB"},
		// A paragraph after the first is indented as before.
		{"\\begin{flushleft}\nBBB\\par\nAAA\\end{flushleft}", "{\\raggedright\\noindent BBB\\par\nAAA\\par}"},
		// A group that opens the paragraph does not leave the next one without
		// its indentation.
		{"\\begin{flushleft}\\parindent20pt\n{\\bf BBB}\\par\nAAA\\end{flushleft}", "{\\raggedright\\parindent20pt\\noindent BBB\\par\nAAA\\par}"},
		// The period that ended the paragraph before does not widen the space
		// after a box opening this one (a figure's two images fit on a line).
		{"Text.\\par{\\raggedright\\noindent\\mbox{} AAA\\par}BBB", "Text\\par{\\raggedright\\noindent\\mbox{} AAA\\par}BBB"},
	} {
		x, _ := words(c.got)
		want, _ := words(c.want)
		if d := x["AAA"] - want["AAA"]; d < -0.1 || d > 0.1 {
			t.Errorf("%q: AAA at x=%.2f, want %.2f", c.got, x["AAA"], want["AAA"])
		}
	}
	// Boxes of .54 and .45 of the line fit on it only when nothing is before the
	// first, as \leavevmode makes them start it (a figure's two images).
	_, y := words("\\begin{figure}[h]\n\\begin{center}\n" +
		"\\mbox{\\hbox to.54\\hsize{AAA\\hfil}}\n\\mbox{\\hbox to.45\\hsize{BBB\\hfil}}\n" +
		"\\end{center}\n\\end{figure}")
	if y["AAA"] != y["BBB"] {
		t.Errorf("AAA at y=%.2f and BBB at y=%.2f, want one line", y["AAA"], y["BBB"])
	}
}

// Whatever can open a line opens it after an empty item as it does after
// \noindent: each starts horizontal mode, as in LaTeX.
func TestWhatOpensALineAfterAnEmptyItem(t *testing.T) {
	tspan := regexp.MustCompile(`<tspan x="([0-9.]+)" y="([0-9.]+)"[^>]*>([^<]*)`)
	at := func(body string) (x, y float64) {
		pages, err := CompileToSVGPages([]byte("\\documentclass{article}\\usepackage{graphicx,xcolor,url,hyperref,listings}\\begin{document}ZZZ\\par "+body+"\\end{document}"), Options{})
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range tspan.FindAllStringSubmatch(pages[0], -1) {
			// A character set by the same font shares AAA's span ("æ AAA").
			if strings.Contains(m[3], "AAA") {
				x, _ = strconv.ParseFloat(m[1], 64)
				y, _ = strconv.ParseFloat(m[2], 64)
				return x, y
			}
		}
		t.Fatalf("%q: no AAA on the page", body)
		return 0, 0
	}
	for _, el := range []string{
		`\rule{30pt}{5pt}`, `\vrule width30pt`, `\mbox{Q}`, `\fbox{Q}`, `\makebox[30pt]{Q}`,
		`\framebox{Q}`, `\raisebox{2pt}{Q}`, `\parbox{30pt}{Q}`, `\begin{minipage}{30pt}Q\end{minipage}`,
		`\begin{tabular}{c}Q\end{tabular}`, `$q$`, `\resizebox{30pt}{!}{Q}`, `\scalebox{2}{Q}`,
		`\rotatebox{90}{Q}`, `\url{q.org}`,
		`\reflectbox{Q}`, `\colorbox{red}{Q}`, `\fcolorbox{red}{blue}{Q}`, `\underline{Q}`, `\sout{Q}`, `\textoverline{Q}`, `\emph{Q}`,
		`\begin{picture}(20,10)\put(0,0){Q}\end{picture}`, `\phantom{Q}`, `\hphantom{Q}`, `\smash{Q}`,
		`\vphantom{Q}`, `\frame{Q}`, `\href{u}{Q}`, `\hyperref[x]{Q}`,
		`\verb|q|`, `\lstinline|q|`, `\cite{x}`, `\eqref{x}`, `\(q\)`, `\ensuremath{q}`, `\"o`, `\ae`,
		`\ldots`, `\dag`, `\S`, `\copyright`, `\textbullet`, `\symbol{65}`, `\^{}`, `\enspace`, `\,`,
		`\thinspace`, `\-`, `\noindent`,
		`\textbf{Q}`, `\textcolor{red}{Q}`, `\color{red}`, `\footnote{n}`, `\hskip10pt`,
		`\hspace*{10pt}`, `\quad`, `~`, `\&`, `\%`, `\LaTeX`, `\char65 `, `\'e`, `\ref{nowhere}`,
		`\hfill`, `\ `, `\indent`, `\usebox0 `, `\unhbox0 `, `\strut`,
	} {
		x, y := at("\\begin{center}\n" + el + " AAA\\par\\end{center}")
		wx, wy := at("\\begin{center}\n\\leavevmode{}" + el + " AAA\\par\\end{center}")
		if x < wx-0.1 || x > wx+0.1 || y < wy-0.1 || y > wy+0.1 {
			t.Errorf("%s: AAA at (%.2f, %.2f), want (%.2f, %.2f)", el, x, y, wx, wy)
		}
	}
	// An accent before a command opens nothing by itself: the command can be one
	// this engine lacks (\robustify\= in a package), and the paragraph it would
	// open is an empty line on the page.
	_, y := at("\\=\\relax\\par AAA\\par")
	if _, wy := at("AAA\\par"); y != wy {
		t.Errorf("\\=\\relax\\par: AAA at y=%.2f, want %.2f", y, wy)
	}
}
