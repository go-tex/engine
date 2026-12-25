package engine

import "testing"

// Where findPageBreak fires a page (tex.web §1005): on c = awful_bad, whether b or
// insert_penalties >= 10000 makes it so, and on a forced penalty.
//
// The file sorts early on purpose: with either guard broken, findPageBreak hands the
// page assembler an index that makes a later test panic, and that would end the run
// before these assertions said what is wrong.
func TestFindPageBreakFiresThePage(t *testing.T) {
	e := New()
	e.setNamedSkip("topskip", glueSpec{})
	e.setNamedDimen("maxdepth", 10*unity)
	e.vsize = 100 * unity
	box := func(h int) node { return &boxNode{height: h * unity} }
	split := footnoteNode{body: &boxNode{kind: vbox, height: 80 * unity,
		list: []node{box(40), glueNode{}, box(40)}}}
	for _, c := range []struct {
		name string
		list []node
		want int
	}{
		{"overfull page", []node{box(60), glueNode{}, box(60), glueNode{}, box(10)}, 1},
		{"a note that did not fit", []node{box(30), split, glueNode{}, box(10), glueNode{}, box(10)}, 2},
		{"forced break, nothing cheaper before it", []node{box(30), penaltyNode{penalty: -10000}, box(10)}, 1},
		// The end of the list is \end's forced break: c = awful_bad there too.
		{"a note that did not fit, no breakpoint after it", []node{box(30), glueNode{}, box(10), split}, 1},
	} {
		if got := e.findPageBreak(c.list, 0); got != c.want {
			t.Errorf("%s: break at %d, want %d", c.name, got, c.want)
		}
	}
}
