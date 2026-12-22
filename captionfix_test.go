package engine

import (
	"strings"
	"testing"
)

// \- must print the hyphen where the paragraph breaks at it. pdflatex (TeX Live
// 2025), \parbox{1.5cm}{xxxxx super\-califragi\-listic} sets the lines
// "xxxxx", "super-", "califragi-", "listic"; with \hyphenchar\font=-1 the
// kernel (latex.ltx \-) still prints "-" through \defaulthyphenchar.
func TestDiscretionaryHyphenIsPrinted(t *testing.T) {
	for _, tc := range []struct{ name, body string }{
		{"default", ``},
		{"hyphenchar -1", `\hyphenchar\font=-1 `},
	} {
		e, err := compile([]byte(`\documentclass{article}\begin{document}`+tc.body+
			`\parbox{1.5cm}{\sloppy xxxxx super\-califragi\-listic}\end{document}`), Options{})
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		got := strings.Join(lineTexts(e.mvl), "|")
		if want := "xxxxx|super-|califragi-|listic"; got != want {
			t.Errorf("%s: lines %q, want %q", tc.name, got, want)
		}
	}
}

// lineTexts returns the characters of each innermost box that holds characters
// directly: the lines of a paragraph.
func lineTexts(nodes []node) []string {
	var out []string
	for _, n := range nodes {
		b, ok := n.(*boxNode)
		if !ok {
			continue
		}
		var s []rune
		for _, m := range b.list {
			if c, isChar := m.(charNode); isChar {
				s = append(s, c.ch)
			}
		}
		if len(s) > 0 {
			out = append(out, string(s))
			continue
		}
		out = append(out, lineTexts(b.list)...)
	}
	return out
}

