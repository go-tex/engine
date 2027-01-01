// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// cellSpan is where one math cell of a row starts and ends, from the row's left edge.
type cellSpan struct{ start, end int }

// eqnarraySpans lists the math cells of every row box that has any, and fails on a row
// that holds anything else that takes width without being a kern.
func eqnarraySpans(e *Engine) [][]cellSpan {
	var rows [][]cellSpan
	var boxes []*boxNode
	leafBoxes(e.mvl, &boxes)
	for _, b := range boxes {
		var cells []cellSpan
		x := 0
		for _, n := range b.list {
			switch v := n.(type) {
			case kernNode:
				x += v.width
			case mathNode:
				cells = append(cells, cellSpan{x, x + v.width})
				x += v.width
			}
		}
		if len(cells) > 0 {
			rows = append(rows, cells)
		}
	}
	return rows
}

// Column positions against pdflatex 2025 (TeX Live, article, \textwidth 345pt), read
// with \pdfsavepos around each cell and taken from the left edge of the text, which is
// 8799519sp from the page's. latex.ltx's \eqnarray (:14136-14138) puts
// \hskip 2\arraycolsep before the middle column and again before the right one.
func TestEqnarrayColumnsStandWhereTeXPutsThem(t *testing.T) {
	const margin = 8799519
	// TeX adds a math italic's correction (y, z) to its width and the maths layer does
	// not, so an edge may be half that off. The room between two cells is the layout's
	// alone and has to be TeX's.
	const slack = unity / 2
	body := "\\begin{eqnarray*}\nx+y &=& z \\\\\nu &\\le& v+w+t\n\\end{eqnarray*}\n\\end{document}"
	for _, c := range []struct {
		name, setup string
		want        [][]int // start and end of each cell, page coordinates in sp
	}{
		{"the class's arraycolsep, 5pt", "", [][]int{
			{17100752, 18621122, 19276482, 19786208, 20441568, 20775166},
			{18245956, 18621122, 19276482, 19786208, 20441568, 23108205},
		}},
		{"arraycolsep 12pt", "\\arraycolsep=12pt\n", [][]int{
			{16183248, 17703618, 19276482, 19786208, 21359072, 21692670},
			{17328452, 17703618, 19276482, 19786208, 21359072, 24025709},
		}},
	} {
		e := runAlign(t, "\\documentclass{article}\n\\begin{document}\n\\hsize=345pt\n"+c.setup+body)
		rows := eqnarraySpans(e)
		if len(rows) != len(c.want) {
			t.Fatalf("%s: %d rows of maths, want %d", c.name, len(rows), len(c.want))
		}
		for i, row := range rows {
			if len(row) != 3 {
				t.Fatalf("%s: row %d has %d cells, want 3", c.name, i, len(row))
			}
			for j, s := range row {
				if j > 0 {
					got, want := s.start-row[j-1].end, c.want[i][2*j]-c.want[i][2*j-1]
					if d := got - want; d > 4 || d < -4 {
						t.Errorf("%s: row %d: %d sp before cell %d, pdflatex %d", c.name, i, got, j, want)
					}
				}
				for k, got := range []int{s.start, s.end} {
					want := c.want[i][2*j+k] - margin
					if d := got - want; d > slack || d < -slack {
						t.Errorf("%s: row %d cell %d edge %d at %d sp, pdflatex %d", c.name, i, j, k, got, want)
					}
				}
			}
		}
	}
}

// &\!\!=\!\!& is the usual way to tighten an eqnarray. The middle cell is then only
// 1.1pt wide and its relation reaches 3.33pt (6mu) out on each side, into the room the
// two \arraycolsep leave: without it the relation prints over its operands.
func TestEqnarrayTightenedRelationClearsItsOperands(t *testing.T) {
	e := runAlign(t, "\\documentclass{article}\n\\begin{document}\n\\begin{eqnarray*}\nx+y &\\!\\!=\\!\\!& z\n\\end{eqnarray*}\n\\end{document}")
	rows := eqnarraySpans(e)
	if len(rows) != 1 || len(rows[0]) != 3 {
		t.Fatalf("rows of maths: %v, want one of three cells", rows)
	}
	const overhang = 10 * unity / 3 // 6mu of a 10pt quad
	l, m, r := rows[0][0], rows[0][1], rows[0][2]
	if gap := (m.start - overhang) - l.end; gap < 0 {
		t.Errorf("the relation overlaps its left operand by %d sp", -gap)
	}
	if gap := r.start - (m.end + overhang); gap < 0 {
		t.Errorf("the relation overlaps its right operand by %d sp", -gap)
	}
}

