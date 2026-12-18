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
func xobjPDF(t *testing.T, content string) []byte {
	t.Helper()
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Resources << /XObject << /Im1 5 0 R /Fm1 6 0 R >> >> /Contents 4 0 R >>",
		"<< /Length " + strconv.Itoa(len(content)) + " >>\nstream\n" + content + "\nendstream",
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
	if err != nil {
		t.Fatal(err)
	}
	want := []Graphic{
		{X0: 10, Y0: 20, X1: 60, Y1: 50, Kind: "image"},
		{X0: 100, Y0: 40, X1: 120, Y1: 80, Kind: "form"},
	}
	if len(gs) != len(want) {
		t.Fatalf("got %d graphics %+v, want %d (an unknown XObject name must be skipped)", len(gs), gs, len(want))
	}
	for i := range want {
		if gs[i] != want[i] {
			t.Errorf("graphic %d = %+v, want %+v", i, gs[i], want[i])
		}
	}
}
