package engine

import (
	"math"
	"regexp"
	"strconv"
	"testing"
)

// wrapfigHsize compiles one wrapfigure whose caption is "H\the\hsize" and returns the
// \hsize the caption was set at, plus the words seen on the page.
func wrapfigHsize(t *testing.T, preamble, float string) (float64, map[string]bool) {
	t.Helper()
	src := `\documentclass{article}\pagestyle{empty}` + preamble + `
\begin{document}
Lead text.
` + float + `
Body body body body body body body body body body body body body body body body body body body body body body body body body body body body body body body.
c=\thesection\ eq=\theequation\ fn=\thefootnote
\end{document}`
	pages, err := CompileToSVGPages([]byte(src), Options{Lenient: true})
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`^H(-?[0-9.]+)pt$`)
	seen := map[string]bool{}
	hs := math.NaN()
	for _, w := range svgWords(t, pages[0]) {
		seen[w.text] = true
		if m := re.FindStringSubmatch(w.text); m != nil {
			hs, _ = strconv.ParseFloat(m[1], 64)
		}
	}
	if math.IsNaN(hs) {
		t.Fatalf("the caption \"H\\the\\hsize\" is not on the page: the float is lost")
	}
	return hs, seen
}

// wrapfig.sty (\WF@rapt, \wf@caption) sets the material before \caption once, in a box,
// and with a width of 0pt takes the natural width of that box for the caption (\hsize)
// and the float. The engine used to measure that material with a hand-written node
// switch that counted images, characters, frames and maths as 0pt wide, so the caption
// of an \includegraphics figure came out one syllable per line; it also ran the
// material twice (counters, footnotes) and lost "Figure 1:" and the width when
// \wrapfigure and \endwrapfigure were the begin and end macros of a \newenvironment.
//
// want is the \hsize of the caption in pdflatex (TeX Live 2025, article,
// \pagestyle{empty}, wrapfig, graphicx, caption). The maths and footnote cases differ by
// under a point from pdflatex (\mathsurround and the footnote mark's width).
func TestWrapfloatZeroWidthTakesTheNaturalWidthOfWhatPrecedesCaption(t *testing.T) {
	for _, c := range []struct {
		name, float string
		want        float64
	}{
		{"image 0.4linewidth", `\centering\includegraphics[width=0.4\linewidth]{example-image-a}`, 137.9979},
		{"two images", `\centering\includegraphics[width=20pt]{example-image-a}\includegraphics[width=30pt]{example-image-b}`, 50.0},
		{"fbox", `\centering\fbox{FFF}`, 26.38339},
		{"plain text", `\centering Plain text here`, 65.44456},
		{"maths", `\centering $x^2+y^2=z^2$`, 55.08092},
		{"counter and footnote", `\centering\stepcounter{section}\refstepcounter{equation}\rule{90pt}{10pt}\footnote{FN}`, 94.48613},
	} {
		t.Run(c.name, func(t *testing.T) {
			hs, seen := wrapfigHsize(t, `\usepackage{wrapfig,graphicx}`,
				`\begin{wrapfigure}{r}{0pt}`+c.float+`\caption{H\the\hsize}\end{wrapfigure}`)
			if math.Abs(hs-c.want) > 1.0 {
				t.Errorf("caption \\hsize %.3fpt, pdflatex %.3fpt", hs, c.want)
			}
			if !seen["1:"] {
				t.Errorf("the caption lost its \"Figure 1:\"")
			}
			if c.name == "counter and footnote" {
				// pdflatex: c=1 eq=1 fn=1, the material before \caption ran once.
				for _, w := range []string{"c=1", "eq=1", "fn=1"} {
					if !seen[w] {
						t.Errorf("missing %q: the material before \\caption ran twice", w)
					}
				}
			}
		})
	}
}

// pdflatex: a \captionof (inside a \parbox of 80pt) and the \caption of the float keep
// their own numbers ("Figure 1:" then "Figure 2:"), and the caption is set at 80pt.
func TestWrapfloatCaptionInsideAParboxKeepsItsLabel(t *testing.T) {
	hs, seen := wrapfigHsize(t, `\usepackage{wrapfig,caption}`,
		`\begin{wrapfigure}{r}{0pt}\centering\parbox{80pt}{\captionof{figure}{inner cap text}}\caption{H\the\hsize}\end{wrapfigure}`)
	if hs != 80 {
		t.Errorf("caption \\hsize %.3fpt, pdflatex 80pt", hs)
	}
	if !seen["1:"] || !seen["2:"] {
		t.Errorf("pdflatex labels the \\captionof \"Figure 1:\" and the \\caption \"Figure 2:\"; seen 1: %v 2: %v", seen["1:"], seen["2:"])
	}
}

// pdflatex: \wrapfigure{r}{120pt} ... \endwrapfigure as the begin and end of a
// \newenvironment is a 120pt float whose caption is "Figure 1: ...".
func TestWrapfigureInsideANewenvironment(t *testing.T) {
	hs, seen := wrapfigHsize(t, `\usepackage{wrapfig}\newenvironment{myfig}{\wrapfigure{r}{120pt}}{\endwrapfigure}`,
		`\begin{myfig}\centering\rule{50pt}{10pt}\caption{H\the\hsize}\end{myfig}`)
	if hs != 120 {
		t.Errorf("caption \\hsize %.3fpt, pdflatex 120pt", hs)
	}
	if !seen["1:"] {
		t.Errorf("the caption of a wrapfigure set by a \\newenvironment lost its \"Figure 1:\"")
	}
}
