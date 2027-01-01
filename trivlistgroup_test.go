// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"regexp"
	"strings"
	"testing"
)

// latex.ltx's \trivlist opens no group: \begin{center} is grouped by \begin, and
// the DECLARATION \center or \flushleft by whatever group it is written in. That
// group's closer must end both, and restore everything, whichever closer it is.
func TestTrivlistDeclarationEndsWithTheEnclosingGroup(t *testing.T) {
	probe := `\par\noindent L\the\leftskip R\the\rightskip S\csname f@size\endcsname` +
		` I\the\parindent G\the\currentgrouplevel\par`
	found := regexp.MustCompile(`L[0-9.a-z]*?ptR.*?ptS[0-9.]+I[0-9.]+ptG[0-9]+`)
	tag := regexp.MustCompile(`<[^>]*>|\s`)
	read := func(t *testing.T, body string) string {
		t.Helper()
		src := "\\documentclass{article}\\begin{document}\n" + body + "\n\\end{document}\n"
		pages, err := CompileToSVGPages([]byte(src), Options{})
		if err != nil {
			t.Fatal(err)
		}
		var all []string
		for _, p := range pages {
			all = append(all, string(p))
		}
		s := tag.ReplaceAllString(strings.Join(all, ""), "")
		m := found.FindString(s)
		if m == "" {
			t.Fatalf("no probe in %s", s)
		}
		return m
	}
	want := read(t, probe)
	for _, body := range []string{
		`{\Large\flushleft Title\par}`,
		`{\Large\center Title\par}`,
		`{\flushright Title\par}`,
		`\begingroup\Large\flushleft Title\par\endgroup`,
		`\bgroup\Large\flushleft Title\par\egroup`,
		`\begin{quote}\Large\flushleft Title\end{quote}`,
		`\begin{figure}[h]\footnotesize\flushleft Small\end{figure}`,
		`\begin{minipage}{100pt}\Large\flushleft Title\end{minipage}`,
		`\setbox0=\hbox{\Large\flushleft Title}`,
		`\setbox0=\hbox{{\Large\flushleft Title}}`,
		`\setbox0=\vbox{\Large\flushleft Title}`,
		`\setbox0=\vbox{{\Large\flushleft Title\par}}`,
		`{\flushleft\flushright Two\par}`,
		`\begin{center}Env\end{center}`,
		`\begin{flushleft}\Large Env\end{flushleft}`,
		`\begin{itemize}\item\flushleft One\end{itemize}`,
		`{\begin{center}\flushleft Both\end{center}}`,
		`\halign{\vbox{\hsize3cm #}\cr \center One\cr}`,
		`\halign{\vbox{\hsize3cm #}\cr \center One\cr \center Two\cr \flushleft Three\cr}`,
		`\halign{\vbox{\hsize3cm #}&#\cr \center One&\begingroup\Large Two\cr}`,
		`\begin{quote}\halign{\vbox{\hsize3cm #}\cr \center One\cr}\end{quote}`,
	} {
		t.Run(body, func(t *testing.T) {
			if got := read(t, body+"\n"+probe); got != want {
				t.Errorf("after %s: %s, want %s", body, got, want)
			}
		})
	}
}

// The closers that stay: an environment's \endtrivlist ends its own trivlist
// and no other group, and one whose trivlist is already gone ends nothing.
func TestEndTrivlistClosesOnlyItsOwnTrivlist(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"a pair adds and removes no level", `\gotex@begintrivlist\gotex@endtrivlist\the\currentgrouplevel`, "1"},
		{"the type inside is unchanged", `\gotex@begintrivlist\the\currentgrouptype`, "14"},
		{"nothing to end", `\gotex@endtrivlist\the\currentgrouplevel`, "1"},
		{"not the enclosing group", `{\gotex@endtrivlist\the\currentgrouplevel}`, "2"},
		{"restores at its end", `\count1=1 \gotex@begintrivlist\count1=2 \gotex@endtrivlist\the\count1`, "1"},
		{"restored by the brace", `\count1=1 {\gotex@begintrivlist\count1=2 }\the\count1`, "1"},
		{"restored by endgroup", `\count1=1 \begingroup\gotex@begintrivlist\count1=2 \endgroup\the\count1`, "1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := New()
			e.SetFont(spMock{})
			e.catcode['@'] = catLetter
			e.Run(`\setbox0=\hbox{` + c.src + `}`)
			if got := boxChars(e.box[0]); got != c.want {
				t.Errorf("%s : got %q, want %q", c.src, got, c.want)
			}
		})
	}
}