// pdflatex: \section{Sec}\begin{figure}[h]\caption{Cap}\end{figure} text\label{a}
// then \nameref{a} gives "Sec": the caption's name does not outlive the float.
func TestCaptionNameDoesNotLeakOutOfFloat(t *testing.T) {
	e, err := compile([]byte(`\documentclass{article}\begin{document}\section{Sec}`+
		`\begin{figure}[h]\caption{Cap}\end{figure} text\label{a}\end{document}`), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(strings.Fields(e.refNames["a"]), " "); got != "Sec" {
		t.Errorf("\\nameref{a} = %q, want %q", got, "Sec")
	}
}

// \discretionary{\char45 x}{}{} has the pre-break list "-x" (tex.web §1117, the
// list is read whole): the x belongs to the break, it is not set in the unbroken
// text. pdflatex typesets "ab" for \discretionary{\char45 x}{}{}ab.
func TestDiscretionaryPreBreakRestStaysOut(t *testing.T) {
	e, err := compile([]byte(`\documentclass{article}\begin{document}`+
		`\noindent ab\discretionary{\char45 x}{}{}cd\end{document}`), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(lineTexts(e.mvl), "|"); got != "abcd" {
		t.Errorf("line %q, want %q", got, "abcd")
	}
}

// natbib's robust \cite in a caption reaches \listoffigures through the title
// expansion. Only the engine's own \gotex@ names are written \csname…\endcsname: a
// LaTeX @ name (\NAT@ctype, \z@) written that way turned the replayed
// \let\NAT@ctype\z@ into \let\csname… and printed "AT@ctypeNz@" (five characters
// more than before). The full cure is to keep robust commands from expanding in
// moving text; until then the text must not be longer than it was.
func TestListOfFiguresDoesNotWrapAtNames(t *testing.T) {
	e, err := compile([]byte(`\documentclass{article}\usepackage[sort&compress,numbers]{natbib}`+
		`\begin{document}\begin{figure}\caption{Cap \cite[Figure 6]{k} end}\end{figure}`+
		`\clearpage\listoffigures\end{document}`), Options{Lenient: true})
	if err != nil {
		t.Fatal(err)
	}
	if got := mvlText(e.mvl); strings.Contains(got, "AT@ctypeNz@") || !strings.Contains(got, "Cap") {
		t.Errorf("page text %q", got)
	}
}

// nameref.sty patches \@sect, \@ssect, \@part, \@spart, \@chapter and \@schapter
// to run \NR@gettitle, so every heading sets \@currentlabelname, numbered or not,
// starred or not (nameref.sty:150-211). A \label after one names THAT heading and
// never the previous one. pdflatex (TeX Live 2025) \nameref gives these strings.
func TestNamerefNamesEveryHeading(t *testing.T) {
	for _, tc := range []struct{ name, class, body, want string }{
		{"numbered", "article", `\section{Methods}\label{a}`, "Methods"},
		{"starred", "article", `\section{Methods}\section*{Acknowledgments}\label{a}`, "Acknowledgments"},
		{"unnumbered level", "article", `\subsection{Sub}\paragraph{Para}\label{a}`, "Para"},
		{"short title", "article", `\section[Short]{Long}\label{a}`, "Short"},
		{"book chapter", "book", `\section{Sec}\chapter{App}\label{a}`, "App"},
		{"starred chapter", "book", `\chapter{One}\chapter*{Preface}\label{a}`, "Preface"},
		{"part", "book", `\chapter{One}\part{Parts}\label{a}`, "Parts"},
		{"starred part", "book", `\chapter{One}\part*{Starred}\label{a}`, "Starred"},
		// The title carries \@mkboth under the headings page style; it is a mark,
		// not text (book.cls:595), so \nameref gives the bare name.
		{"contents", "book", `\tableofcontents\label{a}`, "Contents"},
		{"list of figures", "book", `\listoffigures\label{a}`, "List of Figures"},
		{"list of tables", "book", `\listoftables\label{a}`, "List of Tables"},
		{"contents article", "article", `\tableofcontents\label{a}`, "Contents"},
	} {
		e, err := compile([]byte(`\documentclass{`+tc.class+`}\begin{document}`+tc.body+`\end{document}`), Options{Lenient: true})
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if got := strings.Join(strings.Fields(e.refNames["a"]), " "); got != tc.want {
			t.Errorf("%s: \\nameref{a} = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// A \label that reaches a title through a macro is dropped like a literal one.
// pdflatex: \pageref{a} is 1 (the heading), not the page of \tableofcontents;
// and for \section[Short \ml{} y]{Long}, \ref{a} is undefined.
func TestLabelNotInBookmark(t *testing.T) {
	for _, body := range []string{
		`\newcommand\ml{\label{a}}\section{One \ml{} y}`,
		`\section{One \label{a} y}`,
		`\newcommand\ml{\label{a}}\section[One \ml{} y]{Long}`,
	} {
		e, err := compile([]byte(`\documentclass{article}\begin{document}`+body+`\end{document}`), Options{Lenient: true})
		if err != nil {
			t.Errorf("%s: %v", body, err)
			continue
		}
		if len(e.tocEntries) != 1 {
			t.Errorf("%s: %d entries, want 1", body, len(e.tocEntries))
			continue
		}
		if got := e.tocEntries[0].plainTitle; got != "One y" && got != "One  y" {
			t.Errorf("%s: bookmark title %q, want the title without the label", body, got)
		}
	}
}

func TestMacroLabelInTitleNotRerun(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"long title", `\newcommand\ml{\label{a}}\section{One \ml{} y}\clearpage\clearpage\tableofcontents\clearpage p\pageref{a}`, "p1"},
		{"short title", `\newcommand\ml{\label{a}}\section[Short \ml{} y]{Long}\section{Two}\ref{a}`, "??"},
		{"caption", `\newcommand\ml{\label{a}}\captionof{figure}{Cap \ml{} y}\clearpage\clearpage\listoffigures\clearpage p\pageref{a}`, "p1"},
	} {
		e, err := compile([]byte(`\documentclass{article}\begin{document}`+tc.body+`\end{document}`), Options{Lenient: true})
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if got := mvlText(e.mvl); !strings.HasSuffix(got, tc.want) {
			t.Errorf("%s: page text %q, want it to end with %q", tc.name, got, tc.want)
		}
	}
}
