// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

// Command gotex is a pure-Go TeX compiler: it processes a .tex document and
// writes a PDF (or SVG pages), a drop-in for pdftex/xetex in a loom-style
// preview/build pipeline. With no -font it uses a built-in font so it runs with
// no external assets; a document's own \font wins over the default.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	engine "github.com/go-tex/engine"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// run is the testable entry point: it returns the process exit code.
func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gotex", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("o", "", "output file (default: input with .pdf/.svg)")
	outdir := fs.String("outdir", "", "output directory (latexmk-style; PDF named after the input)")
	format := fs.String("format", "pdf", "output format: pdf or svg")
	fs.Bool("pdf", false, "produce PDF (accepted for latexmk compatibility; PDF is the default)")
	fontPath := fs.String("font", "", "roman text font file (.ttf/.otf); default is built in")
	boldPath := fs.String("boldfont", "", "bold font file, bound to \\bf (so \\textbf bolds)")
	italicPath := fs.String("italicfont", "", "italic font file, bound to \\it (so \\emph slants)")
	monoPath := fs.String("monofont", "", "monospace font file, bound to \\tt (so \\texttt is fixed-width)")
	sansPath := fs.String("sansfont", "", "sans-serif font file, bound to \\sf (so \\textsf is sans)")
	size := fs.Int("size", 10, "default text size in points")
	margin := fs.Float64("margin", 72, "page margin in points")
	date := fs.String("date", "", "date text bound to \\today")
	lenient := fs.Bool("lenient", false, "skip undefined commands instead of aborting (best-effort preview of third-party documents)")
	offline := fs.Bool("offline", false, "never fetch a support tree: use only what is already on this machine (a cached bundle, TEXINPUTS/GOTEX_TEXMF, the embedded set)")
	reportSkipped := fs.Bool("report-skipped", false, "after a lenient render, print (to stderr) the undefined commands that were skipped, most frequent first — surfaces the feature gaps a best-effort render hides")
	showMessages := fs.Bool("messages", false, "print (to stderr) what the document said through \\message and \\typeout — a real TeX puts this on the terminal, and it is how a source reports which branch it took")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	input := fs.Arg(0)
	if input == "" {
		fmt.Fprintln(stderr, "usage: gotex [flags] file.tex")
		fs.PrintDefaults()
		return 2
	}
	if *format != "pdf" && *format != "svg" {
		fmt.Fprintf(stderr, "gotex: unknown -format %q (want pdf or svg)\n", *format)
		return 2
	}

	fontBytes, err := readIf(*fontPath)
	if err != nil {
		fmt.Fprintf(stderr, "gotex: %v\n", err)
		return 1
	}
	boldBytes, err := readIf(*boldPath)
	if err != nil {
		fmt.Fprintf(stderr, "gotex: %v\n", err)
		return 1
	}
	italicBytes, err := readIf(*italicPath)
	if err != nil {
		fmt.Fprintf(stderr, "gotex: %v\n", err)
		return 1
	}
	monoBytes, err := readIf(*monoPath)
	if err != nil {
		fmt.Fprintf(stderr, "gotex: %v\n", err)
		return 1
	}
	sansBytes, err := readIf(*sansPath)
	if err != nil {
		fmt.Fprintf(stderr, "gotex: %v\n", err)
		return 1
	}
	src, err := os.ReadFile(input)
	if err != nil {
		fmt.Fprintf(stderr, "gotex: %v\n", err)
		return 1
	}
	// Resolve relative \input paths against the document's directory. Restore
	// the working directory before returning: os.Chdir mutates the process-wide
	// cwd, and leaving it inside a caller's temp dir makes that dir impossible
	// to remove on Windows ("The process cannot access the file because it is
	// being used by another process") when the caller (e.g. a test) cleans up.
	if dir := filepath.Dir(input); dir != "." {
		orig, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(stderr, "gotex: %v\n", err)
			return 1
		}
		if err := os.Chdir(dir); err != nil {
			fmt.Fprintf(stderr, "gotex: %v\n", err)
			return 1
		}
		defer os.Chdir(orig)
	}
	opt := engine.Options{Font: fontBytes, BoldFont: boldBytes, ItalicFont: italicBytes, MonoFont: monoBytes, SansFont: sansBytes, Size: *size, Margin: *margin, Date: *date, Lenient: *lenient,
		// gotex renders whole documents, where a package that legitimately
		// expands for millions of steps without reading further — pgfplots does
		// — must not be mistaken for a loop.
		NoProgressLimit: engine.NoProgressLimitHeavy,
		// And the ABSOLUTE ceiling for the same reason, which is a different one:
		// a figure-heavy paper spends tens of millions of steps inside a single
		// \path while the input advances perfectly well. Without this a real
		// tikzDevice figure is cut off mid-document and reported as a loop.
		StepLimit: engine.StepLimitHeavy,
		// \jobname is the input file's own name: a document reads back what it (or
		// BibTeX) wrote beside it — \jobname.bbl above all.
		JobName: strings.TrimSuffix(filepath.Base(input), filepath.Ext(input))}
	// A document may name a class this machine does not have. Fetch it before
	// compiling — see texmf.go; nothing is fetched unless the source asks for it.
	attachTeXMF(&opt, src, *offline, stderr)

	outName := *out
	if outName == "" {
		outName = replaceExt(filepath.Base(input), "."+*format)
		if *outdir != "" {
			outName = filepath.Join(*outdir, outName)
		}
	}
	pages, diag, err := writeOutput(src, outName, *format, opt)
	switch {
	case errors.Is(err, engine.ErrNoPages):
		// pdfTeX's answer to a document that typesets nothing: say so, write
		// no file, and succeed.
		// On stderr and with the name: an older file may sit at that path.
		fmt.Fprintf(stderr, "gotex: no pages of output; %s not written\n", outName)
	case err != nil:
		fmt.Fprintf(stderr, "gotex: %v\n", err)
		return 1
	default:
		fmt.Fprintf(stdout, "gotex: wrote %s (%d page%s)\n", outName, pages, plural(pages))
	}
	// ⛔ \showthe IS NOT BEHIND A FLAG. The user asked for it by name in the document,
	// and tex.web:23721-23726 writes it to the log and the terminal whatever the
	// interaction mode. Putting it behind -messages hid it from our own measurement
	// tooling, which writes \showthe the way a real TeX documents it (#686).
	if diag.Shows != "" {
		fmt.Fprintln(stderr, diag.Shows)
	}
	if *showMessages && diag.Messages != "" {
		fmt.Fprintf(stderr, "gotex: the document said:\n%s\n", diag.Messages)
	}
	if os.Getenv("GOTEX_TRACE") != "" {
		// ⛔ NOT behind -report-skipped: that flag is about what a LENIENT render
		// dropped, and this is about the two expansion ceilings, which stop a
		// strict render just as dead. It is also the margin to them, and the
		// margin is only useful BEFORE a document crosses it — gating it on the
		// flag that reports losses would print it only once the loss happened.
		// GOTEX_TRACE is the switch that already means "explain the guard".
		fmt.Fprintf(stderr, "gotex: %d expansion step(s), longest run reading no new input: %d, longest token churn: %d\n",
			diag.ExpansionSteps, diag.NoProgressPeak, diag.ChurnPeak)
	}
	if *reportSkipped {
		reportDiagnostics(stderr, diag)
	}
	return 0
}

