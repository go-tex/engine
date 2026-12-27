// Copyright (c) 2026, the go-tex authors
//
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The \twocolumn[...] argument ends with its box whatever it leaves open or
// tries to close: LaTeX's \center opens no group of its own, so nothing set in
// \vbox{... #1 ...} outlives the box. The measure after a band is the column's.
func TestTwocolumnBandLeavesNothingOpen(t *testing.T) {
	probe := `\noindent W\the\linewidth I\the\parindent G\the\currentgrouplevel\par`
	text := func(t *testing.T, body string) string {
		t.Helper()
		src := "\\documentclass[twocolumn]{article}\\begin{document}\n" + body + "\n\\end{document}\n"
		pages, err := CompileToSVGPages([]byte(src), Options{})
		if err != nil {
			t.Fatal(err)
		}
		tag := regexp.MustCompile(`<[^>]*>|\s`)
		return tag.ReplaceAllString(strings.Join(func() (s []string) {
			for _, p := range pages {
				s = append(s, string(p))
			}
			return
		}(), ""), "")
	}
	found := regexp.MustCompile(`W[0-9.]+ptI[0-9.]+ptG[0-9]+`)
	read := func(t *testing.T, body string) string {
		t.Helper()
		s := text(t, body)
		m := found.FindString(s)
		if m == "" {
			t.Fatalf("no probe in %s", s)
		}
		return m
	}
	want := read(t, probe)
	for _, band := range []string{
		`\begin{figure*}\center FIGURE\end{figure*}`,
		`\begin{figure*}\flushleft FIGURE\end{figure*}`,
		`\begin{table*}\center FIGURE\end{table*}`,
		`\twocolumn[\center BAND]`,
		`\twocolumn[\begingroup\begingroup BAND]`,
		`\twocolumn[\bgroup BAND]`,
		`\twocolumn[\endgroup BAND]`,
		`\twocolumn[\endgroup\endgroup\endgroup BAND]`,
		`\twocolumn[\egroup\egroup BAND]`,
		`\twocolumn[\begingroup\bgroup BAND]`,
		`\twocolumn[\begin{figure*}\center F\end{figure*}\center BAND]`,
	} {
		t.Run(band, func(t *testing.T) {
			if got := read(t, band+"\n"+probe); got != want {
				t.Errorf("after the band: %s, want %s", got, want)
			}
			// A group opened outside the band is not the band's to close.
			got := read(t, `\begingroup\def\kept{KEPT}`+band+` \kept`+probe+`\endgroup`)
			inside := read(t, `\begingroup`+probe+`\endgroup`)
			if got != inside {
				t.Errorf("inside an outer group: %s, want %s", got, inside)
			}
		})
	}
}

// The band's last paragraph is ended inside the box, so a declaration still
// applies to it when the argument has no \par of its own.
func TestTwocolumnBandLastParagraphIsInTheBox(t *testing.T) {
	x := func(band string) float64 {
		t.Helper()
		src := "\\documentclass[twocolumn]{article}\\begin{document}\n\\twocolumn[" + band + "]\nBODY\n\\end{document}\n"
		pages, err := CompileToSVGPages([]byte(src), Options{})
		if err != nil {
			t.Fatal(err)
		}
		m := regexp.MustCompile(`<tspan[^>]*\sx="([0-9.]+)[^"]*"[^>]*>BAND\s*</tspan>`).FindStringSubmatch(string(pages[0]))
		if m == nil {
			t.Fatalf("no BAND in %s", pages[0])
		}
		v, _ := strconv.ParseFloat(m[1], 64)
		return v
	}
	if got, want := x(`\centering BAND`), x(`\centering BAND\par`); math.Abs(got-want) > 0.02 {
		t.Errorf("BAND is at x %.2f without a final \\par, want %.2f", got, want)
	}
}

// Without a class there is no \@parboxrestore to run, and the band is still set.
func TestTwocolumnBandWithoutAClass(t *testing.T) {
	if _, err := CompileToSVGPages([]byte("\\twocolumn[BAND]\nBODY\\bye\n"), Options{}); err != nil {
		t.Fatal(err)
	}
}
