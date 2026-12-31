// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"bytes"
	"context"
	"fmt"
	"io"
)

// This file is the high-level compile API: one call turns TeX source into a PDF
// or SVG pages. It is the integration seam for an editor like loom (both are Go,
// so loom imports this package and calls Compile directly — no subprocess, no
// TeXLive). The gotex command is a thin wrapper over the same functions.

// Options configures a compile. The zero value is valid: a built-in font at 10pt
// with a 72pt (1 inch) margin.
type Options struct {
	Font       []byte  // roman text font (.ttf/.otf); nil ⇒ the built-in default
	BoldFont   []byte  // optional bold face, bound to \bf (so \textbf really bolds)
	ItalicFont []byte  // optional italic face, bound to \it (so \textit/\emph slant)
	MonoFont   []byte  // optional monospace face, bound to \tt (so \texttt is fixed-width)
	SansFont   []byte  // optional sans-serif face, bound to \sf (so \textsf is sans)
	Size       int     // font size in points (0 ⇒ 10)
	Margin     float64 // page margin in points (0 ⇒ 72)
	NoPlain    bool    // set to omit the Plain macros
	Date       string  // \today text (a pure-Go wasm build has no clock; supply it here)

	// Lenient turns an undefined control sequence from a fatal error into a
	// skipped command: the engine drops the unknown \cs (and its likely
	// [optional]/{mandatory} argument block) and carries on, recording the name
	// for reporting. This is best-effort "produce something" behaviour for real
	// third-party documents that pull in packages/classes gotex does not load —
	// an editor preview shows the typesettable content instead of one hard error.
	// The default (false) is strict: an undefined cs aborts, as TeX does.
	Lenient bool

	// NoProgressLimit raises the ceiling on expansion steps taken with no new
	// base input consumed — the guard that stops a non-terminating expansion.
	// Zero keeps the engine's own, which is tight enough that a loop aborts in a
	// tenth of a second.
	//
	// A program that renders whole documents should ask for
	// NoProgressLimitHeavy: two million steps is too tight for a real
	// package, and pgfplots — which needs three to four million both to load and
	// to draw — stops the document dead without the headroom. It is not the
	// default because a genuine loop then takes ten times as long to abort, and a
	// caller exercising the guard wants it tight.
	NoProgressLimit int

	// StepLimit raises the ABSOLUTE ceiling on expansion steps — the coarse
	// backstop that stops a compile however well the input is advancing. Zero
	// keeps the engine's own.
	//
	// ⛔ A program that renders whole documents should ask for StepLimitHeavy.
	// The engine's own ceiling carries the comment "a large real document stays
	// well under it", and that is false for a figure-heavy paper: one tikzDevice
	// picture of 489 KB — R's output, thousands of coordinates, every one of them
	// through pgfmath — spends tens of millions of steps inside a single \path.
	// Measured on arXiv 2405.11065 with the real pgf sources: at the engine's own
	// ceiling it renders 7 pages of 18 and reports a runaway; with this raised it
	// renders all 18 and reports none. The no-progress ceiling is NOT what was
	// stopping it — raised twentyfold it changes nothing, which is the mistake
	// go-tex/engine#360 recorded for seven weeks.
	//
	// It is not the default for the same reason NoProgressLimit is not: a caller
	// exercising the guard wants it tight, and a genuine loop that also fails to
	// trip the no-progress guard would run far longer before this one caught it.
	StepLimit int

	// Resolve supplies class, package and \input files that the process cannot
	// read from disk, so a host can hand the engine a texmf tree it holds in
	// memory. It is given the file name the document asked for, already carrying
	// an extension (article.cls, beamerbasetitle.sty, pgfcore.code.tex), and
	// returns the file's bytes.
	//
	// It is consulted AFTER the document's own directory and TEXINPUTS/
	// GOTEX_TEXMF — a file next to the document still overrides — and BEFORE the
	// small base set embedded in the binary, so a host that supplies a real
	// article.cls gets its own rather than the built-in one.
	//
	// This is what a build with no filesystem needs: in js/wasm every os.ReadFile
	// fails, so without it a browser host can compile nothing beyond the embedded
	// set. Such a host fetches the files it needs (driven by a scan of the source
	// for \usepackage and friends), keeps them in a map, and answers from it —
	// the engine's own reading stays synchronous.
	//
	// nil (the default) means no host resolver: disk and the embedded set only.
	Resolve func(name string) ([]byte, bool)

	// JobName is TeX's \jobname: the main input file's name without its
	// extension. A document reads and writes files named after it — \jobname.bbl
	// is where LaTeX's own \bibliography looks first, and .aux/.toc/.nav are the
	// same family. Empty keeps TeX's own default for a nameless job, "texput".
	JobName string

	// Structure receives the document's structural events — headings, captions,
	// citations — as the engine ran them, after macro expansion (see
	// structure.go). The Compile functions deliver the events of the final pass
	// only, in document order, before they return; an engine built with
	// NewDocument delivers each as it is raised. nil (the default) exports nothing.
	Structure StructureSink

	// Context bounds macro expansion in wall-clock time. When it is done,
	// expansion stops at the next poll — every 4096 tokens read back from macro
	// bodies — and the compile returns an error that wraps ctx.Err():
	// errors.Is(err, context.DeadlineExceeded) holds. It is polled during
	// expansion only: line breaking, font and image loading and rendering run to
	// their end once begun, and a stop is not a runaway (Diagnostics.Runaway
	// stays false).
	//
	// ⛔ It stops a LENIENT compile too. The expansion ceilings bound WORK, and a
	// lenient render that trips one still renders what it built; a deadline is
	// the caller asking for the compile to end, so it ends with an error. A host
	// that compiles untrusted documents should set one: the work ceilings are
	// sized for real documents, and at StepLimitHeavy a hostile one may still
	// take tens of seconds before any of them fires.
	//
	// It is polled, never watched: no goroutine is started, so nothing outlives
	// the compile. nil (the default) means no deadline.
	Context context.Context
}

