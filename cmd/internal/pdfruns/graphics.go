// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package pdfruns

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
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
	// names nothing in its resources is hashed as itself), and past the
	// document's decode budget (DigestWhy says which). It is NOT a hash of the figure: the wrapper's /BBox, /Matrix
	// and cm operands and the resources are not hashed, so two forms with the same
	// short stream that draw different figures share a digest. A comparison may
	// use it to confirm a pair or to break a tie between equal sizes, and must
	// keep the size rule, so a collision only loses the tie-break; two figures of
	// one paper still differ for an unknown reason.
	Digest string
	// DigestWhy says why a FORM has no Digest: one of the Why constants. It is
	// empty when there is a digest, and for an image or an inline image.
	DigestWhy string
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

// wrapperHops counts the form reads made by every GraphicsReader (a test
// witness that a bound stopped the walk, not just that the answer was empty).
var wrapperHops atomic.Int64

// docDecodeBudget bounds the bytes charged for digests over a whole DOCUMENT,
// however many pages paint forms and however many wrappers point at one form (a
// 43 KB PDF can paint a hundred pages of 4 MiB forms): past it a form has no
// digest. A decode that is refused for its size is charged the limit it was
// given, since that is what it may have inflated before it was refused. Each form
// object is decoded at most once per document, a refusal too, so the work of a
// document is at most docDecodeBudget plus one limit-sized refusal, and one small
// read per Do.
var docDecodeBudget = 32 << 20

// Why a form has no Digest (Graphic.DigestWhy).
const (
	WhyLimit       = "limit"       // the form inflates past maxFormBytes
	WhyBudget      = "budget"      // the document's decode budget is spent
	WhyUndecodable = "undecodable" // a filter is unsupported or the stream is damaged
	WhyChain       = "chain"       // the wrapper chain is too deep, cyclic or leads to a non-form
)

// A step is what one read of a form stream settled, kept by reference so that a
// form reached by many wrappers, or from many pages, is read once: digest is the
// hash of a form that draws itself; next and nextObj name the form a wrapper
// draws; why says why neither exists.
type step struct {
	digest  string
	next    *reader.Stream
	nextObj reader.Object
	why     string
}

// A GraphicsReader reads the graphics of the pages of ONE document. The digests
// cache and the decode budget live as long as the reader, so the work spent on
// digests is bounded for the document, not per page.
type GraphicsReader struct {
	doc     *reader.Document
	steps   map[reader.Ref]step
	budget  int
	decodes int // forms read (a test witness, with the budget)
	charged int // bytes charged to the budget
	walks   int // steps of the wrapper walks, cached or not (a test witness)
	// get looks an indirect object up. It is the document's Get; a test replaces
	// it to make a lookup fail, which a well-formed document never does.
	get func(reader.Ref) (reader.Object, error)
}

// NewGraphicsReader returns a reader for doc, with a fresh budget.
func NewGraphicsReader(doc *reader.Document) *GraphicsReader {
	return &GraphicsReader{doc: doc, steps: map[reader.Ref]step{}, budget: docDecodeBudget, get: doc.Get}
}

// digest is Graphic.Digest and Graphic.DigestWhy of the form stream s, reached
// as obj (a Ref when the PDF names it so; the Ref is what detects a cycle).
func (g *GraphicsReader) digest(s *reader.Stream, obj reader.Object) (digest, why string) {
	seen := map[reader.Ref]bool{}
	for depth := 0; ; depth++ {
		if depth > maxWrapperDepth {
			return "", WhyChain
		}
		g.walks++
		// The cache is keyed on the object the reference RESOLVES to, not on the
		// reference: a chain of indirect objects that only name each other is one
		// form, however many names lead to it.
		obj = g.final(obj)
		r, isRef := obj.(reader.Ref)
		if isRef {
			if seen[r] {
				return "", WhyChain
			}
			seen[r] = true
		}
		st, ok := g.steps[r]
		if !isRef || !ok {
			st = g.read(s)
			if isRef {
				g.steps[r] = st
			}
		}
		if st.why != "" || st.digest != "" {
			return st.digest, st.why
		}
		s, obj = st.next, st.nextObj
	}
}

