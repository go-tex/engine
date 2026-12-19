// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package pdfruns

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
)

// xobjPDF is a one-page PDF whose resources hold an image /Im1 and a form /Fm1.
func xobjPDF(t *testing.T, content string) []byte { return xobjPDFDict(t, content, "") }

// xobjPDFDict is xobjPDF with extra entries in the content stream's dictionary.
func xobjPDFDict(t *testing.T, content, extra string) []byte {
	t.Helper()
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Resources << /XObject << /Im1 5 0 R /Fm1 6 0 R >> >> /Contents 4 0 R >>",
		"<< " + extra + " /Length " + strconv.Itoa(len(content)) + " >>\nstream\n" + content + "\nendstream",
		"<< /Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceGray /BitsPerComponent 8 /Length 1 >>\nstream\n\x00\nendstream",
		"<< /Type /XObject /Subtype /Form /BBox [0 0 10 20] /Length 0 >>\nstream\n\nendstream",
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

func TestPageGraphicsBoxes(t *testing.T) {
	doc, err := Open(xobjPDF(t, "q 50 0 0 30 10 20 cm /Im1 Do Q q 2 0 0 2 100 40 cm /Fm1 Do Q /Zz Do"))
	if err != nil {
		t.Fatal(err)
	}
	gs, err := PageGraphics(doc, 1)
	// /Zz is not among the page's resources: the graphics found are returned, with
	// an error that says the list is partial (it used to be skipped uncounted).
	if err == nil || !strings.Contains(err.Error(), "could not be resolved") {
		t.Fatalf("an unresolved XObject must be reported, got err = %v", err)
	}
	want := []Graphic{
		{X0: 10, Y0: 20, X1: 60, Y1: 50, Kind: "image", ID: "image:1x1"},
		// a form has no content identity (see Graphic.ID), only a digest of its stream
		// (here the empty stream)
		{X0: 100, Y0: 40, X1: 120, Y1: 80, Kind: "form", Digest: "e3b0c44298fc1c14"},
	}
	if len(gs) != len(want) {
		t.Fatalf("got %d graphics %+v, want %d (the resolved ones come back with the error)", len(gs), gs, len(want))
	}
	for i := range want {
		if gs[i] != want[i] {
			t.Errorf("graphic %d = %+v, want %+v", i, gs[i], want[i])
		}
	}
}

// An image whose /Width or /Height cannot be read has NO identity: "image:0x0"
// would contradict every real image and break the pairing of a figure that is
// there, where "" is "unknown" and compatible.
func TestImageWithoutSizeHasNoID(t *testing.T) {
	for _, tc := range []struct{ name, from, to string }{
		{"no width", "/Width 1", "/Xidth 1"},
		{"no height", "/Height 1", "/Xeight 1"},
	} {
		b := xobjPDF(t, "q 50 0 0 30 10 20 cm /Im1 Do Q")
		s := strings.Replace(string(b), tc.from, tc.to, 1) // same length: the xref stays right
		if s == string(b) {
			t.Fatalf("%s: the test PDF has no %q", tc.name, tc.from)
		}
		doc, err := Open([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		gs, err := PageGraphics(doc, 1)
		if err != nil || len(gs) != 1 {
			t.Fatalf("%s: got %+v, %v, want one graphic", tc.name, gs, err)
		}
		if gs[0].ID != "" {
			t.Errorf("%s: ID = %q, want empty", tc.name, gs[0].ID)
		}
	}
}

// A mirrored or rotated CTM puts the first corner at neither extreme, so both
// the min and the max of the box must be taken over all four corners.
func TestPageGraphicsMirroredAndRotated(t *testing.T) {
	doc, err := Open(xobjPDF(t, "q -50 0 0 -30 60 50 cm /Im1 Do Q q 0 40 -20 0 100 10 cm /Im1 Do Q"))
	if err != nil {
		t.Fatal(err)
	}
	gs, err := PageGraphics(doc, 1)
	if err != nil {
		t.Fatal(err)
	}
	want := []Graphic{
		{X0: 10, Y0: 20, X1: 60, Y1: 50, Kind: "image", ID: "image:1x1"},
		{X0: 80, Y0: 10, X1: 100, Y1: 50, Kind: "image", ID: "image:1x1"},
	}
	if len(gs) != len(want) {
		t.Fatalf("got %+v, want %+v", gs, want)
	}
	for i := range want {
		if gs[i] != want[i] {
			t.Errorf("graphic %d = %+v, want %+v", i, gs[i], want[i])
		}
	}
}

// A page that does not exist and a content stream that does not decode are
// errors, never an empty page: an empty page would score as "no graphics".
func TestPageGraphicsErrors(t *testing.T) {
	doc, err := Open(xobjPDF(t, "q 50 0 0 30 10 20 cm /Im1 Do Q"))
	if err != nil {
		t.Fatal(err)
	}
	if gs, err := PageGraphics(doc, 7); err == nil {
		t.Errorf("page 7 of a one-page document: got %+v, nil error", gs)
	}
	bad, err := Open(xobjPDFDict(t, "this is not a flate stream", "/Filter /FlateDecode"))
	if err != nil {
		t.Fatal(err)
	}
	if gs, err := PageGraphics(bad, 1); err == nil {
		t.Errorf("undecodable stream: got %+v, nil error", gs)
	}
}