func (o Options) size() int {
	if o.Size <= 0 {
		return 10
	}
	return o.Size
}

func (o Options) margin() float64 {
	if o.Margin <= 0 {
		return 72
	}
	return o.Margin
}

// NewDocument builds an engine configured from opts: the Plain macros loaded
// (unless NoPlain) and the text font family set. It is the starting point for
// programmatic use when callers want to Run source incrementally before
// rendering.
func NewDocument(opt Options) (*Engine, error) {
	e, err := buildEngine(opt, false)
	if err == nil {
		// No passes: the caller drives Run, so a sink is handed each event as
		// it happens. Only a sink: direct delivery to a nil one would be a call
		// through a nil interface.
		e.structureDirect = opt.Structure != nil
	}
	return e, err
}

// buildEngine builds an engine with macros and the font family. Fonts are bound
// after the macro layers so \rm/\bf/\it win over the LaTeX kernel's no-op stubs.
func buildEngine(opt Options, latex bool) (*Engine, error) {
	e := New()
	e.resolve = opt.Resolve
	e.jobName = opt.JobName
	e.structure = opt.Structure
	e.ctx = opt.Context // before the macro layers: loading LaTeX is work a deadline covers
	if opt.NoProgressLimit > 0 {
		e.tightLimit = opt.NoProgressLimit
	}
	if opt.StepLimit > 0 {
		e.stepLimit = opt.StepLimit
	}
	if !opt.NoPlain {
		if err := e.LoadPlain(); err != nil {
			return nil, fmt.Errorf("texengine: loading macros: %w", err)
		}
	}
	if latex {
		if err := e.LoadLaTeX(); err != nil {
			return nil, fmt.Errorf("texengine: loading LaTeX: %w", err)
		}
	}
	// \jobname names the main input file, and a document reads files named after
	// it: \jobname.bbl (the bibliography LaTeX itself inputs), .aux, .toc, .nav.
	// It is defined AFTER the macro layers, which carry the "texput" default a
	// nameless job keeps.
	if opt.JobName != "" {
		e.define("jobname", &meaning{kind: mMacro, body: stringToToks(opt.JobName)}, true)
	}
	fontBytes := opt.Font
	// The small-caps face is bound only with the default family: a host that names
	// its own roman has named no small caps to go with it, and \scshape then keeps
	// the no-op the kernel layer defines rather than switching to Latin Modern.
	var capsBytes []byte
	// The slanted face, likewise: Latin Modern's own with the default family, the
	// italic otherwise (NFSS's substitution for a family with no slanted shape).
	slantBytes := opt.ItalicFont
	// And the bold italic and bold slanted shapes, which only the default family
	// has: without them a series and a shape switch fall back to the last one
	// alone, as they always did (see nfss.go).
	var boldItalicBytes, boldSlantBytes, capsSlantBytes []byte
	var sansBoldBytes, sansObliqueBytes, sansBoldObliqueBytes []byte
	if fontBytes == nil {
		capsBytes = lmRomanCaps
		slantBytes = lmRomanSlant
		boldItalicBytes, boldSlantBytes = lmRomanBoldItalic, lmRomanBoldSlant
		capsSlantBytes = lmRomanCapsOblique
		// No face named: the whole default FAMILY is Latin Modern, as tectonic's. A
		// caller that names only some faces keeps exactly what it named.
		fontBytes = lmRomanRegular
		if opt.BoldFont == nil {
			opt.BoldFont = lmRomanBold
		}
		if opt.ItalicFont == nil {
			opt.ItalicFont = lmRomanItalic
		}
		if opt.MonoFont == nil {
			opt.MonoFont = lmMonoRegular
		}
		if opt.SansFont == nil {
			opt.SansFont = lmSansRegular
		}
		if opt.SansFont != nil && sameBytes(opt.SansFont, lmSansRegular) {
			sansBoldBytes, sansObliqueBytes, sansBoldObliqueBytes = lmSansBold, lmSansOblique, lmSansBoldOblique
		}
	}
	reg, err := NewOpenTypeFont(fontBytes, float64(opt.size()))
	if err != nil {
		return nil, fmt.Errorf("texengine: font: %w", err)
	}
	e.SetFont(reg)
	e.today = opt.Date
	e.lenient = opt.Lenient
	e.bindFont("rm", reg)
	if err := e.bindOptionalFont("bf", opt.BoldFont, opt.size()); err != nil {
		return nil, err
	}
	if err := e.bindOptionalFont("it", opt.ItalicFont, opt.size()); err != nil {
		return nil, err
	}
	// ⛔ "sl" WAS THE ITALIC EVEN WITH THE DEFAULT FAMILY, which has a slanted shape
	// of its own (tulmr.fd m/sl). \ps@headings and \ps@myheadings set the running
	// head in \slshape (latex.go), and tectonic sets it in LMRomanSlant10 where this
	// set LMRoman10-Italic: a different design, narrower, with italic letterforms.
	if err := e.bindOptionalFont("sl", slantBytes, opt.size()); err != nil {
		return nil, err
	}
	if err := e.bindOptionalFont("tt", opt.MonoFont, opt.size()); err != nil {
		return nil, err
	}
	if err := e.bindOptionalFont("sf", opt.SansFont, opt.size()); err != nil {
		return nil, err
	}
	if err := e.bindOptionalFont(sansBoldName, sansBoldBytes, opt.size()); err != nil {
		return nil, err
	}
	if err := e.bindOptionalFont(sansItalicName, sansObliqueBytes, opt.size()); err != nil {
		return nil, err
	}
	if err := e.bindOptionalFont(sansBoldSlantName, sansBoldObliqueBytes, opt.size()); err != nil {
		return nil, err
	}
	if err := e.bindOptionalFont("sc", capsBytes, opt.size()); err != nil {
		return nil, err
	}
	if err := e.bindOptionalFont(boldItalicName, boldItalicBytes, opt.size()); err != nil {
		return nil, err
	}
	if err := e.bindOptionalFont(boldSlantName, boldSlantBytes, opt.size()); err != nil {
		return nil, err
	}
	if err := e.bindOptionalFont(capsSlantName, capsSlantBytes, opt.size()); err != nil {
		return nil, err
	}
	e.aliasFontSwitches()
	return e, nil
}

