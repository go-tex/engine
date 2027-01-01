// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"encoding/xml"
	"strings"
	"testing"
)

// TeX draws what a formula holds whatever the width of its box. In SVG a nested <svg>
// clips to its viewport and is not drawn at all when that has no or negative width:
// the dot of $\!\cdot\!$, -0.55pt wide, left the page.
func TestMathSVGIsNotClippedToItsBox(t *testing.T) {
	e := New()
	e.LoadLaTeX()
	e.SetFont(spMock{})
	for _, c := range []struct {
		src  string
		root string
	}{
		{`\! \cdot\!`, "g"},  // negative width: no viewport at all
		{`\!\!=\!\!`, "svg"}, // 1.1pt of box, ink 3.3pt out on each side
	} {
		m := e.makeMath(c.src, false)
		// Both painters: a formula in a line, and one standing in a vertical list.
		for where, box := range map[string]*boxNode{
			"in a line":          hpackSP([]node{m}, packNatural, 0),
			"in a vertical list": vpackSP([]node{m}, packNatural, 0),
		} {
			page := renderBoxSVG(box, 10, 10, 100, 100, spMock{}, "white")
			dec := xml.NewDecoder(strings.NewReader(page))
			var stack []xml.StartElement
			var holder xml.StartElement // the nearest <svg> or formula <g> round the glyph
			for {
				tok, err := dec.Token()
				if err != nil {
					break
				}
				switch v := tok.(type) {
				case xml.StartElement:
					stack = append(stack, v.Copy())
					if v.Name.Local == "path" {
						for _, s := range stack {
							for _, a := range s.Attr {
								if a.Name.Local == "viewBox" {
									holder = s
								}
							}
						}
					}
				case xml.EndElement:
					stack = stack[:len(stack)-1]
				}
			}
			visible := false
			for _, a := range holder.Attr {
				visible = visible || a.Name.Local == "overflow" && a.Value == "visible"
			}
			// The page's own <svg> carries a viewBox too, and is the holder when the
			// formula's is a group (whose viewBox attribute clips nothing).
			if holder.Name.Local != c.root || c.root == "svg" && !visible {
				t.Errorf("%s %s: want the glyph in a <%s> that does not clip, got %s", c.src, where, c.root, page)
			}
		}
	}
	if got := unclippedSVG("<g/>", -1); got != "<g/>" {
		t.Errorf("a drawing that is not an <svg> was rewritten: %s", got)
	}
}
