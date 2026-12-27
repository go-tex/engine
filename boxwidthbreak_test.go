package engine

import "testing"

// \underline, \sout, \hypertarget and \hyperlink make boxes, so the line breaker
// must count their width: three 120pt ones do not fit in a 300pt measure and
// break after the second.
//
// toItems had no case for decoNode or internalLinkNode, so they weighed nothing
// and the run stayed on one line however wide.
func TestBoxedTextThatDoesNotFitBreaksTheLine(t *testing.T) {
	box := `{\hbox to120pt{x\hfil}}`
	for name, item := range map[string]string{
		"underline":   `\underline` + box,
		"sout":        `\sout` + box,
		"hypertarget": `\hypertarget{a}` + box,
		"hyperlink":   `\hyperlink{a}` + box,
	} {
		t.Run(name, func(t *testing.T) {
			e := New()
			e.LoadLaTeX()
			e.SetFont(spMock{})
			src := `\hsize=300pt \parindent=0pt \rightskip=0pt plus 1fil \noindent ` + item + " " + item + " " + item
			if _, err := e.Run(src); err != nil {
				t.Fatal(err)
			}
			lines := 0
			for _, n := range e.mvl {
				if _, ok := n.(*boxNode); ok {
					lines++
				}
			}
			if lines != 2 {
				t.Errorf("set on %d line(s), want 2", lines)
			}
		})
	}
}
