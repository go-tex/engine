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
// them, and reported as "ours has none" otherwise (use --pages to silence it).
//
// Exit status: 0 no divergence, 1 a divergence, 2 a log could not be read.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/spf13/cobra"
)

var osExit = os.Exit

func main() { osExit(execute(os.Args[1:], os.Stdout, os.Stderr)) }

// exitError carries the process status out of RunE.
type exitError struct{ code int }

func (e exitError) Error() string { return fmt.Sprintf("exit status %d", e.code) }

const usageLine = "usage: gotex-tracediff [--pages|--paragraphs] [--all] <ref.log> <ours.log>"

// execute drives RootCmd and returns the exit status: 0 identical, 1 a divergence,
// 2 a usage or read error.
func execute(args []string, stdout, stderr io.Writer) int {
	cmd := RootCmd()
	cmd.SetArgs(args)
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	err := cmd.Execute()
	var ee exitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &ee):
		return ee.code
	default:
		fmt.Fprintf(stderr, "gotex-tracediff: %v\n", err)
		return 2
	}
}

// RootCmd builds the command; tests drive it with SetArgs/SetOut/SetErr.
func RootCmd() *cobra.Command {
	var pagesOnly, parasOnly, all bool
	cmd := &cobra.Command{
		Use:           "gotex-tracediff [flags] <ref.log> <ours.log>",
		Short:         "name the page or paragraph decision where gotex and pdflatex part company",
		SilenceUsage:  true,
		SilenceErrors: true,
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 2 {
				return errors.New(usageLine)
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if c := run(cmd.OutOrStdout(), cmd.ErrOrStderr(), args, pagesOnly, parasOnly, all); c != 0 {
				return exitError{c}
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.BoolVar(&pagesOnly, "pages", false, "compare the \\tracingpages decisions only")
	f.BoolVar(&parasOnly, "paragraphs", false, "compare the \\tracingparagraphs decisions only")
	f.BoolVar(&all, "all", false, "report every divergence, not only the first")
	return cmd
}

// run reads the two logs and prints the divergences: the body the old flag
// version had, with its read-error and no-divergence refusals.
func run(stdout, stderr io.Writer, files []string, pagesOnly, parasOnly, all bool) int {
	var tr [2]*Trace
	for i := 0; i < 2; i++ {
		f, err := os.Open(files[i])
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		tr[i], err = Parse(f)
		f.Close()
		if err != nil {
			fmt.Fprintf(stderr, "%s: %v\n", files[i], err)
			return 2
		}
	}
	var divs []Divergence
	if !parasOnly {
		divs = append(divs, DiffPages(tr[0].Pages, tr[1].Pages)...)
	}
	if !pagesOnly {
		divs = append(divs, DiffParagraphs(tr[0].Paragraphs, tr[1].Paragraphs)...)
	}
	fmt.Fprintf(stdout, "ref: %d page(s), %d paragraph(s); ours: %d page(s), %d paragraph(s)\n",
		len(tr[0].Pages), len(tr[0].Paragraphs), len(tr[1].Pages), len(tr[1].Paragraphs))
	if len(divs) == 0 {
		fmt.Fprintln(stdout, "no divergence")
		return 0
	}
	shown := divs
	if !all {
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
