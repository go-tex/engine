// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package pdfruns

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync/atomic"

	"github.com/go-pdfkit/reader"
)

// A Graphic is one placed image or form XObject: the bounding box it covers on
// the page, in PDF user space (origin bottom-left), already through the CTM.
type Graphic struct {
	X0, Y0, X1, Y1 float64
	Kind           string // "image", "form" or "inline"
	// ID is the graphic's content identity, independent of where it is placed: an
	// image is "image:<width>x<height>" (the pixel grid, not the encoding, which
	// two engines choose differently). A form has NO ID: hashing the decoded stream
	// of the OUTER form (the one pdflatex adds around a figure included with trim
	// or clip) was measured on 10 papers and differs between pdflatex and gotex for
	// the same figure (graphics 0.629 -> 0.518, moved 18 -> 4 on one paper); that
	// does not hold for the figure's own inner form, which is not hashed here. It is
	// also empty for an inline image or an unreadable /Width, and
	// an empty ID is "unknown", which a comparison must treat as compatible with
	// any other, never as equal.
	ID string
	// Digest is, for a form, a hash of the decoded stream of the form that really
	// draws the figure: a wrapper (a stream that only does q, cm, Do, Q) is
	// followed to the form it draws, so the same figure wrapped differently by two
	// engines hashes alike. It is a hint, never an identity: it is empty for an
	// image, for a form that does not decode within the bounds, for a wrapper
	// chain that is too deep, cyclic or leads to a non-form (a wrapper whose Do
	// names nothing in its resources is hashed as itself), and past the page's
	// decode budget. It is NOT a hash of the figure: the wrapper's /BBox, /Matrix
	// and cm operands and the resources are not hashed, so two forms with the same
	// short stream that draw different figures share a digest. A comparison may
	// use it to confirm a pair or to break a tie between equal sizes, and must
	// keep the size rule, so a collision only loses the tie-break; two figures of
	// one paper still differ for an unknown reason.
	Digest string
}

// maxWrapperDepth bounds how many wrapper forms are followed (the PDF is
// untrusted input); a longer chain has no digest.
var maxWrapperDepth = 8

// maxFormBytes bounds the decoded size of a form read for its digest, and
// maxWrapperBytes the size of a stream that may be a wrapper at all.
const (
	maxFormBytes    = 4 << 20
	maxWrapperBytes = 1024
)

// wrapperHops counts the forms read by formDigest (a test witness that a bound
// stopped the walk, not just that the answer was empty).
var wrapperHops atomic.Int64

// pageDecodeBudget bounds the bytes decoded for digests on ONE page, however
// many times the page paints forms (a 35 KB PDF can paint one 4 MiB form a
// thousand times): past it a form has no digest. Each form object is also
// decoded once per page (digests are cached by reference, a refusal too), so the
// work of a page is at most pageDecodeBudget bytes plus one small read per Do.
var pageDecodeBudget = 32 << 20

// digester computes the digests of one page: the cache and the budget live and
// die with the call to PageGraphics.
type digester struct {
	cache  map[reader.Ref]string
	budget int
}

func newDigester() *digester {
	return &digester{cache: map[reader.Ref]string{}, budget: pageDecodeBudget}
}

// digest is formDigest through the page's cache.
func (d *digester) digest(doc *reader.Document, s *reader.Stream, obj reader.Object) string {
	r, isRef := obj.(reader.Ref)
	if isRef {
		if v, ok := d.cache[r]; ok {
			return v
		}
	}
	v := formDigest(doc, s, obj, &d.budget)
	if isRef {
		d.cache[r] = v
	}
	return v
}

// formDigest is Graphic.Digest of the form stream s, reached as obj (a Ref when
// the PDF names it so; the Ref is what detects a cycle). Every decode is charged
// to *budget, and is limited to what is left of it.
func formDigest(doc *reader.Document, s *reader.Stream, obj reader.Object, budget *int) string {
	seen := map[reader.Ref]bool{}
	for depth := 0; ; depth++ {
		if depth > maxWrapperDepth {
			return ""
		}
		if r, ok := obj.(reader.Ref); ok {
			if seen[r] {
				return ""
			}
			seen[r] = true
		}
		limit := min(maxFormBytes, *budget)
		if limit <= 0 {
			return ""
		}
		wrapperHops.Add(1)
		dec := doc.DecodeStreamRecoveringLimit(s, int64(limit))
		*budget -= max(len(dec.Data), 1)
		if dec.Recovered || dec.Undecoded != nil {
			return ""
		}
		next, ok := wrapperTarget(doc, s, dec.Data)
		if !ok {
			sum := sha256.Sum256(dec.Data)
			return hex.EncodeToString(sum[:8])
		}
		st, ok := reader.ToStream(resolve(doc, next))
		if !ok {
			return ""
		}
		if sub, _ := reader.ToName(resolve(doc, st.Dict["Subtype"])); sub != "Form" {
			return ""
		}
		s, obj = st, next
	}
}