// reportDiagnostics prints what a lenient render may have quietly lost: the
// undefined commands it skipped (most frequent first — a high count is where
// material is being dropped), the math equations the go-tex/math layer dropped
// (invisible content loss INSIDE a formula), and the silent-swallow alarms (a runaway
// that tripped, groups left open at the end, a page-count explosion) that no skipped
// command reveals.
func reportDiagnostics(w io.Writer, d engine.Diagnostics) {
	if d.Runaway {
		fmt.Fprintln(w, "gotex: WARNING runaway guard tripped — a loop or exponential scan was aborted (content may be lost)")
	}
	if d.OpenGroups > 0 {
		fmt.Fprintf(w, "gotex: WARNING %d group(s) still open at end of document — an unbalanced { or \\begingroup (a likely swallow)\n", d.OpenGroups)
	}
	if d.PageCapHit {
		fmt.Fprintln(w, "gotex: WARNING pagination hit the page cap — a page-count explosion")
	}
	// ⛔ OVERFULL AND UNDERFULL LINES, which this engine has always detected and
	// never mentioned. It is the single most common thing a real TeX complains
	// about, and the reason a reader opens the log at all: a line past the
	// margin is visible on the page and nowhere else.
	if d.OverfullLines > 0 {
		// ⚠ POINTS PAST THE MARGIN, which is the number a real TeX prints
		// ("Overfull \hbox (133.25pt too wide)"). The first version of this said
		// "overruns its shrink by 133.2x" — wording left over from a draft that
		// measured the glue ratio, which cannot see a line with no shrinkable
		// glue at all. The unit changed and the sentence did not.
		fmt.Fprintf(w, "gotex: WARNING %d overfull line(s) — text runs past the margin; "+
			"the worst by %.2fpt\n", d.OverfullLines, d.WorstOverfull)
	}
	if d.UnderfullLines > 0 {
		fmt.Fprintf(w, "gotex: WARNING %d underfull line(s) — stretched far past comfort "+
			"(a narrow measure, or a word that could not be broken)\n", d.UnderfullLines)
	}
	if d.RunawayArgs > 0 {
		fmt.Fprintf(w, "gotex: WARNING %d macro call(s) abandoned — a \\par ended an argument "+
			"(tex.web §392); each drops what the call would have set\n", d.RunawayArgs)
		for _, e := range sortedByCount(d.RunawayMacros) {
			fmt.Fprintf(w, "  %6d  \\%s\n", e.count, e.name)
		}
	}
	// Undefined environments never show up as skipped commands: \begin{env} routes
	// through \csname, which turns a missing \env into a silent \relax. Report them
	// on their own so an unimplemented environment (whose body was then typeset in
	// the wrong mode) is not mistaken for "nothing skipped".
	if len(d.UndefinedEnvs) > 0 {
		list := sortedByCount(d.UndefinedEnvs)
		fmt.Fprintf(w, "gotex: %d undefined environment(s) — \\begin{…} of an environment the engine lacks (most frequent first):\n", len(list))
		for _, e := range list {
			fmt.Fprintf(w, "  %6d  %s\n", e.count, e.name)
		}
	}
	// A figure whose FILE could not be loaded used to be tallied as a skipped
	// \includegraphics, which named the wrong thing: the command is defined and did
	// reserve the box. Report the cause instead — only one of the three is a gap the
	// engine could close.
	// "Argument of \x has an extra }" is a RECOVERY, not a missing command: the
	// macro exists and its argument grab was abandoned. Printed among Skipped it
	// came out as "\Argument of \@authoropt has an extra }" — a sentence offered as
	// an undefined command, which is the mistake RunawayArgs was split out to stop.
	if len(d.ExtraBrace) > 0 {
		list := sortedByCount(d.ExtraBrace)
		n := 0
		for _, e := range list {
			n += e.count
		}
		fmt.Fprintf(w, "gotex: %d argument grab(s) abandoned on an extra } — the macro exists, "+
			"the call was dropped:\n", n)
		for _, e := range list {
			fmt.Fprintf(w, "  %6d  %s\n", e.count, e.name)
		}
	}
	// A package with no .sty is not a skipped command either, and it used to leave no
	// trace at all: the file was never read, and whatever the engine does not emulate
	// of it surfaces only as undefined commands, with nothing to say why.
	if len(d.PackagesWithoutSty) > 0 {
		fmt.Fprintf(w, "gotex: %d package(s) requested with no .sty to load — only the engine's own emulation of them ran, "+
			"if it has one (put the file on TEXINPUTS to run the real package):\n", len(d.PackagesWithoutSty))
		for _, p := range d.PackagesWithoutSty {
			fmt.Fprintf(w, "  %s\n", p)
		}
	}
	if len(d.FiguresDropped) > 0 {
		list := sortedByCount(d.FiguresDropped)
		n := 0
		for _, e := range list {
			n += e.count
		}
		fmt.Fprintf(w, "gotex: %d figure(s) placed as an empty box — what is lost is the PICTURE, not the layout:\n", n)
		for _, e := range list {
			fmt.Fprintf(w, "  %6d  %s\n", e.count, e.name)
		}
	}
	// A text-font package is not a skipped command — its macros are all defined —
	// so nothing else reveals that the document is set in a face it did not ask for.
	// Width is what decides how many words fit on a line, hence how long the document
	// is: acmart's Linux Libertine against our substitute measured 15.8% narrower per
	// character, two pages in eight (go-tex/engine#310).
	if len(d.FontsSubstituted) > 0 {
		names := make([]string, 0, len(d.FontsSubstituted))
		for pkg := range d.FontsSubstituted {
			names = append(names, pkg)
		}
		sort.Strings(names)
		fmt.Fprintf(w, "gotex: WARNING %d text-font package(s) requested — the document is set in the "+
			"engine's own face, of a DIFFERENT WIDTH, so its length is not the author's:\n", len(names))
		for _, pkg := range names {
			fmt.Fprintf(w, "        \\usepackage{%s} wanted %s\n", pkg, d.FontsSubstituted[pkg])
		}
	}
	if n := totalCount(d.AlignmentsAbandoned); n > 0 {
		// Its own line because nothing else shows it: the primitive is defined, its
		// preamble's commands are defined, and what reaches the page is the
		// alignment's own SOURCE. A census of undefined commands reads the leaked
		// preamble and names whatever it finds there — \noalign and \everycr, on a
		// path where neither is missing (go-tex/engine#602).
		fmt.Fprintf(w, "gotex: %d alignment(s) dropped WHOLE for want of the mandatory { — "+
			"the body, preamble included, was typeset as text:\n", n)
		for _, e := range sortedByCount(d.AlignmentsAbandoned) {
			fmt.Fprintf(w, "  %6d  %s\n", e.count, e.name)
		}
	}
	if n := totalCount(d.RegistersExhausted); n > 0 {
		// Its own line because NOTHING else can show it. The name the allocation
		// could not satisfy stays undefined, whatever used it reads 0 or vanishes,
		// and the run completes normally — so this does not reach the undefined
		// census, the skipped-command tally or the page. TeX stops here with
		// "No room for a new \count"; this engine carries on by choice, and the
		// choice was invisible (go-tex/engine#788).
		fmt.Fprintf(w, "gotex: %d register allocation(s) REFUSED — the pool of that kind is full, "+
			"so the name stays undefined and whatever used it reads 0 or vanishes:\n", n)
		for _, e := range sortedByCount(d.RegistersExhausted) {
			fmt.Fprintf(w, "  %6d  %s\n", e.count, e.name)
		}
	}
	if n := totalCount(d.RegistersOutOfRange); n > 0 {
		// ⛔ A SEPARATE LINE FROM THE ONE ABOVE, BECAUSE IT IS A SEPARATE FACT.
		// That one is a pool this engine filled; this is a register number that
		// cannot exist — \count99999, or a negative index — which TeX refuses with
		// "Bad register code". Each of these used to be a PANIC: \the\count300 took
		// the process down until the pools became eTeX's 32768 and the bound moved
		// into one place (go-tex/engine#788).
		fmt.Fprintf(w, "gotex: %d register access(es) REFUSED — the index cannot exist in any pool "+
			"(TeX answers \"Bad register code\"); a read gave 0 and a write was dropped:\n", n)
		for _, e := range sortedByCount(d.RegistersOutOfRange) {
			fmt.Fprintf(w, "  %6d  %s\n", e.count, e.name)
		}
	}
	if n := totalCount(d.FilesMissing); n > 0 {
		// Not a missing command: \input, \bibliography and \putbib all ran and
		// found nothing to read. Saying so keeps them out of the undefined channel,
		// which a census reads to choose what to implement next.
		fmt.Fprintf(w, "gotex: %d file(s) the document names were not shipped with it — "+
			"the file, not the command, is missing:\n", n)
		for _, e := range sortedByCount(d.FilesMissing) {
			fmt.Fprintf(w, "  %6d  \\%s\n", e.count, e.name)
		}
	}
	if n := totalCount(d.ReadsOutsideTree); n > 0 {
		// Not an error: reading a named file is what \input is for, and the reference
		// engine does the same. It is reported because a host compiling a document it
		// did not write is the one who can judge it — see go-tex/engine#553.
		fmt.Fprintf(w, "gotex: %d read(s) from OUTSIDE the document's directory — "+
			"an absolute path or one walking out with ../:\n", n)
		for _, e := range sortedByCount(d.ReadsOutsideTree) {
			fmt.Fprintf(w, "  %6d  %s\n", e.count, e.name)
		}
	}
	if len(d.Skipped) == 0 {
		fmt.Fprintln(w, "gotex: no undefined commands skipped")
	} else {
		// Text-mode Skipped keys are the bare command name; print with a leading \.
		//
		// BOTH numbers, because len() and the rows count different things and the
		// header used to print only the first. See the MathDropped header below for
		// what that cost.
		fmt.Fprintf(w, "gotex: %d undefined command(s) skipped, %d occurrence(s) "+
			"(most frequent first):\n", len(d.Skipped), totalCount(d.Skipped))
		for _, e := range sortedByCount(d.Skipped) {
			fmt.Fprintf(w, "  %6d  \\%s\n", e.count, printableCS(e.name))
		}
	}
	if len(d.MathDropped) > 0 {
		// MathDropped keys already carry their leading \ (or are the sentinel "$math$"),
		// so print them verbatim.
		//
		// ⛔ This header used to read "%d math equation group(s) dropped" with
		// len(d.MathDropped) — the number of distinct TRIGGERS, not of equations. On
		// one corpus paper it announced "12 math equation group(s) dropped" above
		// twelve rows summing to 58, and 58 is the number of equations the reader
		// lost: MathDropped's own documentation says it "tallies whole equations",
		// and recordMathSkip increments it once per refused equation.
		//
		// The cost was not cosmetic. Reading that line made me doubt a corpus census
		// I had built by summing the rows — which was right — and nearly retract a
		// published figure. A count and a label that disagree are worse than no
		// count.
		fmt.Fprintf(w, "gotex: %d equation(s) dropped by the math layer over %d "+
			"distinct trigger(s) (most frequent first):\n",
			totalCount(d.MathDropped), len(d.MathDropped))
		for _, e := range sortedByCount(d.MathDropped) {
			fmt.Fprintf(w, "  %6d  %s\n", e.count, e.name)
		}
	}
}

