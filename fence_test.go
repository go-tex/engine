package engine

import (
	"fmt"
	"strings"
	"testing"
)

// TestAFileInputInATableCellIsReadInTheCell reproduces arXiv 2507.22466
// (1_body.tex:2995-3027): a tabular whose cells each \input a picture file.
// A cell is built with the base of the input stack fenced, and the fence
// used to cover every file level, so the \input of a cell was pushed but
// never read: the cell ended early, its tail stayed parked under the unread
// level, and sixteen such cells tripped TeX's limit of 15 open files. The
// fence now covers only the levels that were open when the cell began, so
// each file is read in its own cell, in order, and closed before the next.
func TestAFileInputInATableCellIsReadInTheCell(t *testing.T) {
	const cells = 16
	opts := Options{Resolve: func(name string) ([]byte, bool) {
		name = strings.TrimSuffix(name, ".tex")
		var k int
		if _, err := fmt.Sscanf(name, "p%d", &k); err != nil || k < 1 || k > cells {
			return nil, false
		}
		return []byte(fmt.Sprintf(`\xdef\order{\order %d.}`, k)), true
	}}
	e, err := buildEngine(opts, true)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString(`\gdef\order{}\begin{tabular}{c}`)
	for k := 1; k <= cells; k++ {
		fmt.Fprintf(&b, `\input{p%d}\\`, k)
	}
	b.WriteString(`\xdef\atend{\order}\end{tabular}`)
	if _, err := e.Run(b.String()); err != nil {
		t.Fatalf("a table of %d cells that each \\input a file: %v", cells, err)
	}
	var want strings.Builder
	for k := 1; k <= cells; k++ {
		fmt.Fprintf(&want, "%d.", k)
	}
	if got := macroBody(e, "atend"); got != want.String() {
		t.Errorf("files read by the last cell %q, want %q — each cell must read its own file", got, want.String())
	}
}
