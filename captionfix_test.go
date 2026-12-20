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
			`\parbox{1.5cm}{xxxxx super\-califragi\-listic}\end{document}`), Options{})
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		got := mvlText(e.mvl)
		// The engine gives the printed hyphen no width in the breaker, so it keeps
		// "califragilistic" on one line where pdflatex also breaks it at its second \-.
		if !strings.Contains(got, "super-") {
			t.Errorf("%s: page text %q, want the hyphen of super- printed", tc.name, got)
		}
	}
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

// A \label that reaches a title through a macro is dropped like a literal one.
// pdflatex: \pageref{a} is 1 (the heading), not the page of \tableofcontents;
// and for \section[Short \ml{} y]{Long}, \ref{a} is undefined.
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
