// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

// This file holds the LaTeX2e "class kernel" substrate: the mechanical constants,
// registers, flags, font aliases and no-op declarations that real .cls / .sty
// files (article.cls, book.cls, …) are built on top of but that carry no
// algorithm of their own. It is authored in pure TeX and loaded by LoadLaTeX
// right after LaTeX2eKernelHelpers (kernelhelpers.go), so a class file can be
// \input without tripping on an "undefined control sequence" for a plain
// register or a font-switch alias.
//
// SCOPE / non-goals. This layer defines only the *mechanical* gap between the
// kernel-helper layer and a class file: number/length constants (\p@, \@M, the
// \@vpt … size numbers), scratch and page/layout/list/float registers, the
// \if@… boolean flags, the NFSS font-switch aliases (mapped onto the engine's
// existing \rm/\bf/\it/… no-ops — there is no real font-series/shape machinery),
// and best-effort no-ops for the declaration commands a class preamble runs
// (\NeedsTeXFormat, \DeclareRobustCommand, \markboth, \addcontentsline, …).
//
// It deliberately does NOT define the algorithmic pieces a class relies on —
// \@startsection / \@sect / \list / \@setfontsize / \@float / \secdef / … —
// nor the low-level TeX primitives \ifdim / \divide / \long / \newbox /
// \leavevmode / \everypar / \sfcode / \hb@xt@. Those are provided elsewhere in
// the engine (Go primitives or the sectioning/list layer); stubbing them here
// would collide.
//
// Register layout is best-effort: allocating a name via \newdimen / \newskip /
// \newcount makes an assignment to it (or a \setlength on it) a valid store, so
// a class's `\setlength\leftmargini{...}` or `\itemsep=...` completes; the
// numbers do not (yet) drive real page layout.
//
// Glue idiom. \@plus / \@minus / \@width are defined here exactly as real LaTeX
// (as the bare keywords). The engine's glue scanner now expands while matching the
// `plus` / `minus` keywords and supports TeX's factor×internal-dimen products, so
// the classic LaTeX rubber-length idiom `\z@ \@plus 3\p@` assembles its full glue
// (0pt plus 3pt) — see classkernel_test.go.