// totalCount sums a tally's values. The maps this file reports are keyed by command
// and valued by OCCURRENCES, so len() and the sum answer different questions — and a
// header that prints one while naming the other is how a correct measurement came to
// be doubted.
func totalCount(m map[string]int) int {
	n := 0
	for _, v := range m {
		n += v
	}
	return n
}

// printableCS renders a command's name the way TeX shows it, so a command whose
// name IS a control character can be read at all.
//
// \^^M — control <return>, which a line ending in a backslash makes — was the
// most frequent undefined command in a 157-paper corpus, and it printed as a bare
// "\" followed by an invisible byte. It read as noise for months. TeX's own ^^
// notation (TeXbook, Chapter 8) names it.
func printableCS(name string) string {
	var b strings.Builder
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			b.WriteString("^^")
			b.WriteRune(r ^ 0x40)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// nameCount is a command name and how many times it was dropped/skipped.
type nameCount struct {
	name  string
	count int
}

// sortedByCount flattens a name→count tally into a slice ordered by descending count,
// ties broken by name, so the report leads with where the most material was lost.
func sortedByCount(m map[string]int) []nameCount {
	list := make([]nameCount, 0, len(m))
	for name, count := range m {
		list = append(list, nameCount{name, count})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].count != list[j].count {
			return list[i].count > list[j].count
		}
		return list[i].name < list[j].name
	})
	return list
}