// aliasFontSwitches makes the NFSS declarations (\bfseries, \itshape, …) direct
// copies of the low-level font switches (\bf, \it, …) rather than macros that
// call them by name. LaTeX's \textbf/\textit/… go through the NFSS names, so a
// document that "modernises" a deprecated switch with \renewcommand{\bf}{\textbf}
// (common in older sources) must not turn \textbf into an infinite self-reference
// (\textbf→\bfseries→\bf→\textbf…), which otherwise consumes the whole document.
func (e *Engine) aliasFontSwitches() {
	for _, p := range [][2]string{
		{"bfseries", "bf"}, {"itshape", "it"}, {"slshape", "sl"}, {"scshape", "sc"},
		{"ttfamily", "tt"}, {"sffamily", "sf"}, {"rmfamily", "rm"},
		{"normalfont", "rm"}, {"upshape", "rm"}, {"mdseries", "rm"},
		// \ulcshape undoes small capitals (the kernel's rule sc+ulc is n); nfss.go
		// gives it its meaning, the roman face is only its fallback.
		{"ulcshape", "rm"},
	} {
		if m := e.eq[p[1]]; m != nil {
			cp := *m
			cp.name = p[0]
			e.eq[p[0]] = &cp
		}
	}
}

// bindFont defines a control sequence that selects the given font.
func (e *Engine) bindFont(name string, f fontFace) {
	e.eq[name] = &meaning{kind: mFont, font: f, name: name}
}