// read decodes the form stream s once and settles what it is.
func (g *GraphicsReader) read(s *reader.Stream) step {
	if s == nil {
		// Not a stream: nothing to read, and no decode is charged for it.
		return step{why: WhyUndecodable}
	}
	if min(maxFormBytes, g.budget) <= 0 {
		return step{why: WhyBudget}
	}
	wrapperHops.Add(1)
	g.decodes++
	filters, parms, ok := g.filterChain(s)
	if !ok {
		return step{why: WhyUndecodable}
	}
	// Every filter stage is run on its own and charged what it produced: a chain
	// of Flate layers inflates at each stage, and charging only the last output
	// would leave the middle ones free.
	data := s.Raw
	for i, f := range filters {
		limit := min(maxFormBytes, g.budget)
		if limit <= 0 {
			return step{why: WhyBudget}
		}
		d := reader.Dict{"Filter": f}
		if parms[i] != nil {
			d["DecodeParms"] = parms[i]
		}
		dec := g.doc.DecodeStreamRecoveringLimit(&reader.Stream{Dict: d, Raw: data}, int64(limit))
		charge := max(len(dec.Data), 1)
		if dec.Recovered && dec.Cause != nil && strings.Contains(dec.Cause.Error(), "decoded stream exceeds") {
			// Refused for its size: it may have inflated up to the limit before the
			// refusal, and the empty Data says nothing about that.
			g.budget -= limit
			g.charged += limit
			if limit < maxFormBytes {
				return step{why: WhyBudget}
			}
			return step{why: WhyLimit}
		}
		if dec.Recovered && len(dec.Data) == 0 && expands(f) {
			// A filter that can expand its input and failed with nothing to show
			// may have run to the limit first (Flate inflates before the predictor
			// is applied and refuses it): the empty Data says nothing about that,
			// whatever the cause.
			charge = limit
		}
		g.budget -= charge
		g.charged += charge
		if dec.Recovered || dec.Undecoded != nil {
			return step{why: WhyUndecodable}
		}
		data = dec.Data
		if dec.Image != "" {
			break
		}
	}
	if len(filters) == 0 {
		// Nothing was decoded: the raw bytes are what is read.
		g.budget -= max(len(data), 1)
		g.charged += max(len(data), 1)
	}
	nextObj, ok := wrapperTarget(g.doc, s, data)
	if !ok {
		sum := sha256.Sum256(data)
		return step{digest: hex.EncodeToString(sum[:8])}
	}
	next, ok := reader.ToStream(resolve(g.doc, nextObj))
	// A target that is not a stream, or not a form, ends the chain. One
	// condition, so that dropping it is a wrong answer the tests see and not
	// a crash on the zero stream.
	if !ok || !isFormStream(g.doc, next) {
		return step{why: WhyChain}
	}
	return step{next: next, nextObj: nextObj}
}

// expands reports whether filter f can produce more bytes than it was given:
// Flate, LZW and RunLength, by name or abbreviation.
func expands(f reader.Name) bool {
	switch f {
	case "FlateDecode", "Fl", "LZWDecode", "LZW", "RunLengthDecode", "RL":
		return true
	}
	return false
}

// isFormStream reports whether s is a form XObject; the zero stream is not.
func isFormStream(doc *reader.Document, s *reader.Stream) bool {
	if s == nil || s.Dict == nil {
		return false
	}
	sub, _ := reader.ToName(resolve(doc, s.Dict["Subtype"]))
	return sub == "Form"
}

// maxFilters bounds the length of a filter chain that is run for a digest.
const maxFilters = 8

// maxRefHops bounds how many indirect objects that only name another are
// followed to find the object a reference resolves to.
const maxRefHops = 16

// final is the last reference of a chain of indirect objects that each hold only
// a reference (obj itself when it is not one, or when the chain is too long or
// loops: the cycle is then caught by the caller's own check).
func (g *GraphicsReader) final(obj reader.Object) reader.Object {
	r, ok := obj.(reader.Ref)
	if !ok {
		return obj
	}
	for range maxRefHops {
		v, err := g.get(r)
		if err != nil {
			// A chain that dangles does not resolve: the form is known by the
			// reference it was reached by.
			return obj
		}
		next, ok := v.(reader.Ref)
		if !ok {
			return r
		}
		r = next
	}
	return obj
}

// filterChain is the stream's /Filter and /DecodeParms aligned, each resolved;
// ok is false for a chain that is longer than maxFilters or unreadable.
func (g *GraphicsReader) filterChain(s *reader.Stream) ([]reader.Name, []reader.Dict, bool) {
	var names []reader.Name
	switch v := resolve(g.doc, s.Dict["Filter"]).(type) {
	case reader.Null, nil:
	case reader.Name:
		names = []reader.Name{v}
	case reader.Array:
		if len(v) > maxFilters {
			return nil, nil, false
		}
		for _, e := range v {
			n, ok := reader.ToName(resolve(g.doc, e))
			if !ok {
				return nil, nil, false
			}
			names = append(names, n)
		}
	default:
		return nil, nil, false
	}
	parms := make([]reader.Dict, len(names))
	switch v := resolve(g.doc, s.Dict["DecodeParms"]).(type) {
	case reader.Dict:
		if len(parms) > 0 {
			parms[0] = v
		}
	case reader.Array:
		for i, e := range v {
			if i >= len(parms) {
				break
			}
			if pd, ok := reader.ToDict(resolve(g.doc, e)); ok {
				parms[i] = pd
			}
		}
	}
	return names, parms, true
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
	return NewGraphicsReader(doc).Page(page)
}

// Page is PageGraphics through the reader's document-wide digest cache and budget.
func (gr *GraphicsReader) Page(page int) ([]Graphic, error) {
	doc := gr.doc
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
				g.Digest, g.DigestWhy = gr.digest(s, xobjs[n])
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