// writeOutput compiles src and emits it in the requested format, returning the
// page count and the compile's Diagnostics.
func writeOutput(src []byte, name, format string, opt engine.Options) (int, engine.Diagnostics, error) {
	if format == "svg" {
		pages, diag, err := engine.CompileToSVGPagesDiag(src, opt)
		if err != nil {
			return 0, diag, err
		}
		if len(pages) <= 1 {
			return len(pages), diag, os.WriteFile(name, []byte(firstOr(pages, "")), 0644)
		}
		base := strings.TrimSuffix(name, ".svg")
		for i, svg := range pages {
			if err := os.WriteFile(fmt.Sprintf("%s-%d.svg", base, i+1), []byte(svg), 0644); err != nil {
				return 0, diag, err
			}
		}
		return len(pages), diag, nil
	}
	// The PDF is streamed into a temporary file beside the destination and moved
	// onto it only once the compile has SUCCEEDED.
	//
	// os.Create truncates its target the moment it is called, before a single
	// page exists, so a compile that failed, hung or was killed left the
	// destination EMPTY — and TeX's convention is that `gotex main.tex` writes
	// main.pdf, which is very often a file somebody wants to keep. Measured on
	// 2026-09-27: a corpus sweep running the engine under `timeout` in each
	// paper's own directory emptied 136 of the 153 main.pdf it passed through,
	// in one pass, and those were the published PDFs the corpus compared against.
	//
	// A process killed outright still leaves the temporary file behind — nothing
	// can be run after SIGKILL — but the destination survives, which is the file
	// that matters. The name starts with a dot so it does not look like output.
	f, err := os.CreateTemp(filepath.Dir(name), ".gotex-*.pdf")
	if err != nil {
		return 0, engine.Diagnostics{}, err
	}
	tmp := f.Name()
	// Close deterministically and surface a write error in preference to the
	// close error. Relying on a deferred Close alone would ignore its error and
	// (on Windows) could keep the handle open past the caller's temp-dir
	// cleanup; closing here releases the handle before writeOutput returns —
	// and on Windows a rename cannot move a file that is still open.
	pages, diag, err := engine.CompileToPDFDiag(src, opt, f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp)
		return pages, diag, err
	}
	// CreateTemp makes the file 0600; the output has always been 0644.
	if err := os.Chmod(tmp, 0644); err != nil {
		os.Remove(tmp)
		return pages, diag, err
	}
	if err := os.Rename(tmp, name); err != nil {
		os.Remove(tmp)
		return pages, diag, err
	}
	return pages, diag, nil
}

// readIf reads a file, returning nil bytes (no error) when the path is empty.
func readIf(path string) ([]byte, error) {
	if path == "" {
		return nil, nil
	}
	return os.ReadFile(path)
}

func replaceExt(name, ext string) string {
	return strings.TrimSuffix(name, filepath.Ext(name)) + ext
}

func firstOr(s []string, d string) string {
	if len(s) > 0 {
		return s[0]
	}
	return d
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