func (e *Engine) bindOptionalFont(name string, data []byte, size int) error {
	if data == nil {
		return nil
	}
	f, err := NewOpenTypeFont(data, float64(size))
	if err != nil {
		return fmt.Errorf("texengine: %s font: %w", name, err)
	}
	e.bindFont(name, f)
	// ⛔ THE TYPEWRITER FACE IS NOT HYPHENATED, and the reference says so in its
	// font-shape declaration rather than anywhere a document can see:
	// tulmtt.fd:51 is `\hyphenchar \font\m@ne`. tex.web §896 then refuses to
	// hyphenate any word set in it — which is how code, identifiers and file
	// names survive a narrow measure intact.
	//
	// This engine reads no .fd files, so this binding is the equivalent place.
	// It applies to whatever face the host supplied for "tt": a host that passes
	// its own monospace font gets the same rule, because the rule is about what
	// the face is FOR and not about which file it is.
	if name == "tt" {
		e.setHyphenChar(f, -1)
	}
	return nil
}

// CompileToPDF processes TeX source and writes a PDF to w, returning the page
// count. A document's own \font/\hsize/… override the option defaults.
func CompileToPDF(src []byte, opt Options, w io.Writer) (int, error) {
	e, err := compile(src, opt)
	if err != nil {
		return 0, err
	}
	if err := e.RenderPDF(w, e.renderMargin(opt.margin())); err != nil {
		return 0, err
	}
	if err := e.assemblyErr(); err != nil {
		return 0, err
	}
	return len(e.Pages()), nil
}

// assemblyErr is the error a page's ASSEMBLY raised, or nil.
//
// Run is over before the pages exist: Pages() breaks the main vertical list and
// typesets each page's running head and foot afterwards, out of the macros the
// document left (fancyhdr's fields, beamer's headline and footline). An error
// raised there — an undefined command in a head, in a strict run — lands in
// e.err like any other, and nothing read it: the PDF was written, the exit
// status was 0, and the head that raised it was simply blank
// (go-tex/engine#974). Every Compile* entry point asks here after rendering, so
// such an error fails the compile exactly as the same error in the body does.
func (e *Engine) assemblyErr() error {
	if e.err == nil {
		return nil
	}
	return fmt.Errorf("%w (raised while the pages were assembled: in a running head, foot or output routine)", e.err)
}

