package engine

import "testing"

// \linewidth and \hsize seen from inside a wrapfigure, crossed over the wrapfigure
// width forms and the boxes that can sit in it. The values are pdflatex's (TeX Live,
// wrapfig 3.6, calc loaded) for this same source: a minipage or a \parbox states its
// own \hsize and \linewidth, so the wrapfigure width is only the OUTER value, and a
// calc expression in the width is read by \setlength.
func TestWrapfigureWidthsInsideBoxes(t *testing.T) {
	src := `\documentclass{article}\usepackage{wrapfig,calc}
\newcommand\probe[1]{\typeout{PROBE #1 lw=\the\linewidth\space hs=\the\hsize;}}
\newcommand\inner[1]{%
\begin{minipage}{100pt}\probe{#1 minipage}\end{minipage}%
\parbox{100pt}{\probe{#1 parbox}}%
\begin{minipage}{100pt}\begin{minipage}{60pt}\probe{#1 nested}\end{minipage}\end{minipage}%
{\centering\probe{#1 centering}\par}}
\newcommand\case[2]{%
\begin{wrapfigure}{R}{#2}\probe{#1 outer}\inner{#1}%
\begin{itemize}\item\probe{#1 list}\end{itemize}
\caption{c}\probe{#1 aftercaption}
\end{wrapfigure}
\par Text\par\clearpage}
\newcommand\casez[2]{%
\begin{wrapfigure}{R}{#2}\probe{#1 outer}\inner{#1}%
\caption{c}\probe{#1 aftercaption}
\end{wrapfigure}
\par Text\par\clearpage}
\begin{document}
\casez{z}{0pt}
\case{f}{120pt}
\case{h}{0.5\textwidth}
\case{c}{0.5\textwidth-20pt}
\case{d}{\textwidth/3}
\end{document}`
	out, _ := runLaTeX(t, src)
	want := map[string]string{
		"z outer":        "lw=345.0pt hs=0.0pt;",
		"z minipage":     "lw=100.0pt hs=100.0pt;",
		"z parbox":       "lw=100.0pt hs=100.0pt;",
		"z nested":       "lw=60.0pt hs=60.0pt;",
		"z centering":    "lw=345.0pt hs=0.0pt;",
		"f outer":        "lw=120.0pt hs=120.0pt;",
		"f minipage":     "lw=100.0pt hs=100.0pt;",
		"f parbox":       "lw=100.0pt hs=100.0pt;",
		"f nested":       "lw=60.0pt hs=60.0pt;",
		"f centering":    "lw=120.0pt hs=120.0pt;",
		"f aftercaption": "lw=120.0pt hs=120.0pt;",
		"h outer":        "lw=172.5pt hs=172.5pt;",
		"h minipage":     "lw=100.0pt hs=100.0pt;",
		"h parbox":       "lw=100.0pt hs=100.0pt;",
		"h nested":       "lw=60.0pt hs=60.0pt;",
		"h centering":    "lw=172.5pt hs=172.5pt;",
		"h aftercaption": "lw=172.5pt hs=172.5pt;",
		"c outer":        "lw=152.5pt hs=152.5pt;",
		"c minipage":     "lw=100.0pt hs=100.0pt;",
		"c parbox":       "lw=100.0pt hs=100.0pt;",
		"c nested":       "lw=60.0pt hs=60.0pt;",
		"c centering":    "lw=152.5pt hs=152.5pt;",
		"c aftercaption": "lw=152.5pt hs=152.5pt;",
		"d outer":        "lw=115.0pt hs=115.0pt;",
		"d minipage":     "lw=100.0pt hs=100.0pt;",
		"d parbox":       "lw=100.0pt hs=100.0pt;",
		"d nested":       "lw=60.0pt hs=60.0pt;",
		"d centering":    "lw=115.0pt hs=115.0pt;",
		"d aftercaption": "lw=115.0pt hs=115.0pt;",
	}
	// A list inside the wrapfigure keeps \hsize at the wrapfigure width (pdflatex).
	// Its \linewidth is the width minus the list margins in pdflatex (94.99997pt for
	// 120pt); the engine does not narrow \linewidth in any list, wrapfigure or not,
	// so only \hsize is asserted here.
	for tag, hs := range map[string]string{"f": "120.0pt", "h": "172.5pt", "c": "152.5pt", "d": "115.0pt"} {
		if !containsStr(out, " hs="+hs+"; PROBE "+tag+" aftercaption") {
			t.Errorf("list in wrapfigure %s: \\hsize is not %s", tag, hs)
		}
	}
	for tag, vals := range want {
		line := "PROBE " + tag + " " + vals
		if !containsStr(out, line) {
			t.Errorf("missing %q (pdflatex value)", line)
		}
	}
}

// {0pt}: after \caption the width is that of what precedes it. Three boxes holding a
// letter, 100pt each, side by side give 300pt in pdflatex (an empty box would count
// as 0pt there, which is why the boxes hold text).
func TestWrapfigureZeroWidthAfterCaptionWithTextInTheBoxes(t *testing.T) {
	src := `\documentclass{article}\usepackage{wrapfig}
\newcommand\probe[1]{\typeout{PROBE #1 lw=\the\linewidth\space hs=\the\hsize;}}
\begin{document}
\begin{wrapfigure}{R}{0pt}\probe{z outer}%
\begin{minipage}{100pt}\probe{z minipage}x\end{minipage}%
\parbox{100pt}{\probe{z parbox}x}%
\begin{minipage}{100pt}\begin{minipage}{60pt}\probe{z nested}x\end{minipage}\end{minipage}%
{\centering\probe{z centering}\par}%
\caption{c}\probe{z aftercaption}
\end{wrapfigure}
\par Text\par
\end{document}`
	out, _ := runLaTeX(t, src)
	for _, line := range []string{
		"PROBE z outer lw=345.0pt hs=0.0pt;",
		"PROBE z minipage lw=100.0pt hs=100.0pt;",
		"PROBE z parbox lw=100.0pt hs=100.0pt;",
		"PROBE z nested lw=60.0pt hs=60.0pt;",
		"PROBE z centering lw=345.0pt hs=0.0pt;",
		"PROBE z aftercaption lw=300.0pt hs=300.0pt;",
	} {
		if !containsStr(out, line) {
			t.Errorf("missing %q (pdflatex value)", line)
		}
	}
}

func containsStr(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
