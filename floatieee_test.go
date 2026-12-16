// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import "testing"

// IEEEtran states its own float parameters (IEEEtran.cls:2648-2688, TeX Live 2025):
//
//	\@fpsep 0.75\baselineskip plus 2fil      (2656; \@dblfpsep 2679)
//	\topfraction .9 \bottomfraction .4 \floatpagefraction .8 \textfraction .1
//	\dbltopfraction .8 \dblfloatpagefraction .8
//
// The emulation gave it the kernel's article defaults (\@fpsep 8pt, \floatpagefraction .5).
// pdflatex (TeX Live 2025/dev/Debian) prints \the\@fpsep after \begin{document} for each
// option list below; \baselineskip is the size option's own, so the value follows the size
// (the LARGEST of 9pt..12pt wins: [10pt,12pt] and [12pt,9pt] print 12pt's), compsoc has its
// own leading, and draft multiplies it by 1.5.
func TestIEEEtranFloatParametersAreTheClasss(t *testing.T) {
	for _, c := range []struct {
		opts string
		want float64 // pt, as pdflatex printed it
	}{
		{"journal", 9},
		{"conference", 9},
		{"technote", 9},
		{"9pt", 8.2857},
		{"11pt", 10.03844},
		{"12pt", 10.43999},
		{"10pt,12pt", 10.43999},
		{"12pt,9pt", 10.43999},
		{"11pt,9pt", 10.03844},
		{"9pt,technote", 8.2857},
		{"compsoc", 8.68744},
		{"compsoc,9pt", 8.13037},
		{"compsoc,11pt", 9.93712},
		{"compsoc,12pt", 10.84048},
		{"compsoc,conference", 8.43149},
		{"conference,compsoc", 8.43149},
		{"compsoc,conference,12pt", 10.84048},
		{"draft", 13.5},
		// draftcls and draftclsnofoot multiply by 1.5 too (reviewer of #1037), once
		{"draftcls", 13.5},
		{"draftclsnofoot", 13.5},
		{"draftcls,compsoc", 13.03116},
		{"draftcls,11pt,onecolumn", 15.05766},
		{"journal,draftclsnofoot,onecolumn", 13.5},
		{"draft,draftcls", 13.5},
		{"draft,compsoc", 13.03116},
		{"draftcls,conference", 13.5},
		{"technote,draftcls", 13.5},
		{"compsoc,draftclsnofoot", 13.03116},
		{"compsoc,conference,draftcls", 12.64723},
		{"compsoc,conference,draft", 12.64723},
		// compsoc+conference has its smaller leading at 10pt as well as with no size
		{"compsoc,conference,10pt", 8.43149},
		{"conference,compsoc,10pt", 8.43149},
		{"10pt,compsoc,conference", 8.43149},
		{"compsoc,conference,9pt", 8.13037},
		{"compsoc,conference,11pt", 9.93712},
		{"compsoc,conference,10pt,12pt", 10.84048},
		{"compsoc,conference,9pt,10pt", 8.43149},
		{"conference,10pt", 9},
		{"conference,11pt", 10.03844},
	} {
		_, e := runLaTeX(t, `\documentclass[`+c.opts+`]{IEEEtran}\begin{document}x\end{document}`)
		want := int(c.want * float64(unity))
		if got := e.fpSep(); got < want-700 || got > want+700 {
			t.Errorf("[%s]{IEEEtran}: \\@fpsep = %.4fpt, want %vpt", c.opts, float64(got)/float64(unity), c.want)
		}
		if got := e.namedSkip("@dblfpsep").width; got != e.fpSep() {
			t.Errorf("[%s]{IEEEtran}: \\@dblfpsep = %d sp, \\@fpsep = %d sp: the class sets both alike (2656, 2679)",
				c.opts, got, e.fpSep())
		}
	}
	_, e := runLaTeX(t, `\documentclass{IEEEtran}\begin{document}x\end{document}`)
	for _, f := range []struct {
		name string
		want float64
	}{
		{"topfraction", 0.9}, {"bottomfraction", 0.4}, {"floatpagefraction", 0.8},
		{"textfraction", 0.1}, {"dbltopfraction", 0.8}, {"dblfloatpagefraction", 0.8},
	} {
		// -1 as the default, so a parameter that is not the class's shows up as nonsense.
		if got := e.floatFraction(f.name, -1); got != f.want {
			t.Errorf("IEEEtran \\%s = %v, want %v", f.name, got, f.want)
		}
	}
}