// CompileToSVGPages processes TeX source and returns one SVG string per page —
// the form an editor preview pane consumes directly.
func CompileToSVGPages(src []byte, opt Options) ([]string, error) {
	e, err := compile(src, opt)
	if err != nil {
		return nil, err
	}
	pages := e.RenderPages(e.renderMargin(opt.margin()))
	if err := e.assemblyErr(); err != nil {
		return nil, err
	}
	return pages, nil
}

// CompileToSVGPagesReport is CompileToSVGPages that also returns the tally of
// undefined control sequences the (lenient) compile skipped — see SkippedCommands.
// It lets a caller surface the feature gaps a best-effort render would otherwise
// hide: an unimplemented command silently dropped can take a document's whole body
// with it (a class's frontmatter macro, \subfile, …) while the page still looks
// plausible. Ranked over a corpus, the tally points straight at what is worth
// implementing.
func CompileToSVGPagesReport(src []byte, opt Options) ([]string, map[string]int, error) {
	e, err := compile(src, opt)
	if err != nil {
		return nil, nil, err
	}
	pages := e.RenderPages(e.renderMargin(opt.margin()))
	if err := e.assemblyErr(); err != nil {
		return nil, e.SkippedCommands(), err
	}
	return pages, e.SkippedCommands(), nil
}

// CompileToSVGPagesDiag is CompileToSVGPages that also returns the compile's
// Diagnostics (undefined commands plus the silent-swallow flags — see Diagnostics),
// for a preview UI's log panel or a corpus report.
func CompileToSVGPagesDiag(src []byte, opt Options) ([]string, Diagnostics, error) {
	e, err := compile(src, opt)
	if err != nil {
		return nil, Diagnostics{}, err
	}
	pages := e.RenderPages(e.renderMargin(opt.margin()))
	if err := e.assemblyErr(); err != nil {
		return nil, e.Diagnostics(), err
	}
	return pages, e.Diagnostics(), nil
}

// CompileToPDFDiag is CompileToPDF that also returns the compile's Diagnostics.
func CompileToPDFDiag(src []byte, opt Options, w io.Writer) (int, Diagnostics, error) {
	e, err := compile(src, opt)
	if err != nil {
		return 0, Diagnostics{}, err
	}
	if err := e.RenderPDF(w, e.renderMargin(opt.margin())); err != nil {
		return 0, e.Diagnostics(), err
	}
	if err := e.assemblyErr(); err != nil {
		return 0, e.Diagnostics(), err
	}
	return len(e.Pages()), e.Diagnostics(), nil
}

// CompileToPDFReport is CompileToPDF that also returns the skipped-command tally
// (see CompileToSVGPagesReport / SkippedCommands).
func CompileToPDFReport(src []byte, opt Options, w io.Writer) (int, map[string]int, error) {
	e, err := compile(src, opt)
	if err != nil {
		return 0, nil, err
	}
	if err := e.RenderPDF(w, e.renderMargin(opt.margin())); err != nil {
		return 0, e.SkippedCommands(), err
	}
	if err := e.assemblyErr(); err != nil {
		return 0, e.SkippedCommands(), err
	}
	return len(e.Pages()), e.SkippedCommands(), nil
}

// maxReruns bounds how many extra render passes compile will spend chasing a
// stable set of page numbers, after the auxiliary pass and the first render.
// LaTeX bounds this too — it asks the user to rerun and eventually gives up —
// because a document can oscillate and never settle.
const maxReruns = 2

