// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"fmt"
	"io"
	"strings"
)

// Divergence is the first place two decision streams differ.
type Divergence struct {
	Kind   string // "page" or "paragraph"
	Index  int    // 1-based page or paragraph number
	Where  string // what position inside it
	Ref    string // the reference's record ("" when it has none)
	Ours   string
	Anchor string // text anchor, paragraphs only
}

func (d Divergence) write(w io.Writer) {
	fmt.Fprintf(w, "%s %d: first divergence at %s\n", d.Kind, d.Index, d.Where)
	if d.Anchor != "" {
		fmt.Fprintf(w, "  text   %s\n", d.Anchor)
	}
	fmt.Fprintf(w, "  ref    %s\n  ours   %s\n", orNone(d.Ref), orNone(d.Ours))
}

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}

// DiffPages compares pages pairwise by order and reports, per page, the first
// record that differs. A page the other side lacks is one divergence.
func DiffPages(ref, ours []Page) []Divergence {
	var out []Divergence
	for i := 0; i < len(ref) || i < len(ours); i++ {
		switch {
		case i >= len(ours):
			out = append(out, Divergence{Kind: "page", Index: i + 1, Where: "page start (ours has no page " + fmt.Sprint(i+1) + ")", Ref: goalStr(ref[i])})
		case i >= len(ref):
			out = append(out, Divergence{Kind: "page", Index: i + 1, Where: "page start (ref has no page " + fmt.Sprint(i+1) + ")", Ours: goalStr(ours[i])})
		default:
			if d, ok := diffPage(i+1, ref[i], ours[i]); ok {
				out = append(out, d)
			}
		}
	}
	return out
}

func goalStr(p Page) string { return "%% goal height=" + p.Goal + ", max depth=" + p.MaxDepth }

func diffPage(idx int, a, b Page) (Divergence, bool) {
	if a.Goal != b.Goal || a.MaxDepth != b.MaxDepth {
		return Divergence{Kind: "page", Index: idx, Where: "goal line", Ref: goalStr(a), Ours: goalStr(b)}, true
	}
	for j := 0; j < len(a.Lines) || j < len(b.Lines); j++ {
		var x, y PageLine
		var xs, ys string
		if j < len(a.Lines) {
			x = a.Lines[j]
			xs = x.String()
		}
		if j < len(b.Lines) {
			y = b.Lines[j]
			ys = y.String()
		}
		if xs != ys {
			where := fmt.Sprintf("breakpoint %d", j+1)
			if xs != "" && ys != "" {
				where += " (" + fieldsDiffer(x, y) + ")"
			}
			return Divergence{Kind: "page", Index: idx, Where: where, Ref: xs, Ours: ys}, true
		}
	}
	return Divergence{}, false
}

func fieldsDiffer(x, y PageLine) string {
	var f []string
	add := func(name, a, b string) {
		if a != b {
			f = append(f, name)
		}
	}
	add("t", x.T, y.T)
	add("g", x.G, y.G)
	add("b", x.B, y.B)
	add("p", x.P, y.P)
	add("c", x.C, y.C)
	if x.Best != y.Best {
		f = append(f, "#")
	}
	return strings.Join(f, ",")
}

// DiffParagraphs compares paragraphs by order, pass by pass, break by break.
func DiffParagraphs(ref, ours []Paragraph) []Divergence {
	var out []Divergence
	for i := 0; i < len(ref) || i < len(ours); i++ {
		switch {
		case i >= len(ours):
			out = append(out, Divergence{Kind: "paragraph", Index: i + 1, Where: "paragraph start (ours has none)", Anchor: anchor(ref[i])})
		case i >= len(ref):
			out = append(out, Divergence{Kind: "paragraph", Index: i + 1, Where: "paragraph start (ref has none)", Anchor: anchor(ours[i])})
		default:
			if d, ok := diffParagraph(i+1, ref[i], ours[i]); ok {
				out = append(out, d)
			}
		}
	}
	return out
}

func anchor(p Paragraph) string {
	for _, ps := range p.Passes {
		for _, b := range ps.Breaks {
			if b.Text != "" {
				r := []rune(b.Text)
				if len(r) > 60 {
					r = r[:60]
				}
				return string(r)
			}
		}
	}
	return ""
}

func diffParagraph(idx int, a, b Paragraph) (Divergence, bool) {
	d := Divergence{Kind: "paragraph", Index: idx, Anchor: anchor(a)}
	for k := 0; k < len(a.Passes) || k < len(b.Passes); k++ {
		if k >= len(a.Passes) || k >= len(b.Passes) {
			d.Where = "pass count"
			d.Ref, d.Ours = passNames(a), passNames(b)
			return d, true
		}
		pa, pb := a.Passes[k], b.Passes[k]
		if pa.Name != pb.Name {
			d.Where = fmt.Sprintf("pass %d", k+1)
			d.Ref, d.Ours = "@"+pa.Name, "@"+pb.Name
			return d, true
		}
		for j := 0; j < len(pa.Breaks) || j < len(pb.Breaks); j++ {
			var x, y Break
			if j < len(pa.Breaks) {
				x = pa.Breaks[j]
			}
			if j < len(pb.Breaks) {
				y = pb.Breaks[j]
			}
			xs, ys := breakStr(x), breakStr(y)
			if xs != ys {
				d.Where = fmt.Sprintf("@%s, break %d", pa.Name, j+1)
				if len(x.Text) > 0 {
					d.Anchor = clip(x.Text)
				}
				d.Ref, d.Ours = xs, ys
				if j >= len(pa.Breaks) {
					d.Ref = ""
				}
				if j >= len(pb.Breaks) {
					d.Ours = ""
				}
				return d, true
			}
		}
	}
	return Divergence{}, false
}

func clip(s string) string {
	r := []rune(s)
	if len(r) > 60 {
		r = r[:60]
	}
	return string(r)
}

func passNames(p Paragraph) string {
	var n []string
	for _, ps := range p.Passes {
		n = append(n, "@"+ps.Name)
	}
	return strings.Join(n, " ")
}

// breakStr renders a break's candidates and new nodes, one per line, without
// the serial numbers' absolute meaning being hidden: serials are TeX's and are
// compared as printed, since a different active list gives different serials.
func breakStr(b Break) string {
	var parts []string
	for _, c := range b.Cands {
		parts = append(parts, c.String())
	}
	for _, n := range b.Nodes {
		parts = append(parts, n.String())
	}
	return strings.Join(parts, "\n         ")
}
