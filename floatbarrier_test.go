// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// placeins's \FloatBarrier is not a no-op (placeins 2.2): when the page holds a bottom
// float or a float is still waiting it is \clearpage, and it then closes the top of the
// page to new floats (\suppressfloats[t]). The page counts below are pdfTeX's, from
// pdflatex (TeX Live 2025) on the same sources; each "without" count is the same
// document with the \FloatBarrier line removed, so the barrier is what moves it.
func TestFloatBarrierFollowsPlaceins(t *testing.T) {
	const line = " one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen twenty.\\par\n"
	doc := func(fig, barrier string, fig2 bool) string {
		s := `\documentclass{article}\usepackage{placeins}\begin{document}` + "\n" +
			"Alpha" + line + `\begin{figure}[` + fig + `]\rule{1cm}{60pt}\caption{one}\end{figure}` + "\n" +
			"Beta" + line + barrier + "\n"
		if fig2 {
			s += `\begin{figure}[t]\rule{1cm}{60pt}\caption{two}\end{figure}` + "\n"
		}
		return s + "Gamma" + line + `\end{document}`
	}
	cases := []struct {
		name          string
		fig           string
		fig2          bool
		with, without int
	}{
		// A top float after the barrier cannot take the top of this page: float page.
		{"suppresstop", "t", true, 2, 1},
		// A bottom float on the page: the barrier ships it, Gamma starts a page.
		{"bottom", "b", false, 2, 1},
		// A deferred float: it goes to a float page before Gamma.
		{"deferred", "p", false, 3, 2},
	}
	// placeins.sty as shipped (2.2), so the test does not depend on a TeX tree.
	sty := `\def\@fb@botlist{\@botlist}\def\@fb@topbarrier{\suppressfloats[t]}` +
		`\def\FloatBarrier{\par\begingroup \let\@elt\relax` +
		`\edef\@tempa{\@fb@botlist\@deferlist\@dbldeferlist}` +
		`\ifx\@tempa\@empty\else` +
		`\ifx\@fltovf\relax\if@firstcolumn \clearpage\else \null\newpage\FloatBarrier \fi` +
		`\else \newpage \let\@fltovf\relax \FloatBarrier` +
		`\fi\fi \endgroup \@fb@topbarrier }` + "\n\\endinput\n"
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			withTempDir(t, map[string]string{"placeins.sty": sty}, func() {
				for _, run := range []struct {
					barrier string
					want    int
				}{{`\FloatBarrier`, c.with}, {"", c.without}} {
					e, err := compile([]byte(doc(c.fig, run.barrier, c.fig2)), Options{Lenient: true})
					if err != nil {
						t.Fatal(err)
					}
					if n := len(e.Pages()); n != run.want {
						t.Errorf("barrier %q: %d pages, pdflatex gives %d", strings.TrimSpace(run.barrier), n, run.want)
					}
				}
			})
		})
	}
}

// placeins's \FloatBarrier recurses "\newpage\FloatBarrier" until the float lists
// are empty. The engine has no float mechanism, so those lists (\@deferlist,
// \@dbldeferlist, \@botlist) must still be DEFINED as empty — otherwise the test
// \edef\@tempa{...}\ifx\@tempa\@empty never matches, and the barrier emits one
// forced page break per turn: a 5000-page (maxPages) runaway on an ordinary
// article that loads placeins and gives \section a \FloatBarrier. This reproduces
// the placeins shape with a bundled .sty and checks pagination stays bounded.
func TestFloatBarrierDoesNotExplodePages(t *testing.T) {
	// placeins's real \FloatBarrier body: when the float lists are non-empty it
	// enters the \@fltovf/\if@firstcolumn recursion and, with \if@firstcolumn not
	// true, loops on "\null\newpage\FloatBarrier" without end. Only the leading
	// \ifx\@tempa\@empty short-circuit — which needs the float lists to expand to
	// nothing — keeps it a no-op.
	withTempDir(t, map[string]string{
		"floatbar.sty": `\def\@fb@botlist{\@botlist}\def\@fb@topbarrier{}` +
			`\def\FloatBarrier{\par\begingroup \let\@elt\relax` +
			`\edef\@tempa{\@fb@botlist\@deferlist\@dbldeferlist}` +
			`\ifx\@tempa\@empty\else` +
			`\ifx\@fltovf\relax\if@firstcolumn \clearpage\else \null\newpage\FloatBarrier \fi` +
			`\else \newpage \let\@fltovf\relax \FloatBarrier` +
			`\fi\fi \endgroup \@fb@topbarrier }`,
	}, func() {
		src := `\documentclass{article}\usepackage{floatbar}\begin{document}` +
			"Body text.\\FloatBarrier More body.\n\\end{document}"
		e, err := compile([]byte(src), Options{Lenient: true})
		if err != nil {
			t.Fatal(err)
		}
		if n := len(e.Pages()); n > 5 {
			t.Errorf("\\FloatBarrier exploded pagination into %d pages; the float lists must be empty so it no-ops", n)
		}
	})
}