// LaTeX2eClassKernel is the LaTeX2e class-kernel substrate, loaded by LoadLaTeX
// right after LaTeX2eKernelHelpers.
const LaTeX2eClassKernel = `
\catcode64=11
% ── numeric / length constants ──────────────────────────────────────────────
% \p@ = 1pt as a dimen (so 3\p@, \setlength\x\p@ read it). \z@ / \z@skip already
% come from the kernel-helper layer (kernelhelpers.go) as a \newdimen / \newskip.
\newdimen\p@ \p@=1pt
% \@plus / \@minus / \@width / \@height / \@depth: the plain-TeX/LaTeX keyword
% macros, defined exactly as real latex.ltx (bare keywords). The engine's glue
% scanner expands while matching keywords, so the \z@ \@plus 3\p@ idiom assembles
% its full rubber glue (0pt plus 3pt).
\def\@width{width}
\def\@height{height}
\def\@depth{depth}
\def\@plus{plus}
\def\@minus{minus}
% Big integer constants used as penalties / limits. Real LaTeX uses
% \mathchardef; \newcount avoids any \chardef range question and \the still
% prints the value.
\newcount\@M \@M=10000
\newcount\@m \@m=1000
\newcount\@Mi \@Mi=10001
\newcount\@Mii \@Mii=10002
\newcount\@Miii \@Miii=10003
\newcount\@Miv \@Miv=10004
% Font-size number macros consumed by \@setfontsize (\@xpt → 10, …), verbatim
% from latex.ltx:7852-7863. The top four are NOT round numbers — the ladder is
% geometric above \normalsize — and copying them rounded cost \huge three quarters
% of a point and gave \Huge an eighth of a point too much. It did not show while
% \@setfontsize threw the size away.
\def\@vpt{5}
\def\@vipt{6}
\def\@viipt{7}
\def\@viiipt{8}
\def\@ixpt{9}
\def\@xpt{10}
\def\@xipt{10.95}
\def\@xiipt{12}
\def\@xivpt{14.4}
\def\@xviipt{17.28}
\def\@xxpt{20.74}
\def\@xxvpt{24.88}
% ── scratch registers ───────────────────────────────────────────────────────
% \@tempdima/b, \@tempcnta/b, \@tempskipa/b already come from the kernel-helper
% layer; only \@tempdimc and the scratch box are added here. The engine has no
% \newbox (a class-kernel algorithmic piece owned elsewhere); \@tempboxa is
% allocated with \newsavebox so \sbox\@tempboxa / \usebox\@tempboxa are valid.
\newdimen\@tempdimc
\newsavebox{\@tempboxa}
% ── page / layout dimens ────────────────────────────────────────────────────
% \paperwidth/\paperheight are geometry-package option keys in the engine, not
% registers; allocate them so a class may \setlength them. \parindent /
% \baselineskip / \hsize / \vsize are engine parameters (untouched).
\newdimen\paperwidth
\newdimen\paperheight
% The geometry package publishes its computed margins under these names, and
% packages read them rather than recomputing: beamer's headline and footline
% templates indent by \Gm@lmargin, and beamer decides between the current and the
% pre-5.0 geometry interface by testing whether \Gm@lmargin is defined at all.
% Allocating them (the engine's own geometry handler fills them in — see
% publishGeometry) is what puts beamer on its modern path; left undefined, it took
% the compatibility branch and every frame lost its width.
% \@colht and \@colroom are LaTeX's page-height registers: the output routine keeps
% the height still free in the current column there, and a class that resizes the
% text block assigns them alongside \vsize. Unallocated, they did more than go
% missing — beamer's \beamer@calculateheadfoot ends
%
%	\@colht\textheight  \@colroom\textheight  \vsize\textheight
%
% and with \@colht undefined the skipped command left \textheight (which IS \vsize
% here) standing in vertical mode, where it read the FOLLOWING token as its value
% and set the page height to zero. Every beamer frame then went on one endless page.
% \@classoptionslist holds the options given to \documentclass, and \@raw@classoptionslist
% the same list before spaces are stripped. ltclass.dtx initialises BOTH to \relax
% (\let\@classoptionslist\relax) and \documentclass overwrites them on the first class
% load; code then tests \ifx\@classoptionslist\relax before iterating.
%
% They matter because packages iterate over the list to pick up class options they
% recognise, and \@for over an UNDEFINED control sequence does not iterate — it
% swallows what follows. beamer does exactly that, unguarded, in both
% \beamer@filterclassoptions and \ProcessOptionsBeamer, so a theme built on
% \ProcessOptionsBeamer took the rest of the document with it.
\let\@classoptionslist\relax
\let\@raw@classoptionslist\relax
\newdimen\@colht
\newdimen\@colroom
\newdimen\Gm@lmargin
\newdimen\Gm@rmargin
\newdimen\Gm@tmargin
\newdimen\Gm@bmargin
\newdimen\hangindent
\newdimen\overfullrule
\newdimen\maxdepth
\newskip\topskip
\newskip\parskip
% \lineskip is a real parameter (see its prim): a \newskip here SHADOWED it, and
% with it the whole §679 rule — \offinterlineskip sets \lineskip\z@ and still left
% 1pt between boxes. FOURTH time in this codebase: \lastskip, \prevdepth,
% \lineskiplimit and now this. TestEngineParametersAreNotShadowed asserts the set.
\newskip\normallineskip
\newdimen\arraycolsep
\newdimen\arrayrulewidth
\newdimen\doublerulesep
\newdimen\tabcolsep
\newdimen\tabbingsep
\newdimen\fboxrule
\newdimen\fboxsep
% The values the kernel itself gives them (latex.ltx:16096-16097); a class may
% change them, and \fbox and \colorbox read them as they stand (boxframe.go).
\fboxsep=3pt \fboxrule=.4pt
\newcount\col@number
% ── float placement counters ────────────────────────────────────────────────
% \setcounter is a NO-OP on a counter nobody declared, so amsart's
% \setcounter{topnumber}{4} (amsart.cls:1317) did nothing at all and every class
% kept article's values. The values set here ARE article's, which the class read
% afterwards replaces when it wants others.
\newcounter{topnumber}\setcounter{topnumber}{2}
\newcounter{bottomnumber}\setcounter{bottomnumber}{1}
\newcounter{totalnumber}\setcounter{totalnumber}{3}
\newcounter{dbltopnumber}\setcounter{dbltopnumber}{2}
% Et les fractions, qui vont avec. Elles n'existaient nulle part: un document sous
% une classe émulée les trouvait INDÉFINIES, donc le repli vers les valeurs
% d'article était accidentel et non énoncé — et un \renewcommand\topfraction du
% document portait sur une macro qui n'était pas là. Les valeurs sont celles
% d'article (article.cls:122-127), que la classe ou le paquet lu ensuite remplace.
\providecommand\topfraction{.7}
\providecommand\bottomfraction{.3}
\providecommand\textfraction{.2}
\providecommand\floatpagefraction{.5}
\providecommand\dbltopfraction{.7}
\providecommand\dblfloatpagefraction{.5}
% ── list dimens / skips ─────────────────────────────────────────────────────
\newdimen\leftmargin
\newdimen\leftmargini
\newdimen\leftmarginii
\newdimen\leftmarginiii
\newdimen\leftmarginiv
\newdimen\leftmarginv
\newdimen\leftmarginvi
\newdimen\rightmargin
\newdimen\labelwidth
\newdimen\labelsep
\newdimen\itemindent
\newdimen\listparindent
\newskip\itemsep
\newskip\parsep
\newskip\topsep
\newskip\partopsep
% \@topsepadd is where \@trivlist accumulates \topsep + \partopsep, and what
% \endtrivlist adds back below (latex.ltx l.11406).
\newskip\@topsepadd
% ── display skips ───────────────────────────────────────────────────────────
\newskip\abovedisplayskip
\newskip\belowdisplayskip
% url.sty declares \newmuskip\Urlmuskip and papers set it (\Urlmuskip=0mu plus 1mu,
% 18 of the 22127-paper pool). Undeclared, the command was skipped and its VALUE
% stayed in the input — "=0mu plus 1mu" typeset itself, and in the preamble that
% opened a page: one paper's first page carried those eleven characters and nothing
% else. A skip register holds it; the mu unit has been scannable since #248.
\newskip\Urlmuskip
\newskip\abovedisplayshortskip
\newskip\belowdisplayshortskip
% ── standard vertical-space amounts (latex.ltx) ─────────────────────────────
% In LaTeX \bigskip is \vspace\bigskipamount (ltspace.dtx), so it ends with
% \vskip\z@skip and a following \addvspace adds to it instead of merging. The
% Plain layer's rigid \vskip versions are replaced; in horizontal mode the
% paragraph is still ended first, as they did.
\newskip\bigskipamount \bigskipamount=12pt plus 4pt minus 4pt
\newskip\medskipamount \medskipamount=6pt plus 2pt minus 2pt
\newskip\smallskipamount \smallskipamount=3pt plus 1pt minus 1pt
\def\smallskip{\ifhmode\par\fi\vspace{\smallskipamount}}
\def\medskip{\ifhmode\par\fi\vspace{\medskipamount}}
\def\bigskip{\ifhmode\par\fi\vspace{\bigskipamount}}
\newskip\@outerparskip
% ── float dimens / registers ────────────────────────────────────────────────
% \footins / \@mpfootins are inserts in real LaTeX (\newinsert); the engine has
% no inserts, so allocate them as \newcount pointing at high, otherwise-unused
% register numbers, keeping \skip\footins / \dimen\footins valid scratch stores
% that never collide with a \newskip/\newdimen allocation.
% ⛔⛔ AND THEY CARRY LaTeX'S DEFAULTS HERE, because a register declared and left
% at zero cannot be told from one a document deliberately set to zero.
%
% classes.dtx:1440-1442 (and :1445-1447 for 11pt, :1450-1452 for 12pt, which give
% the same \floatsep and \textfloatsep) is where a real class states them. Until
% now this kernel declared them with \newskip and nothing else, so they were 0pt
% unless a class assigned them, and the Go side guarded every read with
%
%	if s := e.namedSkip("textfloatsep"); s.width > 0 { … } else { 20pt }
%
% — a fallback for "no class loaded" that also swallowed \textfloatsep=0pt.
%
% ⚠ MEASURED, which is how it was found. article at 11pt, a [t] float, the gap
% from the caption's baseline to the first text baseline below it:
%
%	\textfloatsep default   reference 33.13pt   ours 35.72pt
%	\textfloatsep=0pt       reference 13.21pt   ours 35.72pt   ← unchanged
%
% The reference moved by 19.92pt, which is the glue it was told to drop. We did
% not move at all: the document's zero reached the register and the register's
% reader threw it away.
%
% Stating the defaults here is what lets the reader drop its guard: with no class
% these are LaTeX's own values, with a class the class overwrites them, and a
% document that writes 0pt is obeyed.
\newskip\floatsep     \floatsep=12pt plus 2pt minus 2pt
\newskip\textfloatsep \textfloatsep=20pt plus 2pt minus 4pt
\newskip\intextsep    \intextsep=12pt plus 2pt minus 2pt
\newskip\dblfloatsep  \dblfloatsep=12pt plus 2pt minus 2pt
\newskip\dbltextfloatsep \dbltextfloatsep=20pt plus 2pt minus 4pt
\newdimen\footnotesep
\newcount\footins \footins=255
\newcount\@mpfootins \@mpfootins=254
\newskip\@fptop
\newskip\@fpbot
% \@fpsep is read by the float-page selection (floatplace.go fpSep) and a class that
% states none (the native revtex, whose aps10pt4-2.rtx:129 says 8pt plus 2fil) would
% read 0pt, 8pt shorter between the floats of a float page than before it was read.
\newskip\@fpsep \@fpsep=8pt plus 2fil
\newskip\@dblfptop
\newskip\@dblfpbot
\newskip\@dblfpsep
% ── penalty / counter registers ─────────────────────────────────────────────
% ⛔ NO \newcount FOR THESE FIVE. They are TeX parameters the engine already
% holds with LaTeX's values (texparams.go: widow 150, club 150, interline 0,
% predisplay 10000, postdisplay 0), and a \newcount here allocates a REGISTER of
% the same name that shadows the parameter — \the\widowpenalty then reads 0 and
% every assignment writes to the register the engine never looks at. Measured
% against tectonic on \documentclass[11pt]{book}: club 10000/0, widow 150/0,
% predisplay 10000/0, broken 100/0, and \displaywidowpenalty — the one name NOT
% allocated here — was already right at 50. The same trap is documented a few
% lines below for \lineskip and in amssubstrate.go for \tolerance.
\newcount\@lowpenalty \@lowpenalty=51
\newcount\@medpenalty \@medpenalty=151
\newcount\@highpenalty \@highpenalty=301
% article.cls: \@beginparpenalty, \@endparpenalty and \@itempenalty are all
% -\@lowpenalty. Lists emit them (\gotex@firstitemspace, \@iteminterspace,
% \gotex@endparenv): they are the breakpoints TeX prefers around a list.
\newcount\@beginparpenalty \@beginparpenalty=-51
\newcount\@endparpenalty \@endparpenalty=-51
\newcount\@itempenalty \@itempenalty=-51
% \@secpenalty = -300 (ltsect.dtx:229-230). It was DECLARED and never assigned,
% so it held 0 — and a \penalty 0 before a heading is not a weaker version of
% the reference's, it is the absence of one: 0 is exactly "no preference", which
% is what the list already said by having no penalty node at all.
\newcount\@secpenalty \@secpenalty=-300
% \@clubpenalty is the SAVED \clubpenalty that \@afterheading restores on the
% second paragraph after a heading (ltsect.dtx:625, \clubpenalty \@clubpenalty).
% It was DECLARED and never assigned — the same shape as \@secpenalty above — so
% the restore would have set \clubpenalty to 0: not a weaker club penalty but
% the removal of one.
%
% ⭐ 150 is MEASURED, not recalled. Asked of tectonic on a document that prints
% all three at four points, the reference answers saved=150 from the preamble
% onwards, club=150 in the body, and club=10000 only AFTER the paragraph that
% follows a heading — which is \everypar firing, not \@afterheading itself.
% The faithful form mirrors whatever \clubpenalty holds, as the kernel does.
% (This hunk is #803's, verbatim: \@doendpe restores the same register after
% every list, and lands first.)
\newcount\@clubpenalty \@clubpenalty\clubpenalty
\newcount\@topnum
\newcount\c@secnumdepth \c@secnumdepth=3
\newcount\c@footnote
\newcount\day \day=1
\newcount\month \month=1
\newcount\year \year=2026
% ── plain-TeX \loop … \repeat ────────────────────────────────────────────────
% Packages build iteration with \loop〈body〉\repeat where \repeat is \let to \fi.
% The \let is essential beyond execution: it makes the conditional-skip that TeX
% performs over a FALSE \if branch treat \repeat as a closing \fi, so a body such
% as \loop\ifnum…\repeat inside a skipped branch stays balanced. Without \repeat
% defined, a skipped \ifnum…\repeat never closes and the skip overruns the
% matching \else/\fi, swallowing everything after it — the acl.sty 0-page bug.
\long\def\loop#1\repeat{\def\iterate{#1\relax\expandafter\iterate\fi}\iterate\let\iterate\relax}
\let\repeat\fi
% ── \if@ boolean flags (\newif comes from the kernel-helper layer) ───────────
% \@settopoint rounds a length down to a whole point, which the size option
% files apply to the lengths they compute. Without it a class silently drops
% those calls.
\def\@settopoint#1{\divide#1\p@\multiply#1\p@}
% \voidb@x is the kernel's permanently empty box: nothing is ever put in it, so
% \setbox<n>=\box\voidb@x is how a package empties a box register. Without it
% that idiom reads register 0 instead and steals whatever is in it.
\newbox\voidb@x
% \@labels holds a list's pending label box: \list/\trivlist \sbox it and the
% \everypar item hook \unhbox\@labels it at the start of the first line, which is
% how amsart's \deferred@thm@head emits a "Theorem 1.1." heading (see amsart.cls
% \dth@everypar). Without the box register the head is silently dropped.
\newbox\@labels
% NFSS's maths versions (\mathversion{bold} and friends) and the family switch.
% This engine has one face per family, so a version or family switch has nothing
% to select; the argument is consumed. \fontseries and \fontshape are real: they
% merge into \f@series/\f@shape as the kernel does (nfss.go).
\def\mathversion#1{}
\def\DeclareMathVersion#1{}
\def\SetMathAlphabet@#1#2#3#4#5#6{}
\def\fontfamily#1{\@gobbleone@nil}
\def\fontseries#1{\gotex@fontseries{#1}}
\def\fontshape#1{\gotex@fontshape{#1}}
\def\fontsize#1#2{\edef\f@size{#1}\def\gotex@pendingsize{\gotex@fontsizeat{#1}\gotex@notefontsize{#2}\gotex@setstrutbox\let\gotex@pendingsize\relax}}
\def\@gobbleone@nil{}
\def\usefont#1#2#3#4{}
% Line numbering (the lineno package, which several conference classes turn on
% and off around their front matter). This engine does not number lines, so the
% switches are accepted and do nothing.
\def\linenumbers{}
\def\nolinenumbers{}
\def\runninglinenumbers{}
% lineno's \modulolinenumbers takes an OPTIONAL [n], not a mandatory argument.
% Declared with #1 the stub grabbed the "[" as its argument and left "5]" in the
% input, which was then TYPESET — in the preamble, where it opened a page of its
% own: one paper's title moved to page 2 and its first page carried the two
% characters "5]".
\def\modulolinenumbers{\@ifnextbracket\@gobbleoptonly\gotex@maybegroup}
\def\setrunninglinenumbers{}
% \protected@write writes to an auxiliary file with fragile commands shielded.
% This engine keeps its cross-reference and table-of-contents information in
% memory rather than in .aux files, so the write itself has nothing to do — but
% a class calls it directly, and an undefined one stops the document.
\long\def\protected@write#1#2#3{}
\def\protected@edef#1#2{\edef#1{#2}}
\def\protected@xdef#1#2{\xdef#1{#2}}
% NFSS's font declarations. This engine has one face per family rather than
% NFSS's encoding/family/series/shape tables, so a declaration cannot install
% what it asks for — but a real paper's preamble is full of them, and an
% undefined one stops the document before its first line. They are accepted and
% their arguments consumed. A maths alphabet is worth more than that: the command
% it declares is defined, and a family that names a blackboard-bold font gets the
% blackboard alphabet the maths layer really has, so \mathbbm{N} still reads as
% the set of naturals.
\def\DeclareMathAlphabet#1#2#3#4#5{\gotex@declmathalpha#1{#3}}
\def\gotex@declmathalpha#1#2{%
  \def\gotex@fam{#2}%
  \def\gotex@bbm{bbm}\def\gotex@bbold{bbold}\def\gotex@dsrom{dsrom}%
  \ifx\gotex@fam\gotex@bbm \def#1##1{\mathbb{##1}}%
  \else\ifx\gotex@fam\gotex@bbold \def#1##1{\mathbb{##1}}%
  \else\ifx\gotex@fam\gotex@dsrom \def#1##1{\mathbb{##1}}%
  \else\def#1##1{##1}%
  \fi\fi\fi}
\def\SetMathAlphabet#1#2#3#4#5#6{}
\def\DeclareSymbolFont#1#2#3#4#5{}
\def\SetSymbolFont#1#2#3#4#5#6{}
\def\DeclareSymbolFontAlphabet#1#2{}
% \DeclareMathSymbol{<symbol>}{<type>}{<symbol font>}{<slot>} (ltfssdcl.dtx) makes
% a character or a command fetch its glyph from a math family, by \mathcode or by
% \mathchardef. There are no math families here — maths is handed to the maths
% layer as source and it chooses its own glyphs — so the declaration is accepted
% and its four arguments consumed. beamer runs 62 of them at \begin{document}
% (beamerbasefont.sty, one per digit and letter) and an undefined one does worse
% than stop the document: skipped, it spills its arguments onto the page as the
% text 0, numbers and "30.
\def\DeclareMathSymbol#1#2#3#4{}
% \@input reads a file if it is there and says so if it is not (latex.ltx):
%
%	\def\@input#1{\IfFileExists{#1}{\@@input\@filef@und}{\typeout{No file #1.}}}
%
% \InputIfFileExists is the engine's own (packages.go) and does both halves, so
% both kernel spellings go through it. A document reaches these through the .aux,
% .toc and .nav files it writes and reads back.
\def\@input#1{\InputIfFileExists{#1}{}{}}
\def\@input@#1{\InputIfFileExists{#1}{}{}}
% Kernel and plain-TeX macros a class calls without ever declaring them. Each is
% the definition its own source gives, reduced to what this engine has:
%
%	\def\offinterlineskip{\baselineskip-\@m\p@ \lineskip\z@ \lineskiplimit\maxdimen}
%	\let\reset@font\normalfont                                  (latex.ltx)
%	\let\color@begingroup\begingroup                            (color.sty)
%	\def\color@endgroup{\endgraf\endgroup}
%
% \@arrayparboxrestore restores the paragraph parameters inside an array cell;
% \@parboxrestore, which this engine already accepts and drops, is that plus a
% \\ it must NOT restore in a cell, where \\ ends the row.
\def\offinterlineskip{\baselineskip-\@m\p@ \lineskip\z@ \lineskiplimit\maxdimen}
\let\reset@font\normalfont
\let\endgraf\par
\let\@@par\par
\let\color@begingroup\begingroup
\def\color@endgroup{\endgraf\endgroup}
\def\@arrayparboxrestore{}
% \if@filesw is true in LaTeX and guards every \write; this engine writes its
% streams to memory (writestreams.go), which is what a .toc or .nav read back in
% the same run needs.
\newif\if@filesw \@fileswtrue
% \@checkend{env} is LaTeX's diagnostic that \end names the environment \begin
% opened (latex.ltx):
%
%	\def\@checkend#1{\def\reserved@a{#1}\ifx\reserved@a\@currenvir\else\@badend{#1}\fi}
%
% Its only outcome is an error message, and this engine recovers from a mismatched
% \end in its own way rather than stopping, so the name is read and dropped.
% beamer's fragile-frame collector calls it on every frame it collects
% (beamerbaseframe.sty).
\def\@checkend#1{}
\def\DeclareFontFamily#1#2#3{}
\def\DeclareFontShape#1#2#3#4#5#6{}
\def\DeclareFontEncoding#1#2#3{}
\def\DeclareFontSubstitution#1#2#3#4{}
% \DeclareTextFontCommand and the italic correction it carries, as LaTeX
% 2021-11-15 has them (ltfntcmd; the meanings tectonic prints). The text is set
% in a group between \check@icl and \check@icr; \check@icr runs \maybe@ic AFTER
% the group, so it sees the token that follows the closing brace and puts the
% last glyph's \/ in the outer list — unless that token is in \nocorrlist, or
% the font current at the check is slanted (\fontdimen1 > 0: the inner font for
% \check@icl, which runs after #2, the outer one for \check@icr). \fontdimen1 is
% the TFM's slant, 0.25pt for Latin Modern italic as in pdflatex, so \textit{f}
% inside italic text gets no correction (italcorr_pdflatex_test.go). XeTeX
% reports 0 there and corrects every \textit{…}. These used to be {#2##1}, with
% no correction at all.
%
% Departures: \DeclareRobustCommand is \protected\long\def here, and the math
% branch is {#2##1} where the kernel has \nfss@text (an \mbox at math sizes),
% which is what it was before. \protected is not optional: \protected@edef is a
% plain \edef in this engine, so only e-TeX's prefix keeps \textit{…} whole in a
% mark — sn-jnl.cls:486 puts one in every running head.
\def\nocorrlist{,.}
\let\nocorr\relax
\let\@@italiccorr\/
\def\hmode@bgroup{\leavevmode\bgroup}
\newif\ifmaybe@ic
\def\maybe@ic{\futurelet\@let@token\maybe@ic@}
\def\maybe@ic@{\ifdim\fontdimen\@ne\font>\z@\else\maybe@ictrue
  \expandafter\@tfor\expandafter\reserved@a\expandafter:\expandafter=\nocorrlist
  \do\t@st@ic\ifmaybe@ic\sw@slant\fi\fi}
\def\t@st@ic{\expandafter\let\expandafter\reserved@b\expandafter=\reserved@a\relax
  \ifx\reserved@b\@let@token\maybe@icfalse\@break@tfor\fi}
\def\sw@slant{\ifdim\lastskip=\z@\fix@penalty\else
  \skip@\lastskip\unskip\fix@penalty\hskip\skip@\fi}
\def\fix@penalty{\ifnum\lastpenalty=\z@\@@italiccorr\else
  \count@\lastpenalty\unpenalty\@@italiccorr\penalty\count@\fi}
\def\text@command#1{\edef\reserved@a{\unexpanded{#1}}%
  \ifx\reserved@a\@empty\let\check@icl\@empty\let\check@icr\@empty
  \else\ifx\reserved@a\space\let\check@icl\@empty\let\check@icr\@empty
  \else\check@nocorr@#1\nocorr\@nil\fi\fi}
\def\check@nocorr@#1#2\nocorr#3\@nil{\let\check@icl\maybe@ic
  \def\check@icr{\ifvmode\else\aftergroup\maybe@ic\fi}%
  \def\reserved@a{\nocorr}\def\reserved@b{#1}\def\reserved@c{#3}%
  \ifx\reserved@a\reserved@b
    \ifx\reserved@c\@empty\let\check@icl\@empty
    \else\let\check@icl\@empty\let\check@icr\@empty\fi
  \else\ifx\reserved@c\@empty\else\let\check@icr\@empty\fi\fi}
\def\DeclareTextFontCommand#1#2{\protected\long\def#1##1{\ifmmode{#2##1}\else
  \hmode@bgroup\text@command{##1}#2\check@icl##1\check@icr
  \expandafter\egroup\fi}}
\DeclareTextFontCommand{\textrm}{\rmfamily}
\DeclareTextFontCommand{\textsf}{\sffamily}
\DeclareTextFontCommand{\texttt}{\ttfamily}
\DeclareTextFontCommand{\textbf}{\bfseries}
\DeclareTextFontCommand{\textmd}{\mdseries}
\DeclareTextFontCommand{\textit}{\itshape}
\DeclareTextFontCommand{\textsl}{\slshape}
\DeclareTextFontCommand{\textsc}{\scshape}
\DeclareTextFontCommand{\textup}{\upshape}
\DeclareTextFontCommand{\textnormal}{\normalfont}
% \emph is \em's text command. In LaTeX \em is \itshape when \fontdimen1 is 0
% and \eminnershape (upright) otherwise; here it is always \itshape, so a nested
% \emph stays italic where pdflatex sets it upright.
\DeclareTextFontCommand{\emph}{\itshape}
% Which engine is this? A document asks before it chooses how to include a
% graphic, which font machinery to load, or which encoding package to use — and
% an unanswered question is a hard error, since \ifpdf…\else…\fi then has no
% conditional to match. This engine is an e-TeX-capable engine that writes PDF
% directly and reads UTF-8 source, so it answers the pdfTeX-shaped questions yes
% (that is the branch whose packages it emulates) and the XeTeX/LuaTeX ones no.
\newif\ifpdf\pdftrue
\newif\ifPDFTeX\PDFTeXtrue
\newif\ifpdftex\pdftextrue
\newif\ifetex\etextrue
\newif\ifeTeX\eTeXtrue
\newif\ifxetex
\newif\ifXeTeX
\newif\ifluatex
\newif\ifLuaTeX
\newif\ifvtex
\newif\ifVTeX
\newif\ifptex
\newif\ifuptex
\newif\ifptexng
\newif\ifalephtex
\newif\ifTUTeX
\newif\if@twocolumn
\newif\if@twoside
\newif\if@compatibility
\newif\if@noskipsec
\newif\if@mparswitch
% latex.ltx:15037 declares \if@reversemargin false, and \reversemarginpar /
% \normalmarginpar (latex.ltx:13155-13156) are the only things that set it.
% Undefined, it was the most-reported missing conditional in the corpus: 5
% papers, 222 occurrences, all of them fancyhdr.sty's
%
%	\def\fancy@Oolh{\if@reversemargin\hss\else\relax\fi}
%
% which loses its test and leaves a stray \else … \fi behind.
%
% ⚠ This changes no pixel, and the honest reason is worth writing down: the
% engine emulates fancyhdr itself (fancyhdr.go) and never runs that .sty's
% \@oddhead, so the macro whose test went missing is not on the drawing path at
% all. What this buys is 222 fewer bogus reports — a census of missing commands
% was being led here — and no unbalanced conditional left in the input. A
% witness with an over-wide running head is byte-identical before and after.
\newif\if@reversemargin
% And the two commands that set it, which are the only ones that do. Three
% corpus papers call \reversemarginpar, so this is not a guess at an API.
% latex.ltx also does \global\@mparbottom\z@ in each; this engine has no
% margin-par accumulator to reset, so that half has nothing to act on.
\def\reversemarginpar{\@reversemargintrue}
\def\normalmarginpar{\@reversemarginfalse}
\newif\if@nobreak
% GLOBAL, as latex.ltx has it: the \everypar that clears it runs inside whatever
% group opens the first paragraph after a heading (a theorem, a list).
\def\@nobreakfalse{\global\let\if@nobreak\iffalse}
\def\@nobreaktrue{\global\let\if@nobreak\iftrue}
\newif\if@minipage
% The switch is GLOBAL (latex.ltx:11838-11839): \everypar clears it from inside
% whatever group the first paragraph opens in.
\def\@minipagefalse{\global\let\if@minipage\iffalse}
\def\@minipagetrue{\global\let\if@minipage\iftrue}
\newif\if@titlepage
\newif\if@openbib
\newif\if@restonecol
\newif\if@afterindent
% list-machinery booleans (latex.ltx's \list/\trivlist/\item everypar hook): a
% class's real \trivlist/\@item toggles these, and if \@nmbrlistfalse etc. are
% undefined the list never closes cleanly and swallows the following input (seen
% with amsart's \maketitle author block, which runs \trivlist before the body).
\newif\if@nmbrlist
\newif\if@newlist
\newif\if@noparitem
\newif\if@noparlist
\newif\if@inlabel
% \if@endpe guards the paragraph-end-of-environment hook: \endtrivlist ends with
% \@endpefalse (amsart's \@endtheorem is \endtrivlist\@endpefalse). Undefined, the
% \@endpefalse token leaks into the page as text after every theorem/proof.
\newif\if@endpe
% \@doendpe: the paragraph straight after a list, quote or centre is NOT indented
% unless a blank line came between. It is the 2021-11-15 kernel's, the one the
% reference runs — read from tectonic itself with \meaning, not recalled:
%
%   \@endpetrue = \let\if@endpe\iftrue                       (LOCAL)
%   \@doendpe   = \@endpetrue \def\par{\@restorepar\clubpenalty\@clubpenalty
%                 \everypar{}\par\@endpefalse}
%                 \everypar{{\setbox\z@\lastbox}\everypar{}\@endpefalse}
%   \@restorepar = \def\par{\@par}     \@par = \let\par\@@par\par
%   \end{x}     = … \csname endx\endcsname \@checkend{x}
%                 \expandafter\endgroup\if@endpe\@doendpe\fi …
%
% ⛔ NOT the 2024/11 ltlists.dtx, whose \@endpetrue is GLOBAL and pushed out of
% an enclosing simple group by \aftergroup\propagate@doendpe. The reference has
% no \propagate@doendpe ("undefined"), and it shows: a list closed inside {…}
% leaves the next line INDENTED there, because the closing brace restores the
% \par and \everypar \@doendpe set. Porting the newer source would have moved
% that line where the reference does not.
%
% A blank line is \par, which runs \@restorepar and empties \everypar, so the
% paragraph after it is indented as usual; \noindent leaves nothing to remove.
% The \lastbox in braces is #848's, which takes the \parindent box back off the
% paragraph that has just begun.
\def\@par{\let\par\@@par\par}
\def\@restorepar{\def\par{\@par}}
\def\@doendpe{\@endpetrue
  \def\par{\@restorepar\clubpenalty\@clubpenalty\everypar{}\par\@endpefalse}%
  \everypar{{\setbox\z@\lastbox}\everypar{}\@endpefalse}}
% Set the flags a class expects to have a definite state.
\@compatibilityfalse
\@twocolumnfalse
\@twosidefalse
\@mparswitchfalse
\@nobreakfalse
\@minipagefalse
\@titlepagefalse
\@openbibfalse
\@restonecolfalse
\@noskipsecfalse
\@afterindentfalse
% ── NFSS font-switch aliases (no real series/shape machinery; map onto the
% engine's existing \rm/\bf/\it/\sl/\tt/\sf no-op switches). ───────────────────
% The family defaults are latex.ltx's, with lmodern's names. \normalfont is bound
% by aliasFontSwitches (it sets the family \familydefault names, which
% beamer.cls:252 makes \sfdefault), not here.
\def\rmdefault{lmr}
\def\sfdefault{lmss}
\def\ttdefault{lmtt}
\def\familydefault{\rmdefault}
\def\rmfamily{\rm}
\def\sffamily{\sf}
\def\ttfamily{\tt}
\def\bfseries{\bf}
\def\mdseries{}
\def\itshape{\it}
\def\slshape{\sl}
\def\scshape{}
\def\upshape{}
% Math alphabets: the class body may name them; define as identity text wrappers
% (harmless — user math is handled wholesale by the math layer).
\def\mathrm#1{#1}
\def\mathbf#1{#1}
\def\mathit#1{#1}
\def\mathsf#1{#1}
\def\mathtt#1{#1}
\def\mathcal#1{#1}
\def\mathnormal#1{#1}
% \mathfrak (eufrak) and \mathscr (mathrsfs/euscript) name Fraktur and script
% alphabets the maths layer has no font for; like \mathcal they pass their letter
% through as ordinary math text rather than tripping "undefined \mathfrak" and
% dropping the rest of the formula.
\def\mathfrak#1{#1}
\def\mathscr#1{#1}
% \mathds (dsfont) is double-struck — the same blackboard-bold role as \mathbb,
% which the math layer knows. dsfont.sty's \DeclareMathAlphabet machinery can't run
% here, so alias it: in math the retry path expands \mathds{X} -> \mathbb{X}.
\def\mathds#1{\mathbb{#1}}
% \pmb is amsbsy's "poor man's bold": it does not switch font at all, it typesets
% its argument THREE times, offset by a fraction of an ex, so the ink looks heavier
% (amsbsy.sty:40-57 — \setboxz@h{#3}, \kern-.5\ex@\copy\z@, \raise.4\ex@\copy\z@).
% It is the fallback the package offers when no bold math version exists. One does
% here: the maths layer renders \boldsymbol, which is amsbsy's own real bold
% (\mathversion{bold}, amsbsy.sty:28) — so the retry path expands \pmb{x} to the
% thing \pmb was imitating rather than dropping the formula. 348 of the 4172
% formulas the arXiv corpus drops are \pmb.
\def\pmb#1{\boldsymbol{#1}}
% \mathpalette#1#2 sets #2 four times over, once per style, and lets \mathchoice pick —
% latex.ltx:11179-11184, used VERBATIM:
%
%     \def\mathpalette#1#2{%
%       \mathchoice{#1\displaystyle{#2}}{#1\textstyle{#2}}
%                  {#1\scriptstyle{#2}}{#1\scriptscriptstyle{#2}}}
%
% 336 equations over 6 papers of a 999-paper census (#466), and every one of the six uses
% it the same way: to build a CUSTOM SYMBOL whose parts must be sized by hand, as
% \mathbin{\mathpalette\shuffle@{}} or \mathpalette\@cupdot{}.
%
% ⛔ It has to live HERE and not in go-tex/math, and the order is the reason. Those
% papers' \shuffle@ and \@cupdot are their own \newcommand*[2] macros, which this engine
% substitutes into the maths SOURCE STRING. Expanding \mathpalette inside the maths layer
% instead would leave the source reading \mathpalette\shuffle@{} while the layer asked
% for \shuffle@ — and the retry would then try to grab TWO arguments after \shuffle@ in a
% source that has one. Expanded here, the source becomes
% \mathchoice{\shuffle@\displaystyle{}}{…} and the same pass expands \shuffle@ with the
% arguments actually standing beside it.
%
% go-tex/math gained \mathchoice itself in v0.46.0; without that this definition would
% only trade one unknown command for another.
\def\mathpalette#1#2{%
  \mathchoice{#1\displaystyle{#2}}{#1\textstyle{#2}}%
             {#1\scriptstyle{#2}}{#1\scriptscriptstyle{#2}}}
% \symbol{N} is the character at code N (latex.ltx:10001,
% \DeclareRobustCommand\symbol[1]{\char#1\relax}; the \Ucharcat branch above it is for
% Unicode engines). The reference definition is used VERBATIM because go-tex/math
% already renders \char — which is worth knowing before writing a rewrite: \mathchar is
% unknown there, \char is not. 6 equations on one corpus paper, which writes
% \symbol{92} eleven times for a backslash.
\def\symbol#1{\char#1\relax}
% amsmath's \And is an ampersand set as a RELATION between two thick spaces
% (amsmath.sty:403, \def\And{\DOTSB\;\mathchar"3026 \;}): "3026 is class 3
% (relation), family 0, slot 0x26 = 38 = '&'. Expanding the real definition would only
% trade \And for an unknown \mathchar, and a bare & is the maths layer's COLUMN
% SEPARATOR, so the ampersand is written \& and the class stated with \mathrel.
% \DOTSB only marks a \dots boundary and carries no glyph. 10 equations on one corpus
% paper, which writes 1$\And$2.
\def\And{\;\mathrel{\&}\;}
% amsmath's stackable accents (\Tilde \Bar \Hat …) render as the ordinary accents
% the math layer knows; the retry path expands e.g. \Bar{x} -> \bar{x}.
\def\Tilde{\tilde}
\def\Bar{\bar}
\def\Hat{\hat}
\def\Check{\check}
\def\Acute{\acute}
\def\Grave{\grave}
\def\Dot{\dot}
\def\Ddot{\ddot}
\def\Breve{\breve}
\def\Vec{\vec}
% \sfrac{a}{b} (xfrac, slanted fraction) approximated as an inline a/b; the math
% layer has no slanted-fraction primitive but this keeps the equation rendering.
\def\sfrac#1#2{#1\!/#2}
% amsmath's \implies / \impliedby are long double arrows the math layer knows.
\def\implies{\Longrightarrow}
\def\impliedby{\Longleftarrow}
% \bm (bold math) is the same bold symbol as amsmath's \boldsymbol, which the math
% layer knows; the retry path expands \bm{x} -> \boldsymbol{x}.
\def\bm{\boldsymbol}
% \scaleto{obj}{height} (scalerel) rescales obj to a height the math layer has no
% notion of; render obj at its natural size (the scaling is cosmetic).
\def\scaleto#1#2{#1}
\def\@fontswitch#1#2{#2}
\def\@nomath#1{}
% \not@math@alphabet{switch}{mathversion} guards an NFSS font switch against use in
% math mode: it consumes the switch and its math form and, in math mode only,
% warns. It MUST grab both arguments even in text mode — the standard
% \DeclareRobustCommand*{\bfseries}{\not@math@alphabet\bfseries\mathbf …} redefines
% \bfseries with a reference to itself as the first argument; undefined,
% \not@math@alphabet is skipped and that \bfseries re-executes, recursing forever
% and swallowing the document (incl_settings.tex's \bfseries redefinition does
% exactly this).
\def\not@math@alphabet#1#2{\relax\ifmmode\@nomath#1\fi}
% \DeclareOldFontCommand\rm{\normalfont\rmfamily}{\mathrm}: real LaTeX binds the
% one-token font command to a text and a math form. In this engine \rm/\bf/\it/…
% are ALREADY the font switches, and \normalfont/\rmfamily are defined above as
% aliases back to them, so honouring the class's redefinition would make
% \rm → \normalfont\rmfamily → \rm loop. It is therefore a no-op: the engine's
% own \rm/\bf/… (and the \mathrm/… math wrappers above) are kept.
\def\DeclareOldFontCommand#1#2#3{}
% ── no-op / best-effort declaration commands ────────────────────────────────
% \DeclareRobustCommand / \CheckCommand behave like \newcommand (a Go primitive);
% \@star@or@long (kernel-helper layer) consumes an optional leading '*'.
\def\DeclareRobustCommand{\@star@or@long\declare@robustcommand}
% latex.ltx:1324-1352, line for line apart from the \@latex@info and the
% \@rc@ifdefinable that this engine's \newcommand has no use for: \cs becomes
% \protect\cs<space> and the body lives in the control sequence "cs<space>". A
% \protect that is \@typeset@protect (typesetting) vanishes and \cs<space> runs; a
% \protect that is \string or \@unexpandable@protect (a title, a mark, a bookmark,
% \protected@edef) keeps \cs whole. \x@protect is added only when \string\cs equals
% its own \meaning, that is for a control symbol such as \\ .
\def\declare@robustcommand#1{%
   \edef\reserved@a{\string#1}%
   \def\reserved@b{#1}%
   \edef\reserved@b{\expandafter\strip@prefix\meaning\reserved@b}%
   \edef#1{%
      \ifx\reserved@a\reserved@b
         \noexpand\x@protect
         \noexpand#1%
      \fi
      \noexpand\protect
      \expandafter\noexpand\csname
         \expandafter\@gobble\string#1 \endcsname
   }%
   \expandafter\newcommand\csname
      \expandafter\@gobble\string#1 \endcsname
}
\def\x@protect#1{%
   \ifx\protect\@typeset@protect\else
      \@x@protect#1%
   \fi
}
\def\@x@protect#1\fi#2#3{%
   \fi\protect#1%
}
\def\CheckCommand{\@star@or@long\newcommand}
% \MakeRobust\cs (latex.ltx 2020 and later): what \DeclareRobustCommand does to a
% command that is already defined, without redefining it. The old meaning moves to
% \cs<space> and \cs becomes \protect\cs<space>. A command that already has a
% \cs<space> is robust and is left alone. latex.ltx:1434-1462: an undefined \cs is
% an error ("Command \cs undefined. There is nothing here to make robust") and
% stays undefined, and the change is global (\global\let, \xdef), also in a group.
% \escapechar is the backslash meanwhile and is then restored (latex.ltx:1435-1436,
% :1460): \@gobble\string#1 takes the name only if \string writes one character
% before it.
\def\MakeRobust#1{%
   \count@=\escapechar
   \escapechar=92\relax
   \@ifundefined{\expandafter\@gobble\string#1}{%
      \@latex@error{Command ` + "`" + `\string#1' undefined.\MessageBreak
         There is nothing here to make robust}\@eha
   }{%
      \@ifundefined{\expandafter\@gobble\string#1\space}{%
         \edef\reserved@a{\string#1}%
         \def\reserved@b{#1}%
         \edef\reserved@b{\expandafter\strip@prefix\meaning\reserved@b}%
         \global\expandafter\let\csname\expandafter\@gobble\string#1 \endcsname#1%
         \xdef#1{%
            \ifx\reserved@a\reserved@b
               \noexpand\x@protect
               \noexpand#1%
            \fi
            \noexpand\protect
            \expandafter\noexpand\csname
               \expandafter\@gobble\string#1 \endcsname
         }%
      }{\@latex@info{Command ` + "`" + `\string#1' is already robust}}%
   }%
   \escapechar=\count@
}
% \NeedsTeXFormat{fmt}[date] / \ProvidesFile/\ProvidesClass/\ProvidesPackage
% {name}[date]: eat the required group then, only when a '[' actually follows,
% the optional [date]. \@gobbleoptonly (\def\@gobbleoptonly[#1]{}) comes from the
% mini-LaTeX layer; \@ifnextbracket leaves the '[' in place for it to consume,
% and takes \relax (eating nothing more) when no bracket follows — so trailing
% text after \NeedsTeXFormat{LaTeX2e} is NOT swallowed.
\def\NeedsTeXFormat#1{\@ifnextbracket\@gobbleoptonly\relax}
% \gotexeatdate eats an optional [<date>] if one follows. The package loader runs
% it after every class/package file (see loadTeXFile).
\def\gotexeatdate{\@ifnextbracket\@gobbleoptonly\relax}
\def\ProvidesFile#1{\@ifnextbracket\@gobbleoptonly\relax}
\def\ProvidesClass#1{\@ifnextbracket\@gobbleoptonly\relax}
\def\ProvidesPackage#1{\@ifnextbracket\@gobbleoptonly\relax}
% ── counter-format / case helpers (\@Roman/\@alph/\@Alph already defined) ────
\def\@arabic#1{\number#1}
\def\@roman#1{\romannumeral#1}
% \MakeUppercase/\MakeLowercase expand their argument first, then case-shift it:
% \uppercase only acts on explicit character tokens, so a control sequence such as
% \contentsname or amsart's \shorttitle must be expanded to its letters before it
% can be shifted. Skipping this both left cs arguments un-shifted and, via amsart's
% \altucnm idiom (\MakeTextUppercase{\toks@{#1}}\edef#1{\the\toks@}), made
% \shorttitle self-referential — an infinite loop when the running head expanded it.
% \protected, as latex.ltx declares them (\DeclareRobustCommand): \uppercase is
% not expandable, so an unprotected \MakeUppercase inside an \edef/\xdef breaks
% the expansion. \ps@headings puts one in a mark — \markright{\MakeUppercase{…}} —
% and \markright stores it with \protected@xdef, which is exactly that case.
% Maths and the keys of \label, \ref and \cite keep their case (textcase.go).
% A robust citation command (natbib's \cite, \citep, \citet) must not run inside
% the expansion, or the rest of the argument is lost: its \cs<space> is \relax
% for the length of the \xdef, so the call stays whole. Not \protected@edef,
% which would keep EVERY robust command whole and so leave the text of a
% \DeclareRobustCommand macro unshifted, where latex.ltx expands it.
\def\gotex@keepkey#1{\expandafter\let\csname#1 \endcsname\relax}
\def\gotex@caseexpand#1{\begingroup
  \gotex@keepkey{cite}\gotex@keepkey{citep}\gotex@keepkey{citet}%
  \gotex@keepkey{citealp}\gotex@keepkey{citealt}\gotex@keepkey{citenum}%
  \gotex@keepkey{citeauthor}\gotex@keepkey{citefullauthor}%
  \gotex@keepkey{citeyear}\gotex@keepkey{citeyearpar}%
  \gotex@keepkey{Citet}\gotex@keepkey{Citep}\gotex@keepkey{Citealt}%
  \gotex@keepkey{Citealp}\gotex@keepkey{Citeauthor}%
  \gotex@keepkey{ref}\gotex@keepkey{eqref}\gotex@keepkey{pageref}%
  \gotex@keepkey{autoref}\gotex@keepkey{cref}\gotex@keepkey{Cref}%
  \gotex@keepkey{nameref}\gotex@keepkey{vref}%
  \xdef\gotex@casetext{#1}\endgroup}
\protected\def\MakeUppercase#1{\gotex@caseexpand{#1}\gotex@textuppercase\expandafter{\gotex@casetext}}
\protected\def\MakeLowercase#1{\gotex@caseexpand{#1}\gotex@textlowercase\expandafter{\gotex@casetext}}
% ── running heads / marks ───────────────────────────────────────────────────
% \markboth{left}{right} and \markright{right} record the running marks, which a
% page style reads back as \leftmark / \rightmark (latex.ltx:13340-13362). They
% were accepted and dropped, so every head that shows one came out EMPTY: 23 of the
% 128 corpus papers with a reference draw a running head there and none here, and
% on one of them we drew the RULE under the head and nothing above it (#426).
%
% The arguments are expanded when the mark is set, as \unrestored@protected@xdef
% does in latex.ltx:13345, so \thesection inside a mark is the section at MARK
% time and not at use time.
%
% What this does NOT do: real LaTeX carries the pair through TeX's \mark /
% \firstmark / \botmark, so a head shows the mark that applies to THAT page. This
% keeps the current pair instead. A head set once — a title, a preprint banner,
% which is what the corpus papers use — is identical; a head tracking sections
% shows the section current at shipout rather than at the page's first line. The
% difference needs marks to travel with page breaking, which this page builder
% does not do yet.
% ⛔ THE PAIR LIVES IN \@themark, UNDER THE NAME THE KERNEL AND THE CLASSES USE.
% It was a private pair (\gotex@leftmark / \gotex@rightmark) that only OUR
% \markboth wrote, and that is why #426's own witness still came out with an
% empty head after the page style was fixed (#726). amsart.cls — one of the four
% classes this engine advertises running — brings its OWN \markboth
% (texmf/amsart.cls:335-340):
%
%	\def\markboth#1#2{\begingroup
%	  \@temptokena{{#1}{#2}}\xdef\@themark{\the\@temptokena}%
%	  \mark{\the\@temptokena}\endgroup …}
%
% It overrides ours, writes \@themark, and never touches a private pair. Reading
% a name no class knows makes every link in the chain work and the last one
% empty: \ps@headings does \let\@mkboth\markboth (:318), amsart calls
% \@mkboth{\@nx\shortauthors}{\@nx\shorttitle} (:622), the mark is set — and
% \rightmark read somewhere else. A private stand-in for a documented name is
% only ever right for the classes that do not have one.
%
% \@leftmark / \@rightmark are the kernel's own accessors, kept because class
% code uses them directly: "We can't get rid of them since they are sometimes
% used in applications" (ltpage.dtx:167-174).
\let\@leftmark\@firstoftwo
\let\@rightmark\@secondoftwo
\def\@themark{{}{}}
% ⛔ AND THE PAIR IS EMITTED AS A \mark, so it travels to the page it belongs to.
% \@themark alone is ONE live pair for the whole document, which is why a head
% that tracks sections showed the document's LAST section on every page (#727):
% our \ps@headings redefines \sectionmark as a \markright, and with one pair the
% last one wins everywhere. The kernel keeps the pair in \@themark too, and emits
% the \mark beside it (ltpage.dtx:239-244, 265-267) — the pair is for the class to
% read back, the mark is for the page builder.
% Both are robust in latex.ltx: a heading title carrying \@mkboth, as the
% contents heading does, must not expand them when the title is case-changed.
\protected\def\markboth#1#2{\protected@xdef\@themark{{#1}{#2}}\mark{\@themark}}
% \markright keeps the LEFT mark and replaces only the right, which is why the
% kernel routes it through \@markright rather than assigning both
% (ltpage.dtx:356-357):
%
%	\def\@markright#1#2#3{\@temptokena {#1}%
%	  \unrestored@protected@xdef\@themark{{\the\@temptokena}{#3}}}
%
% #1#2 destructure the current pair and #3 is the new right, so the left survives
% a \markright — and \ps@headings's \sectionmark is a \markright, so without this
% every section would wipe the left half of the head.
\def\@markright#1#2#3{\@temptokena{#1}%
  \protected@xdef\@themark{{\the\@temptokena}{#3}}}
\protected\def\markright#1{\expandafter\@markright\@themark{#1}\mark{\@themark}}
% \@mkboth stays inert, as latex.ltx leaves it (\let\@mkboth\@gobbletwo at
% :13335): it is the hook a PAGE STYLE enables, article.cls's \ps@headings doing
% \let\@mkboth\markboth. A document whose style never asks for marks must not get
% them from its sectioning.
\long\def\@mkboth#1#2{}
% \leftmark / \rightmark destructure the pair, as the kernel does
% (ltpage.dtx:341-342):
%
%	\def\leftmark{\expandafter\@leftmark\botmark\@empty\@empty}
%	\def\rightmark{\expandafter\@rightmark\firstmark\@empty\@empty}
%
% ⛔ THEY READ \botmark AND \firstmark, the marks that apply to THAT page, and no
% longer the single live pair. The two \@empty are the kernel's guard for a page
% whose marks were never set: \@firstoftwo needs two arguments, and an empty
% \botmark would otherwise eat the text after it.
%
% Consequence worth stating because it reads like a regression and is not: at
% DOCUMENT time, before any page has been shipped, \leftmark and \rightmark are
% empty here — as they are in a real LaTeX, for the same reason. The values belong
% to a page, and outside a page there is none. latex.ltx carries a note about this
% exact awkwardness, kept since 1993: "Stopgap solution to make \leftmark and
% \rightmark work without initializing mark until the problem is solved"
% (ltpage.dtx:318-323), with a \task on it that is still open upstream.
\def\leftmark{\expandafter\@leftmark\botmark\@empty\@empty}
\def\rightmark{\expandafter\@rightmark\firstmark\@empty\@empty}
% ── contents recording ───────────────────────────────────────────────────────
% The engine owns its own contents table (toc.go) and the \@startsection bridge
% above records every sectioning level through \@tocentry. \chapter and \part are
% the exception: they are NOT \@startsection-based in any class — they call
% \addcontentsline themselves — so without this line a book's contents list comes
% out with no chapters in it at all. \@tocadd is the Go side; it records only
% {toc}{chapter} and {toc}{part}, and drops everything else, because every other
% kind already reaches the table by its own route and would be recorded twice.
\def\addcontentsline#1#2#3{\@tocadd{#1}{#2}{#3}}
% \numberline{N} is how a class hands the entry's NUMBER inside its title text.
% It expands to the number followed by a marker the recorder splits on, so the
% number lands in its own box instead of running into the title. The recorder
% cuts an \addcontentsline text at the first marker only; one that is typeset
% (\section{A\protect\numberline{3}B}, in the heading and in its entry) is the
% space LaTeX's number box, \hb@xt@\@tempdima (latex.ltx:12916), leaves after a
% short number.
\def\numberline#1{#1\gotex@numberlineend}
\protected\def\gotex@numberlineend{\quad}
% \addtocontents{ext}{text} puts \@writefile{ext}{text} in the .aux, written as
% \protected@write writes it (latex.ltx:12889-12892, :6749-6758). The engine's own
% contents, figure and table lists do not come from there, and both readings of the
% .aux leave such a line alone unless a package opened \tf@ext (kernelhelpers.go):
% the one that does is beamer, whose \section, \subsection and frames record the
% navigation through \addtocontents{nav} (beamerbasesection.sty:202, :277;
% beamerbaseframe.sty:604-608). It used to write nothing, so no talk's navigation
% bar had a section in it (go-tex/engine#926). \protected@write itself stays a
% no-op above: its other callers have not been measured with a real one.
\long\def\addtocontents#1#2{\begingroup\let\thepage\relax
  \let\label\@gobble\let\index\@gobble\let\glossary\@gobble
  \let\protect\@unexpandable@protect
  \edef\reserved@a{\write\@auxout{\string\@writefile{#1}{#2}}}\reserved@a
  \endgroup\if@nobreak\ifvmode\nobreak\fi\fi}
% \addvspace was a plain \vskip, so two in a row ADDED where LaTeX takes the LARGER.
% latex.ltx:6527-6539 with \@xaddvskip at :6513-6526; the body is in Go (addvspace.go)
% because the rule needs the skip already on the list, which TeX reaches through
% \lastskip and a pair of cancelling \vskip's.
\def\addvspace#1{\ifvmode\if@minipage\else\gotex@addvspace#1\relax\fi\fi}
% \addpenalty was an empty no-op, so a heading contributed NO PENALTY at all:
% \@startsection is \addpenalty\@secpenalty\addvspace\@tempskipa
% (ltsect.dtx:331) with \@secpenalty = -300 (:229-230), and nothing of it reached
% the page. Measured with \showlists on Avant.\section{Titre}Texte., the
% reference opens with \penalty -300 and we opened with the beforeskip glue
% (go-tex/engine#691).
%
% ltspace.dtx:992-1051. The branches are ported here; the body of the last one,
% which moves the penalty in front of the skip already on the list, is in Go
% (addvspace.go): it reads \prevdepth, which the engine cannot read as an internal
% dimension (go-tex/engine#1104) -- the macro form executed it as an assignment,
% and the next line was then set as if the one before it had no depth.
%
%	\protected\def\addpenalty#1{%
%	  \ifhmode \ifinner \@LRmoderr \else \par \fi \fi
%	  \if@minipage\else \if@nobreak\else
%	    \ifdim\lastskip=\z@ \penalty#1\relax
%	    \else \@tempskipb\lastskip
%	      \begingroup \@tempskipa\@tempskipb
%	        \advance \@tempskipb
%	          \ifdim\prevdepth>\maxdepth\maxdepth\else
%	             \ifdim \prevdepth = -\@m\p@ \z@ \else \prevdepth \fi\fi
%	        \vskip -\@tempskipb \penalty#1%
%	        \ifdim\@tempskipa=\@tempskipb\else
%	          \advance\@tempskipb -\@tempskipa \vskip \@tempskipb \fi
%	        \vskip \@tempskipa
%	      \endgroup \fi\fi\fi}
%
% ⭐ THE SECOND BRANCH IS NOT THE ONE A \section TAKES, and knowing that is what
% made this worth porting now: \addpenalty runs BEFORE \addvspace, so the list
% carries no skip yet, \lastskip is 0, and the plain \penalty#1\relax is what
% the reference's own list shows. The glue-reinsertion branch is for a penalty
% added AFTER a skip (two headings in a row, \addvspace then \addpenalty), where
% TeX must place the penalty before the glue without the \prevdepth correction
% leaking into the skip the list keeps.
%
% ⚠ One deliberate difference, stated rather than hidden: \@LRmoderr does not
% exist here, so restricted horizontal mode gets the same \par as outer
% horizontal mode instead of an error. That makes this more permissive than the
% reference, never less.
\def\addpenalty#1{%
  \ifhmode\ifinner\else\par\fi\fi
  \if@minipage\else
    \if@nobreak\else
      \ifdim\lastskip=\z@
        \penalty#1\relax
      \else
        \gotex@addpenalty#1\relax
      \fi
    \fi
  \fi}
\def\nobreakspace{\space}
% ── diagnostics not already routed by the kernel-helper layer ────────────────
\def\@font@warning#1{\message{Font Warning: #1}}
% \begin{frontmatter} … \end{frontmatter} — elsarticle.cls:1279, verbatim:
%
%	\newenvironment{frontmatter}{}{\maketitle}
% \begin{appendices} … \end{appendices} — the appendix package's environment form of
% \appendix (appendix.sty:204-237). Its body is mostly the [toc]/[page]/[title] options'
% machinery; what it does unconditionally is \@resets@pp — zero the section counters and
% letter them, which is exactly \appendix — and it ends with \@ppsaveapp\@pprestoresec,
% RESTORING the section numbering afterwards, which a bare \appendix does not.
%
% Undefined, \begin{appendices} resolved to \relax through \csname: the appendices were
% numbered as ordinary sections, so "Appendix A" came out as a section number and every
% \ref to it with it. Four corpus papers.
%
% The save/restore is the part worth copying: a paper with anything after
% \end{appendices} would otherwise keep lettering it.
% The restore is GLOBAL, and that is not a detail: \appendix redefines \thesection with
% \gdef, so a \let saved and restored locally does not survive it. Checked against
% tectonic, which letters the section after \end{appendices} exactly as we did with the
% local form — the reference agreed with the bug, which is how the mechanism got named.
% threeparttable's \begin{threeparttable}[<pos>] … and \begin{tablenotes}[<opts>] …
% (threeparttable.sty:107-120, :258-262). The real package MEASURES the tabular and boxes
% the caption, the table and the notes as one unit at the table's width; this engine cannot
% reshape that, and it does not need to — measured on a witness, the content and the note
% labels already come out in the right order and at the right size (\TPTnoteSettings only
% sets list margins, not a font size).
%
% The ONE defect was the optional argument: undefined, \begin{threeparttable}[b] resolved to
% \relax through \csname and typeset "[b]" on the page, ahead of the caption. Three corpus
% papers each, and that is all this repairs.
%
% \@captype is set as the real one does, so a \caption inside a threeparttable that is NOT
% inside a table environment still numbers as a table.
\newenvironment{threeparttable}[1][t]{%
  \@ifundefined{@captype}{\def\@captype{table}}{}}{}
\newenvironment{tablenotes}[1][]{\par}{\par}
\newenvironment{appendices}{%
  \global\let\gotex@presection\thesection
  \global\let\gotex@presubsection\thesubsection
  \xdef\gotex@presectionno{\the\c@section}%
  \appendix}{%
  \global\let\thesection\gotex@presection
  \global\let\thesubsection\gotex@presubsection
  \global\c@section=\gotex@presectionno\relax
  \gotex@sectionreftypes}
% \appendixname is what the package's [title] option puts before the letter, and a
% document may \renewcommand it; latex.ltx sets it for the standard classes and the
% emulation had no value at all, so "\appendixname~\thesection" typeset as a bare tilde.
\providecommand\appendixname{Appendix}
% \begin{keyword} … \end{keyword} — elsarticle.cls:711-724. The real one collects the
% keywords into \keybox and the title block unboxes it after the abstract
% (elsarticle.cls:783, :823) with an italic "Keywords:" label. Undefined, the body was
% typeset where it stood — the words were on the page, in roughly the right place, with NO
% LABEL, and \sep leaked between them because the class defines it inside this environment
% (\def\sep{\unskip, }). Eight corpus papers.
%
% Emitted in place rather than boxed: the engine has no \keybox for the title block to
% unbox, and in place is where frontmatter already puts it.
\newenvironment{keyword}{%
  \par\smallskip\def\sep{\unskip, }%
  \def\MSC{\par\leavevmode\textit{MSC:\space}}%
  \def\PACS{\par\leavevmode\textit{PACS:\space}}%
  \def\JEL{\par\leavevmode\textit{JEL:\space}}%
  \textit{\keywordname:\space}\ignorespaces}{\par\smallskip}
\providecommand\keywordname{Keywords}
% \begin{acks} … \end{acks} — acmart.cls:3144-3150, a \specialcomment whose begin emits
% the heading:
%
%	\specialcomment{acks}{\begingroup\section*{\acksname}
%	  \phantomsection\addcontentsline{toc}{section}{\acksname}}{\endgroup}
%
% Undefined, the acknowledgements were typeset with no HEADING at all. Six corpus papers.
% The TOC line is left out: the engine writes no .toc for a later run.
\newenvironment{acks}{\begingroup\section*{\acksname}}{\endgroup}
\providecommand\acksname{Acknowledgments}
%
% Nothing at the start, \maketitle at the end. Undefined, \begin{frontmatter} resolved
% to \relax (\csname), the body was typeset as ordinary text, and \maketitle was NEVER
% CALLED — so the title and the author block simply did not appear. Seven corpus papers
% write their whole front matter that way: five elsarticle, one frontiersSCNS, one
% achemso, and only one of the eight bundles its class.
%
% Declared in the kernel rather than behind a class test because the shape is shared and
% a class that defines it overrides this. \maketitle disarms itself
% (\global\let\maketitle\relax, article.cls:192), so a class that also fires it at
% \begin{document} does not produce the block twice.
\newenvironment{frontmatter}{}{\maketitle}
% ── misc structural no-ops ──────────────────────────────────────────────────
\def\null{\hbox{}}
% Package config / style commands the engine has no formatter for: gobble their
% arguments so a preamble that configures mathtools / listings / keyval neither
% strict-fails nor, lenient, typesets the option list as body text.
\def\mathtoolsset#1{}
\def\setkeys#1#2{}
\def\DeclareGraphicsExtensions#1{}
\def\sisetup#1{}
\def\setuptodonotes#1{}
\def\selectlanguage#1{}
% \tikzstyle{name}=[key=val,…] is the deprecated TikZ style form; the engine draws
% no TikZ, so the name and the =[…] value are gobbled. NOT with a delimited #1=[#2]:
% real documents write "\tikzstyle{thmbox} = [" with spaces around the =, and a
% delimited parameter matches the characters exactly — it then scans for a literal
% "=[" that never comes and swallows the rest of the file. One arXiv paper lost all
% 18 of its pages that way. \@ifnextchar skips spaces, so this reads the = and the
% bracket group however they are spaced, and does nothing when either is absent.
\def\tikzstyle#1{\gotex@tikzstyle@next}
\def\gotex@tikzstyle@next{\@ifnextchar={\gotex@tikzstyle@eq}{\@ifnextchar[\gotex@tikzstyle@val\relax}}
\def\gotex@tikzstyle@eq={\gotex@tikzstyle@next}
\def\gotex@tikzstyle@val[#1]{}
% \addbibresource[opts]{file.bib} registers a biblatex database; nothing here reads
% it, so gobble the file (and any optional argument).
\def\addbibresource{\@ifnextchar[\@gobbleaddbibres\@gobble}
\def\@gobbleaddbibres[#1]#2{}
% \sc is the deprecated small-caps font declaration; with no small-caps face, keep
% it a no-op like \bf/\it so the following text survives at the normal shape.
\def\sc{}
% \enlargethispage[*]{<len>} adjusts the current page height; the page builder has
% no such knob, so gobble the length (star form too).
\def\enlargethispage{\@ifstar\@gobble\@gobble}
% \IEEEPARstart{T}{his} is IEEEtran's drop cap; with no drop-cap renderer, keep
% the text — the initial and the rest — so the first sentence survives.
\def\IEEEPARstart#1#2{#1#2}
% titlesec: there is no titlesec.sty on the support tree, so \titleformat and
% \titlespacing are the engine's own, and they RECORD what the class's heading
% machinery reads (\@tsstyle, \@tsbefore, \@tsafter, \@tslabel, \@tstitle in
% classprims.go: each yields the class's own argument when nothing is recorded).
% Recorded per heading name: the format (macro @tsfmt@<name>), label+separator
% (@tslab@), the code before the title (@tsbc@), the shape (@tsshape@) and the
% vertical spacing (@tsbef@, @tsaft@). NOT done: the left margin of \titlespacing
% and the right optional, the after-code, and the display/hang/runin shapes beyond
% a run-in heading's sign of its after-space; \chapter and \part are not
% \@startsection-based so they are recorded but never read.
% \titleformat*{cmd}{fmt}; \titleformat{cmd}[shape]{fmt}{label}{sep}{before}[after].
\def\@tsname#1{\edef\@tsn{\expandafter\@gobble\string#1}}
\def\titleformat{\@ifstar\@tsecfmtS\@tsecfmtM}
\def\@tsecfmtS#1#2{\@tsname{#1}\global\expandafter\def\csname @tsfmt@\@tsn\endcsname{#2}}
\def\@tsecfmtM#1{\@ifnextchar[{\@tsecfmtMo{#1}}{\@tsecfmtMn{#1}}}
\def\@tsecfmtMo#1[#2]#3#4#5#6{\@tsstore{#1}{#2}{#3}{#4}{#5}{#6}\@ifnextchar[\@tsecgobopt\relax}
\def\@tsecfmtMn#1#2#3#4#5{\@tsstore{#1}{}{#2}{#3}{#4}{#5}\@ifnextchar[\@tsecgobopt\relax}
\def\@tsstore#1#2#3#4#5#6{\@tsname{#1}%
  \global\expandafter\def\csname @tsshape@\@tsn\endcsname{#2}%
  \global\expandafter\def\csname @tsfmt@\@tsn\endcsname{#3}%
  \global\expandafter\def\csname @tslab@\@tsn\endcsname{#4\hskip#5\relax}%
  \@ifpackagewith{titlesec}{explicit}%
    {\expandafter\@tsbcexplicit\csname @tsbc@\@tsn\endcsname{#6}}%
    {\global\expandafter\def\csname @tsbc@\@tsn\endcsname{#6}}}
% titlesec's explicit option (titlesec.sty:1209, 297-301): the before-code takes
% the title as #1 (titlesec.sty:736), so it is a one-argument macro, not code the
% title follows. \@tstitle already calls the recorded macro with the title.
\def\@tsbcexplicit#1#2{\global\def#1##1{#2}}
\def\@tsecgobopt[#1]{}
\def\@tsrunin{runin}
% \titlespacing[*]{cmd}{left}{before}{after}[right]. The star drops the indent of
% the paragraph after the heading, which \@startsection spells as a NEGATIVE
% before-space.
\def\titlespacing{\@ifstar\@tsecspaceS\@tsecspaceN}
\def\@tsecspaceN#1#2#3#4{\@tsname{#1}\global\expandafter\def\csname @tsbef@\@tsn\endcsname{#3}\global\expandafter\def\csname @tsaft@\@tsn\endcsname{#4}\@ifnextchar[\@tsecgobopt\relax}
\def\@tsecspaceS#1#2#3#4{\@tsname{#1}\global\expandafter\def\csname @tsbef@\@tsn\endcsname{-#3}\global\expandafter\def\csname @tsaft@\@tsn\endcsname{#4}\@ifnextchar[\@tsecgobopt\relax}
% LaTeX makes the three escaped characters that stand for nothing but themselves
% into \chardef tokens rather than macros: under a real LaTeX, \meaning\# is
% \char"23. The difference that matters is that a \chardef token is
% UNEXPANDABLE, so it survives \edef and can be \let to something else for the
% length of one expansion. pgf depends on exactly that — it builds an SVG
% fragment with \edef and rebinds \# to a raw catcode-11 # while the fragment is
% written out, which is how a shading's fill:url(#pgfsh7) gets its reference. As
% expandable macros these turned into \char 35\relax inside pgf's \edef and every
% gradient reference in the output was dead text.
\chardef\#=35
\chardef\%=37
\chardef\&=38
% \$ \_ \{ \} are robust under LaTeX: \{ and \} are \protected macros and \$ and
% \_ are robust commands, which come to the same thing here — none of the four
% expands inside an \edef. Measured against a real LaTeX, \meaning\{ is
% "\protected macro:->\ifmmode \lbrace \else \textbraceleft \fi". The engine has
% no \ifmmode-driven text/math split for them, so the body stays what it was and
% only the prefix is added: what changes is that writing one into a token list
% now stores the command rather than the characters it would produce.
\protected\def\${\char36\relax}
\protected\def\_{\char95\relax}
\protected\def\{{\char123\relax}
\protected\def\}{\char125\relax}
% ── text symbols (simple literal glyphs) ────────────────────────────────────
\def\textbullet{•}
\def\textendash{–}
\def\textemdash{—}
\def\textasteriskcentered{*}
\def\textperiodcentered{·}
% Symbols whose ASCII form has a special catcode are produced with \char so they
% survive in any context (\ ~ ^ _ { } are esc/active/sup/sub/begin/end):
\def\textbackslash{\char92\relax}
\def\textasciitilde{\char126\relax}
\def\textasciicircum{\char94\relax}
\def\textunderscore{\char95\relax}
\def\textbraceleft{\char123\relax}
\def\textbraceright{\char125\relax}
% Ordinary-catcode ASCII and Unicode glyphs:
\def\textbar{|}
\def\textless{<}
\def\textgreater{>}
\def\textquotesingle{'}
\def\textquotedbl{"}
\def\textquoteleft{‘}
\def\textquoteright{’}
\def\textquotedblleft{“}
\def\textquotedblright{”}
\def\textdagger{†}
\def\textdaggerdbl{‡}
\def\textsection{§}
\def\textparagraph{¶}
\def\textregistered{®}
\def\textcopyright{©}
\def\texttrademark{™}
\def\textdegree{°}
\def\textpm{±}
\def\textmu{µ}
\def\textbardbl{‖}
% ── picture mode (ltpictur) ─────────────────────────────────────────────────
% \put is here for what its ABSENCE costs, not for what it draws. Undefined, it
% leaves its own coordinates in the input, and "(-0.33\textwidth," then reads as
% the start of an ASSIGNMENT to \textwidth whose missing number TeX takes as zero:
% one figure in a real paper zeroed \hsize for its remaining 230 pages, which then
% set one word per line. These are ltpictur's own definitions; the drawing
% commands (\line, \circle, \oval…) are not here, the engine having no picture
% layer to draw them with.
%
% \@defaultunits is the trick that lets a coordinate be either a bare factor (in
% \unitlength) or a real dimension: the assignment stops as soon as it has a
% complete dimen, and \remove@to@nnil swallows whatever the scan left behind — so
% "0.5" takes \unitlength as its unit and "-0.33\textwidth" keeps its own.
\newdimen\unitlength \unitlength=1pt
\newdimen\@xdim
\newdimen\@ydim
% \@bsphack / \@esphack, verbatim from latex.ltx:6482-6502. They wrap a command
% that WRITES but typesets nothing — \label, \index, \glossary — so the space
% around the call survives as exactly one instead of two. Undefined, they were
% 111 skipped commands each over 4 of the 200 corpus papers, and
% "word \label{x} word" was 2.00pt wider than the reference (go-tex/engine#385).
%
% \ignorespaces fires only when there WAS a skip before the call, which is what
% makes the unspaced form "word\label{x} word" keep its one space.
\newskip\@savsk
\newcount\@savsf
\def\@bsphack{%
  \relax
  \ifhmode
    \@savsk\lastskip
    \@savsf\spacefactor
  \fi}
\def\@esphack{%
  \relax
  \ifhmode
    \spacefactor\@savsf
    \ifdim\@savsk>\z@
      \ifdim\lastskip=\z@
        \nobreak \hskip\z@skip
      \fi
      \ignorespaces
    \fi
  \else
    \ifvmode
      \if@nobreak\nobreak\else\if@noskipsec\nobreak\fi\fi
    \fi
  \fi}
% \label is a primitive here (doLabel), so it cannot wrap ITSELF in the pair the
% way latex.ltx does (\def\label#1{\@bsphack ... \@esphack}). Wrap it once, here,
% rather than reimplementing \@esphack's rule inside doLabel: the rule then has a
% single home. Same for \index, which latex.ltx guards identically.
\let\gotex@rawlabel\label
\def\label#1{\@bsphack\gotex@rawlabel{#1}\@esphack}
\def\@nnil{\@nil}
\def\remove@to@nnil#1\@nnil{}
\def\@defaultunits{\afterassignment\remove@to@nnil}
\def\@defaultunitsset#1#2#3{\@defaultunits#1\dimexpr#2#3\relax\relax\@nnil}
\long\def\put(#1,#2)#3{%
  \@defaultunitsset\@tempdimc{#2}\unitlength
  \raise\@tempdimc\hb@xt@\z@{%
    \@defaultunitsset\@tempdimc{#1}\unitlength
    \kern\@tempdimc #3\hss}%
  \ignorespaces}
\def\multiput(#1,#2)#3{%
  \@defaultunitsset\@xdim{#1}\unitlength
  \@defaultunitsset\@ydim{#2}\unitlength
  \@multiput(}
\long\def\@multiput(#1,#2)#3#4{%
  \raise\@ydim\hb@xt@\z@{\kern\@xdim #4\hss}%
  \ignorespaces}
% The environment itself, verbatim from ltpictur (latex.ltx:12298-12318): the
% body is an \hbox of the declared width whose height is set afterwards, so a
% picture occupies exactly the box its author declared and \put's raises and
% kerns land inside it. Without it \begin{picture} was an undefined environment
% and its (60,40) was read as text.
\newbox\@picbox
\newdimen\@picht
\long\def\picture#1{\pictur@#1}
\def\pictur@(#1){\@ifnextchar({\@picture(#1)}{\@picture(#1)(0,0)}}
\def\@picture(#1,#2)(#3,#4){%
  \@defaultunitsset\@picht{#2}\unitlength
  \@defaultunitsset\@tempdimc{#1}\unitlength
  \setbox\@picbox\hb@xt@\@tempdimc\bgroup
    \@defaultunitsset\@tempdimc{#3}\unitlength
    \hskip -\@tempdimc
    \@defaultunitsset\@tempdimc{#4}\unitlength
    \lower\@tempdimc\hbox\bgroup
      \ignorespaces}
\def\endpicture{%
  \egroup\hss\egroup
    \ht\@picbox\@picht\dp\@picbox\z@
    \mbox{\box\@picbox}}
% \makebox and \framebox have a PICTURE form, chosen by a following "(" rather
% than "[": \framebox(60,40){} is a box of that size in \unitlength, not a box of
% width "(60,40)". Both are engine primitives here, so the picture form is
% dispatched in front of them and falls back to the primitive otherwise. The
% bodies are ltpictur's own (latex.ltx:11673-11689, 11786-11789).
% latex.ltx declares both with \DeclareRobustCommand: they must survive a moving
% argument (\section, \caption, the .toc) unexpanded, or \@ifnextchar is
% expanded inside the \write and the heading is lost.
\let\gotex@origmakebox\makebox
\let\gotex@origframebox\framebox
\protected\def\makebox{\@ifnextchar(\@makepicbox\gotex@origmakebox}
\protected\def\framebox{\@ifnextchar(\@framepicbox\gotex@origframebox}
\def\@makepicbox(#1,#2){\leavevmode
  \@ifnextbracket{\@imakepicbox(#1,#2)}{\@imakepicbox(#1,#2)[]}}
\long\def\@imakepicbox(#1,#2)[#3]#4{%
  \@defaultunitsset\@tempdimc{#2}\unitlength
  \vbox to\@tempdimc
   {\let\mb@b\vss \let\mb@l\hss\let\mb@r\hss
    \let\mb@t\vss
    \@tfor\reserved@a :=#3\do{%
      \if s\reserved@a
        \let\mb@l\relax\let\mb@r\relax
      \else
        \expandafter\let\csname mb@\reserved@a\endcsname\relax
      \fi}%
    \mb@t
    \@defaultunitsset\@tempdimc{#1}\unitlength
    \hb@xt@\@tempdimc{\mb@l #4\mb@r}%
    \mb@b
    \kern\z@}}
\def\@framepicbox(#1,#2){%
  \@ifnextbracket{\@iframepicbox(#1,#2)}{\@iframepicbox(#1,#2)[]}}
\long\def\@iframepicbox(#1,#2)[#3]#4{%
  \frame{\@imakepicbox(#1,#2)[#3]{#4}}}
% \frame is \fbox with NO separation — a picture's frame sits ON the declared
% size, not 3pt around it (latex.ltx, ltboxes: "\fboxsep\z@\fbox"). \fboxsep is
% a register here but the engine's \fbox uses its own constant, so the tight form
% is its own primitive rather than an assignment that would not be read.
\def\frame#1{\leavevmode\gotex@tightframe{#1}}
% ── the drawing commands ────────────────────────────────────────────────────
% These used to be absent, and an absent \line is worse than a silent one: it
% leaves "(1,1)30" on the page as prose. They are drawn through the engine's
% graphics seam (picture.go); TeX's part is only to resolve \unitlength, which
% \@defaultunitsset already does for \put.
%
% \@wholewidth / \@halfwidth are LaTeX's own line thickness (ltpictur): 0.4pt
% under \thinlines, 0.8pt under \thicklines, and whatever \linethickness says.
\newdimen\@wholewidth \newdimen\@halfwidth
\def\linethickness#1{\@wholewidth#1\@halfwidth.5\@wholewidth}
\def\thinlines{\linethickness{0.4pt}}
\def\thicklines{\linethickness{0.8pt}}
\thinlines
\def\line(#1,#2)#3{%
  \@defaultunitsset\@tempdimc{#3}\unitlength
  \gotex@line #1 #2 \@tempdimc\@wholewidth\relax}
\def\vector(#1,#2)#3{%
  \@defaultunitsset\@tempdimc{#3}\unitlength
  \gotex@vector #1 #2 \@tempdimc\@wholewidth\relax}
% \circle takes the DIAMETER; the starred form fills.
\def\circle{\@ifstar\gotex@circleFILL\gotex@circleDRAW}
\def\gotex@circleDRAW#1{%
  \@defaultunitsset\@tempdimc{#1}\unitlength
  \gotex@circle\@tempdimc\@wholewidth 0\relax}
\def\gotex@circleFILL#1{%
  \@defaultunitsset\@tempdimc{#1}\unitlength
  \gotex@circle\@tempdimc\@wholewidth 1\relax}
% \oval(w,h)[part]: the optional part keeps one half or quarter.
% The [part] letters (t, b, l, r) are read by the engine rather than picked
% apart here: an empty [] — or no bracket at all — is the whole oval.
\def\oval(#1,#2){\@ifnextbracket{\gotex@ovalOPT(#1,#2)}{\gotex@ovalALL(#1,#2)}}
\def\gotex@ovalALL(#1,#2){\gotex@oval@{#1}{#2}{}}
\def\gotex@ovalOPT(#1,#2)[#3]{\gotex@oval@{#1}{#2}{#3}}
\def\gotex@oval@#1#2#3{%
  \@defaultunitsset\@xdim{#1}\unitlength
  \@defaultunitsset\@ydim{#2}\unitlength
  \gotex@oval\@xdim\@ydim\@wholewidth{#3}}
% \qbezier[N](x1,y1)(x2,y2)(x3,y3): a real curve needs no dot count, so [N] is
% read and dropped.
\def\qbezier{\@ifnextbracket\gotex@qbezierOPT\gotex@qbezierNO}
\def\gotex@qbezierOPT[#1]{\gotex@qbezierNO}
% Six coordinates need six scratch dimens, and LaTeX allocates only
% \@tempdima..c — hence six of our own rather than a \@tempdimd that does not
% exist (that name silently ended the picture).
\newdimen\gotex@bx@i \newdimen\gotex@by@i
\newdimen\gotex@bx@ii \newdimen\gotex@by@ii
\newdimen\gotex@bx@iii \newdimen\gotex@by@iii
\def\gotex@qbezierNO(#1,#2)(#3,#4)(#5,#6){%
  \@defaultunitsset\gotex@bx@i{#1}\unitlength
  \@defaultunitsset\gotex@by@i{#2}\unitlength
  \@defaultunitsset\gotex@bx@ii{#3}\unitlength
  \@defaultunitsset\gotex@by@ii{#4}\unitlength
  \@defaultunitsset\gotex@bx@iii{#5}\unitlength
  \@defaultunitsset\gotex@by@iii{#6}\unitlength
  \gotex@qbezier\gotex@bx@i\gotex@by@i\gotex@bx@ii\gotex@by@ii
    \gotex@bx@iii\gotex@by@iii\@wholewidth\relax}
\catcode64=11
`