// wrapperTarget reports the XObject a wrapper form draws: a stream of at most
// maxWrapperBytes made only of q, Q, cm and exactly one Do, whose name is in the
// form's own /Resources /XObject.
func wrapperTarget(doc *reader.Document, s *reader.Stream, data []byte) (reader.Object, bool) {
	if len(data) > maxWrapperBytes {
		return nil, false
	}
	ops, err := reader.Operations(data)
	if err != nil {
		return nil, false
	}
	var name reader.Name
	dos := 0
	for _, op := range ops {
		switch op.Operator {
		case "q", "Q", "cm":
		case "Do":
			n, ok := reader.ToName(firstOperand(op.Operands))
			if !ok {
				return nil, false
			}
			name = n
			dos++
		default:
			return nil, false
		}
	}
	if dos != 1 {
		return nil, false
	}
	// A missing or malformed /Resources or /XObject is a nil map: the lookup
	// below then finds nothing, and the form is hashed as it is.
	res, _ := reader.ToDict(resolve(doc, s.Dict["Resources"]))
	xo, _ := reader.ToDict(resolve(doc, res["XObject"]))
	t, ok := xo[name]
	return t, ok
}

// imageID is "image:<w>x<h>" from the image XObject's /Width and /Height.
func imageID(doc *reader.Document, s *reader.Stream) string {
	w, okw := reader.ToInt(resolve(doc, s.Dict["Width"]))
	h, okh := reader.ToInt(resolve(doc, s.Dict["Height"]))
	if !okw || !okh {
		return ""
	}
	return fmt.Sprintf("image:%dx%d", w, h)
}

// PageGraphics walks one page's content stream and returns every image, form
// XObject and inline image it paints, in drawing order.
//
// A form XObject (what an included PDF figure becomes in both engines) is ONE
// graphic and is not entered: its box is /BBox through /Matrix and the CTM, so a
// figure that is itself made of images is not counted once per image. Vector
// drawing (a TikZ picture painted with path operators) is not a graphic here —
// there is no XObject to count.
//
// As in PageRuns, a page whose content stream did not decode is an ERROR, not an
// empty page.
func PageGraphics(doc *reader.Document, page int) ([]Graphic, error) {
	dec, err := doc.PageContentDecoded(page)
	if err != nil {
		return nil, err
	}
	if dec.Recovered {
		return nil, fmt.Errorf("page %d: its content stream did not decode (%s): %v", page, dec.Filter, dec.Cause)
	}
	ops, _ := reader.Operations(dec.Data)
	var xobjs reader.Dict
	if pg, err := doc.Page(page); err == nil {
		if res, ok := doc.GetDict(pg, "Resources"); ok {
			xobjs, _ = doc.GetDict(res, "XObject")
		}
	}
	ctm := identity
	var stack []matrix
	var out []Graphic
	unresolved := 0
	dg := newDigester()
	for _, op := range ops {
		switch op.Operator {
		case "q":
			stack = append(stack, ctm)
		case "Q":
			if n := len(stack); n > 0 {
				ctm, stack = stack[n-1], stack[:n-1]
			}
		case "cm":
			if m, ok := matrixOf(op.Operands); ok {
				ctm = m.mul(ctm)
			}
		case "BI":
			out = append(out, boxOf(ctm, [4]float64{0, 0, 1, 1}, "inline"))
		case "Do":
			n, ok := reader.ToName(firstOperand(op.Operands))
			if !ok || xobjs == nil {
				unresolved++
				continue
			}
			s, ok := reader.ToStream(resolve(doc, xobjs[n]))
			if !ok {
				unresolved++
				continue
			}
			sub, _ := reader.ToName(resolve(doc, s.Dict["Subtype"]))
			switch sub {
			case "Image":
				g := boxOf(ctm, [4]float64{0, 0, 1, 1}, "image")
				g.ID = imageID(doc, s)
				out = append(out, g)
			case "Form":
				g := formBox(doc, s, ctm)
				g.Digest = dg.digest(doc, s, xobjs[n])
				out = append(out, g)
			}
		}
	}
	if unresolved > 0 {
		// The graphics found are returned with the error: they are real, but the
		// page paints XObjects that could not be read, so the list is partial.
		return out, fmt.Errorf("page %d: %d XObject(s) painted by Do could not be resolved", page, unresolved)
	}
	return out, nil
}

// formBox is the page-space box of a form XObject: its /BBox mapped through its
// /Matrix and then the CTM.
func formBox(doc *reader.Document, s *reader.Stream, ctm matrix) Graphic {
	bb := [4]float64{0, 0, 1, 1}
	if a, ok := reader.ToArray(resolve(doc, s.Dict["BBox"])); ok && len(a) >= 4 {
		for i := 0; i < 4; i++ {
			bb[i], _ = reader.ToFloat(resolve(doc, a[i]))
		}
	}
	m := ctm
	if a, ok := reader.ToArray(resolve(doc, s.Dict["Matrix"])); ok {
		if fm, ok := matrixOf(a); ok {
			m = fm.mul(ctm)
		}
	}
	return boxOf(m, bb, "form")
}

// boxOf maps the rectangle r = [x0 y0 x1 y1] through m and returns the bounding
// box of its four corners.
func boxOf(m matrix, r [4]float64, kind string) Graphic {
	g := Graphic{Kind: kind}
	for i, c := range [4][2]float64{{r[0], r[1]}, {r[2], r[1]}, {r[2], r[3]}, {r[0], r[3]}} {
		x, y := m.apply(c[0], c[1])
		if i == 0 {
			g.X0, g.X1, g.Y0, g.Y1 = x, x, y, y
			continue
		}
		g.X0, g.X1 = minf(g.X0, x), maxf(g.X1, x)
		g.Y0, g.Y1 = minf(g.Y0, y), maxf(g.Y1, y)
	}
	return g
}

func minf(a, b float64) float64 {
	if b < a {
		return b
	}
	return a
}

func maxf(a, b float64) float64 {
	if b > a {
		return b
	}
	return a
}
