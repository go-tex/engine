package engine

import "testing"

// An \includegraphics is a box to the line breaker, so under \centering two that
// do not fit on one line break between them, as tectonic sets them.
//
// ⛔ toItems had no case for imageNode: an image weighed nothing, and every run of
// images stayed on one line however wide. It was hidden wherever something else
// ended the paragraph between them, which \vspace used to do.
//
// Justified text is not this case: there no break is feasible, and TeX sets the
// one overfull line that was already set.
func TestImagesThatDoNotFitBreakTheLine(t *testing.T) {
	uri := pngDataURI(t, 40, 20)
	img := `\includegraphics[width=200pt]{` + uri + `}`
	for name, between := range map[string]string{
		"a space":        "\n",
		"after a vspace": `\vspace{5pt}` + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			e := New()
			e.LoadLaTeX()
			e.SetFont(spMock{})
			src := `\hsize=300pt \leftskip=0pt plus 1fil \rightskip=\leftskip \noindent ` + img + between + img
			if _, err := e.Run(src); err != nil {
				t.Fatal(err)
			}
			lines := 0
			for _, n := range e.mvl {
				b, ok := n.(*boxNode)
				if !ok {
					continue
				}
				if _, ok := firstImage(b.list); ok {
					lines++
				}
			}
			if lines != 2 {
				t.Errorf("images are on %d line(s), want 2", lines)
			}
		})
	}
}
