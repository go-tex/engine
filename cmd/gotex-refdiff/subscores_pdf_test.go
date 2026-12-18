// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// imagePDF is a one-page 200x100 PDF that paints one image through
// "50 0 0 30 10 20 cm".
func imagePDF() []byte {
	content := "q 50 0 0 30 10 20 cm /Im1 Do Q"
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Resources << /XObject << /Im1 5 0 R >> >> /Contents 4 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		"<< /Type /XObject /Subtype /Image /Width 1 /Height 1 /ColorSpace /DeviceGray /BitsPerComponent 8 /Length 1 >>\nstream\n\x00\nendstream",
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

// A readable PDF is annotated: its image arrives in pdftotext's coordinates.
func TestAnnotatePDFReadable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "img.pdf")
	if err := os.WriteFile(path, imagePDF(), 0o644); err != nil {
		t.Fatal(err)
	}
	pl := pdfLayout{pages: []pageDim{{w: 200, h: 100}}}
	annotatePDF(&pl, path)
	want := graphic{page: 0, x0: 10, x1: 60, y0: 50, y1: 80, id: "image:1x1"}
	if len(pl.graphics) != 1 || pl.graphics[0] != want {
		t.Errorf("graphics = %+v, want [%+v]", pl.graphics, want)
	}
}
