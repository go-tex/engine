// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

// Command gotex-tracediff names the exact page-builder or line-breaker
// decision where gotex and pdflatex part company.
//
// A PDF diff says a page ends two lines early; it cannot say why. TeX can be
// asked: \tracingpages=1 prints, for every legal breakpoint, the page's height
// t, its goal g, its badness b, the penalty p and the cost c (tex.web §1005),
// and \tracingparagraphs=1 prints every feasible line break with b, p and d and
// the path chosen (tex.web §846, §856-857). This tool reads two such logs and
// reports, for each page and each paragraph, the first record that differs,
// with both records side by side.
//
//	pdflatex '\tracingonline=0 \tracingpages=1 \tracingparagraphs=1 \input{doc}'   # doc.log
//	GOTEX_TRACEPAGES=1 gotex doc.tex 2> ours.log                                   # page trace
//	gotex-tracediff doc.log ours.log
//
// gotex emits the page trace (GOTEX_TRACEPAGES=1, in TeX's own format). It does
// not yet emit the paragraph trace, because the line breaker is the external
// go-typeset/linebreak module; paragraphs are compared whenever both logs hold
// them, and reported as "ours has none" otherwise (use -pages to silence it).
//
// Exit status: 0 no divergence, 1 a divergence, 2 a log could not be read.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
)

var osExit = os.Exit

func main() { osExit(run(os.Args[1:], os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gotex-tracediff", flag.ContinueOnError)
	fs.SetOutput(stderr)
	pagesOnly := fs.Bool("pages", false, "compare the \\tracingpages decisions only")
	parasOnly := fs.Bool("paragraphs", false, "compare the \\tracingparagraphs decisions only")
	all := fs.Bool("all", false, "report every divergence, not only the first")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 2 {
		fmt.Fprintln(stderr, "usage: gotex-tracediff [-pages|-paragraphs] [-all] <ref.log> <ours.log>")
		return 2
	}
	var tr [2]*Trace
	for i := 0; i < 2; i++ {
		f, err := os.Open(fs.Arg(i))
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		tr[i], err = Parse(f)
		f.Close()
		if err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", fs.Arg(i), err)
			return 2
		}
	}
	var divs []Divergence
	if !*parasOnly {
		divs = append(divs, DiffPages(tr[0].Pages, tr[1].Pages)...)
	}
	if !*pagesOnly {
		divs = append(divs, DiffParagraphs(tr[0].Paragraphs, tr[1].Paragraphs)...)
	}
	fmt.Fprintf(stdout, "ref: %d page(s), %d paragraph(s); ours: %d page(s), %d paragraph(s)\n",
		len(tr[0].Pages), len(tr[0].Paragraphs), len(tr[1].Pages), len(tr[1].Paragraphs))
	if len(divs) == 0 {
		fmt.Fprintln(stdout, "no divergence")
		return 0
	}
	shown := divs
	if !*all {
		// the first of each kind: the earliest page and the earliest paragraph
		shown = nil
		seen := map[string]bool{}
		for _, d := range divs {
			if !seen[d.Kind] {
				seen[d.Kind] = true
				shown = append(shown, d)
			}
		}
	}
	for _, d := range shown {
		d.write(stdout)
	}
	fmt.Fprintf(stdout, "%d divergence(s) in all\n", len(divs))
	return 1
}