// compile builds an engine and runs the source, ready for rendering. When the
// document defines cross-reference \labels it compiles twice — the first pass
// gathers the label table (so forward \refs resolve), exactly as LaTeX uses its
// .aux file — carrying the labels into the second, rendered pass.
//
// Two passes are not always enough. The auxiliary pass lays out a document whose
// table of contents and index are still empty, so it is SHORTER than the one the
// reader gets: every page number it collects can be too low, and a table of
// contents long enough to spill onto a second page shifts every entry it lists
// by one. LaTeX meets the same problem and answers it by rerunning until the
// numbers stop moving ("Rerun to get cross-references right"). So does compile —
// but it only pays for a rerun when the numbers actually moved, since deciding
// that is free: the rendered pass can be asked where its own markers fell and
// the answer compared with what it was handed.
func compile(src []byte, opt Options) (*Engine, error) {
	e, err := compilePasses(src, opt)
	if err == nil {
		// Every pass raised every structural event; only the returned engine's
		// reach the sink (structure.go).
		e.flushStructure()
	}
	return e, err
}

// compilePasses runs the passes compile describes and returns the final engine.
func compilePasses(src []byte, opt Options) (*Engine, error) {
	src = []byte(normalizeEOL(string(src))) // tolerate a CRLF document (e.g. from Windows)
	latex := isLaTeX(src)
	if latex && needsTwoPass(src) {
		aux, err := buildEngine(opt, true)
		if err != nil {
			return nil, err
		}
		if _, err := aux.Run(string(src)); err != nil {
			return nil, err
		}
		aux.finalizePages()
		prev := aux
		for rerun := 0; ; rerun++ {
			e, err := buildEngine(opt, true)
			if err != nil {
				return nil, err
			}
			e.carryCrossRefs(prev)
			if _, err := e.Run(string(src)); err != nil {
				return nil, err
			}
			// What this pass was handed, before finalizePages overwrites it with
			// what this pass itself produced.
			was := e.labelPages
			e.finalizePages()
			if rerun == maxReruns || e.crossRefsAgree(was) {
				return e, nil
			}
			prev = e
		}
	}
	e, err := buildEngine(opt, latex)
	if err != nil {
		return nil, err
	}
	if _, err := e.Run(string(src)); err != nil {
		return nil, err
	}
	if latex && e.wroteNav() {
		// A beamer talk reads the .nav its previous run wrote: without it the
		// navigation bars have no sections and \inserttotalframenumber is 1.
		// LaTeX needs the same second run (beamer's .nav changes, latexmk and
		// tectonic rerun), and one is enough: the second run reads the .nav the
		// first wrote, and the sections and frames it lists do not move.
		// One error path for both steps: buildEngine has already succeeded with
		// these options, so only the run can fail here.
		again, err := buildEngine(opt, latex)
		if err == nil {
			again.carryAuxFile(e)
			_, err = again.Run(string(src))
		}
		if err != nil {
			return nil, err
		}
		return again, nil
	}
	return e, nil
}

// wroteNav reports whether the run left a non-empty \jobname.nav: beamer's record
// of the sections, subsections and frames that the next run lays its navigation
// out from.
func (e *Engine) wroteNav() bool {
	s, ok := e.fileAtEnd(e.jobFile(".nav"))
	return ok && s != ""
}

// isLaTeX reports whether the source looks like a LaTeX document. Both
// \documentclass and \begin{document} are markers plain TeX never uses, and a
// LaTeX document always carries at least one of them in the MAIN file — even when
// \documentclass sits in an \input'ed preamble (a common arXiv layout where
// main.tex is `\input{preamble}` … `\begin{document}` …). Detecting only
// \documentclass missed that shape, so the LaTeX kernel never loaded and the
// document ran in degraded plain mode: strict mode died on the first kernel-only
// helper, and lenient mode silently dropped every undefined LaTeX command.
func isLaTeX(src []byte) bool {
	return bytes.Contains(src, []byte(`\documentclass`)) ||
		bytes.Contains(src, []byte(`\begin{document}`))
}

// NoProgressLimitHeavy is the ceiling a program that renders whole documents
// should put in Options.NoProgressLimit. See tightLoopStepsHeavy for what it
// costs and what it buys.
const NoProgressLimitHeavy = tightLoopStepsHeavy

// StepLimitHeavy is the absolute ceiling a program that renders whole documents
// should put in Options.StepLimit. See maxExpandStepsHeavy for the measurement
// that sets it.
const StepLimitHeavy = maxExpandStepsHeavy
