// Copyright (c) 2026, the go-tex authors
//
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// bandPages compiles body in a two-column article.
func bandPages(t *testing.T, body string) string {
	t.Helper()
	src := "\\documentclass[twocolumn]{article}\\makeatletter\\begin{document}\n" + body + "\n\\end{document}\n"
	pages, err := CompileToSVGPages([]byte(src), Options{})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, p := range pages {
		b.WriteString(p)
	}
	return b.String()
}

// latex.ltx declares \title, \author and \date with \gdef (15587-15589): what
// a \twocolumn[...] argument gives to \maketitle survives the box.
func TestTitleGivenInTheBandReachesMaketitle(t *testing.T) {
	for _, decl := range []string{
		`\title{TTT}\author{AAA}\date{DDD}`,
		// Braced: the first ] at level zero ends the \twocolumn argument.
		`{\title[short]{TTT}\author[short]{AAA}\date{DDD}}`,
	} {
		t.Run(decl, func(t *testing.T) {
			s := bandPages(t, `\twocolumn[`+decl+`BAND]`+"\n"+`\maketitle`)
			for _, w := range []string{"TTT", "AAA", "DDD"} {
				if !strings.Contains(s, ">"+w) {
					t.Errorf("no %s after \\maketitle", w)
				}
			}
		})
	}
}

// \col@number is \@ne in \@topnewpage's box (latex.ltx:18774) and nowhere else:
// \@xdblfloat (latex.ltx:15924) leaves it at two.
func TestColNumberIsOneInTheBandOnly(t *testing.T) {
	const probe = `\ifnum\col@number=1 ONECOL\else TWOCOL\fi`
	for body, want := range map[string]string{
		`\twocolumn[` + probe + `]` + "\nBODY":          "ONECOL",
		`\begin{figure*}` + probe + `\end{figure*}BODY`: "TWOCOL",
		`\begin{table*}` + probe + `\end{table*}BODY`:   "TWOCOL",
	} {
		if s := bandPages(t, body); !strings.Contains(s, ">"+want) {
			t.Errorf("%s: want %s", body, want)
		}
	}
}

// \@parboxrestore leaves \parindent at 0pt in a full-width float as in the band.
func TestParindentIsZeroInADoubleFloat(t *testing.T) {
	// The last one shows it: \figure and \table set \centering, which zeroes
	// \parindent whatever it was, and in LaTeX \@dblfloat restores it by itself.
	const own = `\def\plate{}\def\endplate{}` +
		`\newenvironment{plate*}{\@dblfloat{plate}}{\end@dblfloat}`
	for _, env := range []string{"figure*", "table*", "plate*"} {
		s := bandPages(t, own+`\parindent=20pt \begin{`+env+`}P\the\parindent\end{`+env+`}`+"\nBODY")
		if !strings.Contains(s, ">P0.0pt") {
			t.Errorf("%s: \\parindent is not 0pt inside it", env)
		}
	}
}
