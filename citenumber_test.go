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
// \cite printed the number of the last section. The numbers are those
// pdflatex prints for that class from the same bare \bibitem (natbib).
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
	for _, want := range []string{"Cites[1][2][3].", "Again[1]."} {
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
