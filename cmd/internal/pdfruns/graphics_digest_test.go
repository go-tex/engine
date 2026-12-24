// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package pdfruns

import (
	"fmt"
	"strings"
	"testing"
)

// formSpec is one form XObject: its content and the object number its /X names
// (0 for none).
type formSpec struct {
	content string
	x       int
}

// digestPDF is a one-page PDF whose page paints /W = object 5, the first of forms
// (objects 5, 6, ...). A form with x != 0 has /Resources << /XObject << /X x 0 R >> >>.
// Object numbers beyond the forms are not defined, so a form may point at an image
// by giving imageAt.
func digestPDF(forms []formSpec, imageAt int, undecodable ...int) []byte {
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Resources << /XObject << /W 5 0 R >> >> /Contents 4 0 R >>",
	}
	page := "q 10 0 0 10 0 0 cm /W Do Q"
	objs = append(objs, fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(page), page))
	for i, f := range forms {
		res := ""
		for _, u := range undecodable {
			if u == i {
				// Not a zlib stream: the form cannot be decoded.
				res += " /Filter /FlateDecode"
			}
		}
		if f.x > 0 {
			res = fmt.Sprintf(" /Resources << /XObject << /X %d 0 R >> >>", f.x)
		}
		if f.x < 0 {
			// The empty name, to tell a Do with no name from a Do of "".
			res = fmt.Sprintf(" /Resources << /XObject << / %d 0 R >> >>", -f.x)
		}
		objs = append(objs, fmt.Sprintf("<< /Type /XObject /Subtype /Form /BBox [0 0 10 10]%s /Length %d >>\nstream\n%s\nendstream", res, len(f.content), f.content))
	}
	if imageAt != 0 {
		for len(objs) < imageAt-1 {
			objs = append(objs, "null")
		}
		objs = append(objs, "<< /Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceGray /BitsPerComponent 8 /Length 1 >>\nstream\n\x00\nendstream")
	}
	var sb strings.Builder
	sb.WriteString("%PDF-1.4\n")
	offs := make([]int, len(objs))
	for i, o := range objs {
		offs[i] = sb.Len()
		fmt.Fprintf(&sb, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := sb.Len()
	fmt.Fprintf(&sb, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offs {
		fmt.Fprintf(&sb, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&sb, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return []byte(sb.String())
}

func digestOf(t *testing.T, forms []formSpec, imageAt int) string {
	t.Helper()
	doc, err := Open(digestPDF(forms, imageAt))
	if err != nil {
		t.Fatal(err)
	}
	gs, err := PageGraphics(doc, 1)
	if err != nil || len(gs) != 1 {
		t.Fatalf("got %+v, %v, want one graphic", gs, err)
	}
	return gs[0].Digest
}

const figure = "0 0 5 5 re f"

// The same figure, drawn directly and drawn through wrappers, has the same
// digest; a different figure has another.
func TestFormDigestFollowsWrappers(t *testing.T) {
	direct := digestOf(t, []formSpec{{figure, 0}}, 0)
	if direct == "" {
		t.Fatal("a plain form must have a digest")
	}
	wrapped := digestOf(t, []formSpec{{"q 1 0 0 1 2 3 cm /X Do Q", 6}, {figure, 0}}, 0)
	if wrapped != direct {
		t.Errorf("one wrapper: digest %q, want the figure's %q", wrapped, direct)
	}
	twice := digestOf(t, []formSpec{{"q /X Do Q", 6}, {"q 2 0 0 2 0 0 cm /X Do Q", 7}, {figure, 0}}, 0)
	if twice != direct {
		t.Errorf("two wrappers: digest %q, want %q", twice, direct)
	}
	if other := digestOf(t, []formSpec{{"0 0 6 6 re f", 0}}, 0); other == direct {
		t.Error("two different figures must not share a digest")
	}
}

// A stream that does more than q/cm/Do/Q, or that draws two things, is a figure,
// not a wrapper: it is hashed as it is.
func TestFormDigestNonWrapperIsHashedItself(t *testing.T) {
	inner := digestOf(t, []formSpec{{figure, 0}}, 0)
	for name, content := range map[string]string{
		"paints too":   "0 0 1 1 re f q /X Do Q",
		"two Do":       "q /X Do /X Do Q",
		"long":         "q /X Do Q" + strings.Repeat(" ", maxWrapperBytes),
		"no operators": "",
		"unparsable":   "q /X Do Q (unterminated",
	} {
		got := digestOf(t, []formSpec{{content, 6}, {figure, 0}}, 0)
		if got == "" || got == inner {
			t.Errorf("%s: digest %q, want the form's own (not empty, not the target's %q)", name, got, inner)
		}
	}
}

// A wrapper of an image, or of a name its resources do not hold, has no digest.
func TestFormDigestUnreadableChainIsEmpty(t *testing.T) {
	if got := digestOf(t, []formSpec{{"q /X Do Q", 6}}, 6); got != "" {
		t.Errorf("wrapper of an image: digest %q, want empty", got)
	}
	// With no resources to name its target it is not a wrapper, only a figure.
	if got := digestOf(t, []formSpec{{"q /X Do Q", 0}}, 0); got == "" {
		t.Error("a form with an unresolvable Do is hashed as it is")
	}
}

// A Do whose operand is not a name draws nothing nameable: the form is a figure,
// even when its resources hold an XObject under the empty name.
func TestFormDigestDoWithoutNameIsNotFollowed(t *testing.T) {
	inner := digestOf(t, []formSpec{{figure, 0}}, 0)
	got := digestOf(t, []formSpec{{"q 5 Do Q", -6}, {figure, 0}}, 0)
	if got == "" || got == inner {
		t.Errorf("digest %q, want the form's own (not empty, not the target's %q)", got, inner)
	}
	if follows := digestOf(t, []formSpec{{"q / Do Q", -6}, {figure, 0}}, 0); follows != inner {
		t.Errorf("a Do of the empty name is a name: digest %q, want %q", follows, inner)
	}
}

// A wrapper whose target is not a stream, and a form that cannot be decoded
// (alone or as the target of a wrapper), have no digest: nothing is hashed that
// was not read.
func TestFormDigestRefusesWhatItCannotRead(t *testing.T) {
	// Object 6 is null, so the target is not a stream.
	if got := digestOf(t, []formSpec{{"q /X Do Q", 6}}, 7); got != "" {
		t.Errorf("wrapper of a non-stream: digest %q, want empty", got)
	}
	doc, err := Open(digestPDF([]formSpec{{figure, 0}}, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	gs, err := PageGraphics(doc, 1)
	if err != nil || len(gs) != 1 {
		t.Fatalf("got %+v, %v", gs, err)
	}
	if gs[0].Digest != "" {
		t.Errorf("undecodable form: digest %q, want empty", gs[0].Digest)
	}
	doc, err = Open(digestPDF([]formSpec{{"q /X Do Q", 6}, {figure, 0}}, 0, 1))
	if err != nil {
		t.Fatal(err)
	}
	if gs, err = PageGraphics(doc, 1); err != nil || len(gs) != 1 || gs[0].Digest != "" {
		t.Errorf("wrapper of an undecodable form: got %+v, %v, want an empty digest", gs, err)
	}
}

// The depth bound: a chain longer than maxWrapperDepth stops at the bound (hops
// counts the forms read), it does not walk the whole chain.
func TestFormDigestDepthIsBounded(t *testing.T) {
	const n = 40
	var forms []formSpec
	for i := 0; i < n; i++ {
		forms = append(forms, formSpec{"q /X Do Q", 6 + i})
	}
	forms = append(forms, formSpec{figure, 0})
	doc, err := Open(digestPDF(forms, 0))
	if err != nil {
		t.Fatal(err)
	}
	wrapperHops.Store(0)
	gs, err := PageGraphics(doc, 1)
	if err != nil || len(gs) != 1 {
		t.Fatalf("got %+v, %v", gs, err)
	}
	if gs[0].Digest != "" {
		t.Errorf("a chain of %d wrappers: digest %q, want empty", n, gs[0].Digest)
	}
	if h := wrapperHops.Load(); h > int64(maxWrapperDepth)+1 {
		t.Errorf("read %d forms, want at most %d", h, maxWrapperDepth+1)
	}
	// Within the bound the same chain shape does have a digest.
	if got := digestOf(t, []formSpec{{"q /X Do Q", 6}, {figure, 0}}, 0); got == "" {
		t.Error("a short chain must have a digest")
	}
}

// The cycle refusal: a form that draws itself, or two that draw each other, ends
// at the repeat even when the depth bound is far away.
func TestFormDigestRefusesCycles(t *testing.T) {
	saved := maxWrapperDepth
	maxWrapperDepth = 1000
	defer func() { maxWrapperDepth = saved }()
	for name, forms := range map[string][]formSpec{
		"self": {{"q /X Do Q", 5}},
		"pair": {{"q /X Do Q", 6}, {"q /X Do Q", 5}},
	} {
		doc, err := Open(digestPDF(forms, 0))
		if err != nil {
			t.Fatal(err)
		}
		wrapperHops.Store(0)
		gs, err := PageGraphics(doc, 1)
		if err != nil || len(gs) != 1 {
			t.Fatalf("%s: got %+v, %v", name, gs, err)
		}
		if gs[0].Digest != "" {
			t.Errorf("%s: digest %q, want empty", name, gs[0].Digest)
		}
		if h := wrapperHops.Load(); h > 3 {
			t.Errorf("%s: read %d forms, the cycle must stop at the repeat (<= 3)", name, h)
		}
	}
}