// The separation belongs to a column, not to a row: a row that stops early still lines
// up with the others, a fourth column starts the next triple with no separation, and
// align takes none.
func TestEqnarraySeparationBySlot(t *testing.T) {
	run := func(env, body string) [][]cellSpan {
		t.Helper()
		e := runAlign(t, "\\hsize=345pt\n\\arraycolsep=7pt\n\\begin{"+env+"}\n"+body+"\n\\end{"+env+"}")
		return eqnarraySpans(e)
	}
	const sep = 14 * unity
	rows := run("eqnarray*", "a &=& b &c &=& d \\\\\na &=\\\\\na")
	if len(rows) != 3 || len(rows[0]) != 6 {
		t.Fatalf("rows of maths: %v", rows)
	}
	full := rows[0]
	for j, want := range []int{sep, sep, 0, sep, sep} {
		if got := full[j+1].start - full[j].end; got != want {
			t.Errorf("between cells %d and %d: %d sp, want %d", j, j+1, got, want)
		}
	}
	for i, short := range rows[1:] {
		for j, s := range short {
			if s != full[j] {
				t.Errorf("short row %d cell %d at %v, full row at %v", i+1, j, s, full[j])
			}
		}
	}
	al := run("align*", "a &= b &c &= d")
	if len(al) != 1 || al[0][1].start != al[0][0].end {
		t.Errorf("align must take no arraycolsep: %v", al)
	}
}

// The separation is part of the block: a number that would fit beside the bare columns
// but not beside the block goes on its own line.
func TestEqnarrayNumberCountsTheSeparation(t *testing.T) {
	probe := runAlign(t, "\\hsize=345pt\n\\begin{eqnarray}\nx &=& y\n\\end{eqnarray}")
	row := eqnarraySpans(probe)[0]
	bare := 0
	for _, s := range row {
		bare += s.end - s.start
	}
	tag := probe.textToHbox("(1)").width
	probe.hsize = bare + tag + 10*unity // room for the number, not for 2·2·5pt more
	if _, err := probe.Run("\\setcounter{equation}{0}\\arraycolsep=5pt\n\\begin{eqnarray}\nx &=& y\n\\end{eqnarray}"); err != nil {
		t.Fatal(err)
	}
	var boxes []*boxNode
	leafBoxes(probe.mvl, &boxes)
	var last *boxNode
	for _, b := range boxes {
		var s strings.Builder
		collectChars(b.list, &s)
		if strings.Contains(s.String(), "(1)") && b.width == probe.hsize {
			last = b
		}
	}
	if last == nil || hasMathNode(last.list) {
		t.Errorf("the number shares the row's line although block and number exceed it")
	}
}

// A class the engine stands in for sets \arraycolsep as the real one does. It was left
// at 0pt, so that under revtex the columns of an eqnarray still touched. The values are
// \the\arraycolsep under pdflatex 2025; without a class TeX leaves it 0.
func TestStandInClassesSetArraycolsep(t *testing.T) {
	for _, c := range []struct {
		class string
		want  int
	}{
		{"", 0},
		{"article", 5 * unity},
		{"revtex4", 3 * unity},
		{"revtex4-2", 3 * unity},
		{"IEEEtran", 5 * unity},
		{"nosuchclass", 5 * unity},
		{"letter", 5 * unity},
	} {
		src := ""
		if c.class != "" {
			src = "\\documentclass{" + c.class + "}"
		}
		e := runAlign(t, src+"\n\\begin{document}\nx\n\\end{document}")
		if got, _ := e.namedDimen("arraycolsep"); got != c.want {
			t.Errorf("class %q: \\arraycolsep = %d sp, want %d", c.class, got, c.want)
		}
	}
}
