package engine

import (
	"strings"
	"testing"
)

func citeNumberText(t *testing.T, src string) string {
	t.Helper()
	e, err := compile([]byte(`\documentclass{article}\makeatletter `+src+`\end{document}`), Options{})
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(pageText(e), " ", "")
}

// A class whose thebibliography is a \list without \usecounter, as
// openjournal.cls (its \usecounter{enumiv} is commented out). \item steps no
// counter there, so \label recorded whatever number was stepped last: every
// \cite printed the number of the last section. The numbers are those LaTeX
// prints for that class from the same bare \bibitem (natbib). A second
// bibliography counts on: natbib zeroes its counter only inside its own
// thebibliography, which the class has redefined.
func TestCiteInAnUnnumberedBibliographyListGetsItsOwnNumber(t *testing.T) {
	got := citeNumberText(t, `\renewenvironment{thebibliography}[1]{\list{}{}}{\endlist}
\begin{document}
\section{One}\section{Two}\section{Three}
Cites \cite{a}\cite{b}\cite{c}.
\begin{thebibliography}{9}
\bibitem{a} Alpha.
\bibitem{b} Beta.
\bibitem{c} Gamma.
\end{thebibliography}
\begin{thebibliography}{9}
\bibitem{d} Delta.
\end{thebibliography}
Again \cite{d}.
`)
	for _, want := range []string{"Cites[1][2][3].", "Again[4]."} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
}

// The count is global, as \refstepcounter's is: an entry whose braces pair up
// across a \bibitem (2608.11300's .bbl, a braced author name split at its
// comma) must not give two entries one number.
func TestBareBibitemNumberSurvivesAGroup(t *testing.T) {
	got := citeNumberText(t, `\renewenvironment{thebibliography}[1]{\list{}{}}{\endlist}
\begin{document}
Cites \cite{a}\cite{b}\cite{c}.
\begin{thebibliography}{9}
\bibitem{a} {Alpha.
\bibitem{b} Beta.}
\bibitem{c} Gamma.
\end{thebibliography}
`)
	if want := "Cites[1][2][3]."; !strings.Contains(got, want) {
		t.Errorf("missing %q in %q", want, got)
	}
}

// unnumberedBib is a thebibliography as openjournal.cls has it.
const unnumberedBib = `\renewenvironment{thebibliography}[1]{\list{}{}}{\endlist}
`

// wantText compiles src under class and looks for each want in the page text.
func wantText(t *testing.T, class, src string, want ...string) {
	t.Helper()
	e, err := compile([]byte(`\documentclass{`+class+`}\makeatletter `+src+`\end{document}`), Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.ReplaceAll(pageText(e), " ", "")
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in %q", w, got)
		}
	}
}

// natbib steps its counter for a labelled entry too, so the entry after one is
// the third (natbib.sty's \@lbibitem).
func TestALabelledEntryIsCountedInAnUnnumberedList(t *testing.T) {
	wantText(t, "article", unnumberedBib+`\begin{document}
Cites \cite{a}\cite{b}\cite{c}.
\begin{thebibliography}{9}
\bibitem{a} Alpha.
\bibitem[Foo]{b} Beta.
\bibitem{c} Gamma.
\end{thebibliography}
`, "Cites[1][Foo][3].")
}

// A list inside an entry of the class-less bibliography leaves its count, which
// is \c@bibitem, alone.
func TestAListInAKernelBibliographyKeepsItsCount(t *testing.T) {
	wantText(t, "minimal", `\newenvironment{note}{\list{}{}\item\relax}{\endlist}
\begin{document}
Cites \cite{a}\cite{b}\cite{c}.
\begin{thebibliography}{9}
\bibitem{a} Alpha. \begin{note}N\end{note}
\bibitem{b} Beta.
\bibitem{c} Gamma.
\end{thebibliography}
`, "Cites[1][2][3].")
}

// A document's own bibitem counter is \c@bibitem, and \list resets no such
// counter (ltlists.dtx:552-566).
func TestAListKeepsADocumentsBibitemCounter(t *testing.T) {
	wantText(t, "article", `\newcounter{bibitem}
\def\step{\stepcounter{bibitem}(\arabic{bibitem})}
\begin{document}
\step\begin{quote}Q\end{quote}\step\begin{quote}R\end{quote}\step
`, "(1)Q(2)R(3)")
}

func TestBibitemOutsideAListAfterAnUnnumberedBibliography(t *testing.T) {
	wantText(t, "article", unnumberedBib+`\begin{document}
\begin{thebibliography}{9}
\bibitem{a} Alpha.
\bibitem{b} Beta.
\end{thebibliography}
\begin{enumerate}\item x \bibitem{z} Zed.\end{enumerate}
Then \cite{z}.
`, "Then[1].")
}

// A list inside an entry leaves the count alone.
func TestAListInAnUnnumberedEntryKeepsTheCount(t *testing.T) {
	wantText(t, "article", unnumberedBib+`\begin{document}
Cites \cite{a}\cite{b}\cite{c}.
\begin{thebibliography}{9}
\bibitem{a} Alpha. \begin{quote}Q\end{quote}
\bibitem{b} Beta. \begin{quote}R\end{quote}
\bibitem{c} Gamma.
\end{thebibliography}
`, "Cites[1][2][3].")
}
