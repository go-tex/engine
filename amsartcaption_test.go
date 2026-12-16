// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"fmt"
	"math"
	"testing"
)

// amsart's \@makecaption puts \abovecaptionskip BEFORE a figure's caption and nothing after
// it, and \nobreak\vskip\belowcaptionskip AFTER the caption of every other float and nothing
// before it (amsart.cls 1386-1411: `\ifnum\@tempcnta<64` is the figure test). The engine set
// both skips around every caption, so a figure paid 12pt too much under its caption and a
// table 12pt too much above (go-tex/engine#281).
//
// Gaps in pt between the baselines of "Inside." (a line in the float), the one-line caption
// "Cap." and "Below." (a line after the caption), in a float alone on the page, read with
// pdftotext -bbox from pdfTeX 3.141592653-2.6-1.40.26 (TeX Live 2025/dev/Debian),
// \documentclass[11pt,a4paper]{CLASS} and
// \begin{ENV}[POS]\noindent Inside.\par\caption{Cap.}\noindent Below.\par\end{ENV}:
//
//	amsart  figure  h t b p   24.91  12.95
//	amsart  table   h t b p   12.95  24.91
//	article figure  h t b p   23.51  13.55    (and table: the same)
//
// The long, wrapped caption gives the same skips: amsart figure 12.95 under its last line
// and none above (End. to Below. 12.95); table 24.91 under it.
//
// \addvspace does nothing while @minipage is true, which \@floatboxreset (\@setminipage) leaves
// it at the start of a float; the real \@makecaption runs \noindent first, and that clears the
// flag, so the skip is always applied (go-tex/engine#1038 review). Same class, same pdfTeX,
// baseline gaps: a figure whose caption comes FIRST, [h], after "Before." (Before->Cap)
// 31.37, and a figure whose body is a tabular, \begin{tabular}{c}Tab.\end{tabular}\caption{Cap.},
// Tab->Cap 25.04 in each of h t b p (the engine gave 19.84 and 13.13, 12pt short).
func TestAmsartFigureCaptionSkipSurvivesMinipageFlag(t *testing.T) {
	gaps := func(src string) []float64 {
		pages, err := CompileToSVGPages([]byte(src), Options{})
		if err != nil {
			t.Fatal(err)
		}
		var ys []float64
		for _, p := range pages {
			if ys = baselineYs(t, p); len(ys) >= 3 {
				break
			}
		}
		return ys
	}
	pre := `\documentclass[11pt,a4paper]{amsart}\begin{document}\pagestyle{empty}`
	ys := gaps(pre + `\noindent Before.\par\begin{figure}[h]\caption{Cap.}\noindent Inside.\par\end{figure}` +
		`\noindent After.\par\end{document}`)
	if len(ys) < 3 || math.Abs((ys[1]-ys[0])-31.37) > 0.6 {
		t.Errorf("caption-first figure [h]: baselines %v, want Before->Cap 31.37 (pdfTeX)", ys)
	}
	for _, pos := range []string{"h", "t", "b", "p"} {
		ys := gaps(pre + `\begin{figure}[` + pos + `]\begin{tabular}{c}Tab.\end{tabular}\caption{Cap.}` +
			`\noindent Below.\par\end{figure}\end{document}`)
		if len(ys) < 3 || math.Abs((ys[1]-ys[0])-25.04) > 0.3 {
			t.Errorf("tabular figure [%s]: baselines %v, want Tab->Cap 25.04 (pdfTeX)", pos, ys)
		}
	}
}

func TestAmsartCaptionSkipsFollowMakecaption(t *testing.T) {
	for _, c := range []struct {
		class, env string
		above, bel float64 // Inside->Cap, Cap->Below, pdfTeX
	}{
		{"amsart", "figure", 24.91, 12.95},
		{"amsart", "table", 12.95, 24.91},
		{"article", "figure", 23.51, 13.55},
		{"article", "table", 23.51, 13.55},
	} {
		for _, pos := range []string{"h", "t", "b", "p"} {
			src := fmt.Sprintf(`\documentclass[11pt,a4paper]{%s}\begin{document}\pagestyle{empty}`+
				`\begin{%s}[%s]\noindent Inside.\par\caption{Cap.}\noindent Below.\par\end{%s}`+
				`\end{document}`, c.class, c.env, pos, c.env)
			pages, err := CompileToSVGPages([]byte(src), Options{})
			if err != nil {
				t.Fatal(err)
			}
			var ys []float64
			for _, p := range pages {
				if ys = baselineYs(t, p); len(ys) >= 3 {
					break
				}
			}
			if len(ys) < 3 {
				t.Fatalf("%s %s[%s]: %d baselines, want 3: %v", c.class, c.env, pos, len(ys), ys)
			}
			g1, g2 := ys[1]-ys[0], ys[2]-ys[1]
			if math.Abs(g1-c.above) > 0.3 || math.Abs(g2-c.bel) > 0.3 {
				t.Errorf("%s %s[%s]: Inside->Cap %.2f, Cap->Below %.2f; pdfTeX %.2f, %.2f (%v)",
					c.class, c.env, pos, g1, g2, c.above, c.bel, ys)
			}
		}
	}
}
