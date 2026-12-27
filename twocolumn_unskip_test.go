// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import "testing"

// \twocolumn and \onecolumn start with \clearpage, so what came before them is on a
// page and tex.web §1105 delete_last cannot reach it: in outer vertical mode with
// nothing of its own to remove it only apologises. Removing it here also left the
// column region starting past the end of the list, and the next switch panicked.
func TestUnskipCannotReachAcrossAColumnSwitch(t *testing.T) {
	const skip, pen, kern = `\vskip3pt`, `\penalty3`, `\kern3pt`
	has := func(e *Engine, shape string) bool {
		for _, n := range e.mvl {
			switch v := n.(type) {
			case glueNode:
				if shape == skip && v.spec.width == 3*65536 {
					return true
				}
			case penaltyNode:
				if shape == pen && v.penalty == 3 {
					return true
				}
			case kernNode:
				if shape == kern && v.width == 3*65536 {
					return true
				}
			}
		}
		return false
	}
	run := func(t *testing.T, src string) *Engine {
		t.Helper()
		// Report a panic as this case's failure, so the other cases still run.
		defer func() {
			if r := recover(); r != nil {
				t.Fatalf("panic: %v", r)
			}
		}()
		e := New()
		if err := e.LoadLaTeX(); err != nil {
			t.Fatal(err)
		}
		e.SetFont(spMock{})
		if _, err := e.Run(src); err != nil {
			t.Fatal(err)
		}
		return e
	}
	for _, c := range []struct{ shape, remove string }{
		{skip, `\unskip`}, {pen, `\unpenalty`}, {kern, `\unkern`},
	} {
		for _, sw := range []string{`\twocolumn`, `\onecolumn`} {
			name := c.remove + " after " + sw
			before := `x\par` + c.shape + sw
			t.Run(name, func(t *testing.T) {
				if e := run(t, before+c.remove+c.remove+sw+` y`); !has(e, c.shape) {
					t.Errorf("%s removed material already sent to a page", c.remove)
				}
				// What follows the switch is still on the list, and can go.
				if e := run(t, `x\par`+sw+` `+c.shape+c.remove); has(e, c.shape) {
					t.Errorf("%s left its own material", c.remove)
				}
				// With no switch, nothing changes.
				if e := run(t, `x\par`+c.shape+c.remove); has(e, c.shape) {
					t.Errorf("%s no longer works in one column", c.remove)
				}
				// A box has its own list, whatever the page has sent out.
				if e := run(t, before+`\setbox0\vbox{`+c.shape+c.remove+`}`+
					c.remove+sw); !has(e, c.shape) {
					t.Errorf("%s after a box reached the page", c.remove)
				}
			})
		}
	}
}

// Inside a \vbox the engine's main list is the box's own, which may be shorter than
// what the page has sent out: \unskip there still removes.
func TestUnskipInAVboxAfterAColumnSwitch(t *testing.T) {
	e := New()
	if err := e.LoadLaTeX(); err != nil {
		t.Fatal(err)
	}
	e.SetFont(spMock{})
	if _, err := e.Run(`x\par y\par z\par\twocolumn` +
		`\setbox0\vbox{\hrule height1pt\vskip5pt\unskip}\global\dimen1=\ht0`); err != nil {
		t.Fatal(err)
	}
	if got := e.dimen[1]; got != 65536 {
		t.Errorf("box height %d, want the rule alone", got)
	}
}

// The other switches: revtex's body hook takes the list into the frontmatter span,
// and \includepdf leaves the columns and comes back.
func TestUnskipAfterTheOtherColumnSwitches(t *testing.T) {
	var calls []int
	withStubPageRasterizer(t, &calls)
	for name, src := range map[string]string{
		"revtex body": `x\par\vskip3pt\csname gotex@revtexbodytwocol\endcsname\unskip\unskip\twocolumn y`,
		"includepdf": `\twocolumn x\par\vskip3pt\includepdf[pages={1}]{testdata/stub.pdf}` +
			`\unskip\unskip\twocolumn y`,
	} {
		t.Run(name, func(t *testing.T) {
			e := New()
			if err := e.LoadLaTeX(); err != nil {
				t.Fatal(err)
			}
			e.SetFont(spMock{})
			if _, err := e.Run(src); err != nil {
				t.Fatal(err)
			}
			if n := len(e.colRegions); n == 0 || e.colRegions[n-1].at > len(e.mvl) {
				t.Errorf("regions %+v over a list of %d", e.colRegions, len(e.mvl))
			}
		})
	}
}