// amsart's theorems open a \trivlist and no group, and its \@endtheorem is
// \endtrivlist. A \usepackage{amsthm} after it must not put in its place the
// closer of a theorem that opened a group: the document's own group would end.
func TestTheoremUnderAmsartAndAmsthmEndsNoGroupOfTheDocument(t *testing.T) {
	// Two digits for the catcode, 11 or 12: the page number follows it.
	probe := regexp.MustCompile(`G[0-9]C1[0-9]`)
	tag := regexp.MustCompile(`<[^>]*>|\s`)
	for _, class := range []string{"amsart", "article"} {
		t.Run(class, func(t *testing.T) {
			src := "\\documentclass{" + class + "}\\usepackage{amsthm}\\newtheorem{step}{Step}\n" +
				"\\begin{document}\n\\begin{step}First.\\end{step}\n" +
				"\\par G\\the\\currentgrouplevel C\\the\\catcode`\\@\\par\n\\end{document}\n"
			pages, err := CompileToSVGPages([]byte(src), Options{})
			if err != nil {
				t.Fatal(err)
			}
			var all []string
			for _, p := range pages {
				all = append(all, string(p))
			}
			if got := probe.FindString(tag.ReplaceAllString(strings.Join(all, ""), "")); got != "G1C12" {
				t.Errorf("after the theorem: %q, want G1C12", got)
			}
		})
	}
}

// amsart already holds amsthm's theorems, so loading the package again changes
// nothing on the page: the space after a theorem in particular stays, 17.9pt
// from baseline to baseline here as pdfTeX sets it.
func TestLoadingAmsthmUnderAmsartMovesNothing(t *testing.T) {
	set := func(t *testing.T, packages string) string {
		t.Helper()
		src := "\\documentclass{amsart}" + packages + "\\newtheorem{step}{Step}\n" +
			"\\begin{document}\nBefore.\n\\begin{step}First.\\end{step}\n\nAfter.\n\\end{document}\n"
		pages, err := CompileToSVGPages([]byte(src), Options{})
		if err != nil {
			t.Fatal(err)
		}
		var all []string
		for _, p := range pages {
			all = append(all, string(p))
		}
		return strings.Join(all, "")
	}
	if set(t, `\usepackage{amsthm}`) != set(t, "") {
		t.Error("the page differs once amsthm is loaded")
	}
}

// latex.ltx's \@endtheorem is \endtrivlist: it ends what \@begintheorem opened
// and no TeX group. The group \newtheorem's environment opens is ended by
// \end<env>. A theorem must leave the level and the document's definitions as
// they were, whoever writes its head and its closer.
func TestTheoremEndsNoGroupOfTheDocument(t *testing.T) {
	probe := regexp.MustCompile(`G[0-9]M[a-z]*?X`)
	tag := regexp.MustCompile(`<[^>]*>|\s`)
	for _, c := range []struct{ name, preamble, env string }{
		{"the kernel's theorem", `\newtheorem{st}{Step}`, "st"},
		{"a class's own theorem on \\@endtheorem", `\newenvironment{st}{\trivlist\item[S]}{\@endtheorem}`, "st"},
		{"a class's \\@begintheorem with a trivlist", `\def\@begintheorem#1#2[#3]{\trivlist\item[#1]}\newtheorem{st}{Step}`, "st"},
		{"a class's \\@endtheorem", `\def\@endtheorem{\endtrivlist}\newtheorem{st}{Step}`, "st"},
		{"the unnumbered form", `\def\@endtheorem{\endtrivlist}\newtheorem*{st}{Step}`, "st"},
	} {
		t.Run(c.name, func(t *testing.T) {
			src := "\\documentclass{article}\\makeatletter" + c.preamble + "\\makeatother\n" +
				"\\begin{document}\n\\def\\kept{kept}\n" +
				"\\begin{" + c.env + "}First.\\end{" + c.env + "}\n" +
				"\\begin{" + c.env + "}Second.\\end{" + c.env + "}\n" +
				"\\par G\\the\\currentgrouplevel M\\kept X\\par\n\\end{document}\n"
			pages, err := CompileToSVGPages([]byte(src), Options{})
			if err != nil {
				t.Fatal(err)
			}
			var all []string
			for _, p := range pages {
				all = append(all, string(p))
			}
			if got := probe.FindString(tag.ReplaceAllString(strings.Join(all, ""), "")); got != "G1MkeptX" {
				t.Errorf("after two theorems: %q, want G1MkeptX", got)
			}
		})
	}
}

// A closer that finds only trivlists open closes the innermost frame: there is
// no group to hand what it saved to.
func TestEndGroupOverTrivlistsAlone(t *testing.T) {
	e := New()
	e.beginGroupKind(trivlistGroup)
	e.endGroup()
	if len(e.groups) != 0 || len(e.afterGroup) != 0 {
		t.Errorf("frames left: %d, aftergroup lists: %d", len(e.groups), len(e.afterGroup))
	}
}

// \aftergroup inside a trivlist declaration belongs to the group around it.
func TestAfterGroupSurvivesATrivlist(t *testing.T) {
	e := New()
	e.SetFont(spMock{})
	e.catcode['@'] = catLetter
	e.Run(`\setbox0=\hbox{{\gotex@begintrivlist\aftergroup A}B}`)
	if got := boxChars(e.box[0]); got != "AB" {
		t.Errorf("got %q, want AB", got)
	}
}
