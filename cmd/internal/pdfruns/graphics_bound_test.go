// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package pdfruns

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"strings"
	"testing"
)

// boundPDF is a one-page PDF with len(sizes) Flate forms /F0, /F1, ... whose
// decoded streams are sizes[i] spaces; the page content is paints verbatim.
func boundPDF(t *testing.T, sizes []int, paints string) []byte {
	t.Helper()
	var res strings.Builder
	for i := range sizes {
		fmt.Fprintf(&res, " /F%d %d 0 R", i, 5+i)
	}
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Resources << /XObject <<%s >> >> /Contents 4 0 R >>", res.String()),
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(paints), paints),
	}
	for _, n := range sizes {
		var z bytes.Buffer
		w := zlib.NewWriter(&z)
		if _, err := w.Write(bytes.Repeat([]byte{' '}, n)); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		objs = append(objs, fmt.Sprintf("<< /Type /XObject /Subtype /Form /BBox [0 0 10 10] /Filter /FlateDecode /Length %d >>\nstream\n%s\nendstream", z.Len(), z.String()))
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

func boundDigests(t *testing.T, sizes []int, paints string) []string {
	t.Helper()
	doc, err := Open(boundPDF(t, sizes, paints))
	if err != nil {
		t.Fatal(err)
	}
	gs, err := PageGraphics(doc, 1)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, g := range gs {
		out = append(out, g.Digest)
	}
	return out
}

// The 4 MiB limit is exact: a form of maxFormBytes decoded bytes has a digest,
// one byte more has none.
func TestFormDigestSizeLimitIsExact(t *testing.T) {
	if maxFormBytes != 4194304 {
		t.Fatalf("maxFormBytes = %d, the test pins 4 MiB", maxFormBytes)
	}
	if d := boundDigests(t, []int{maxFormBytes}, "/F0 Do"); len(d) != 1 || d[0] == "" {
		t.Errorf("exactly %d bytes: digests %q, want one non-empty", maxFormBytes, d)
	}
	if d := boundDigests(t, []int{maxFormBytes + 1}, "/F0 Do"); len(d) != 1 || d[0] != "" {
		t.Errorf("%d bytes: digests %q, want one empty", maxFormBytes+1, d)
	}
}

// A form painted many times is decoded once per page.
func TestFormDigestIsCachedPerPage(t *testing.T) {
	const paints = 300
	wrapperHops.Store(0)
	d := boundDigests(t, []int{4000}, strings.Repeat("/F0 Do ", paints))
	if len(d) != paints {
		t.Fatalf("%d graphics, want %d", len(d), paints)
	}
	for i, x := range d {
		if x == "" || x != d[0] {
			t.Fatalf("graphic %d: digest %q, want %q for all", i, x, d[0])
		}
	}
	if h := wrapperHops.Load(); h != 1 {
		t.Errorf("%d decodes for one form painted %d times, want 1", h, paints)
	}
}

// Past the page's decode budget a form has no digest, and the budget is
// charged by what was decoded: distinct forms, not repeated paints.
func TestFormDigestPageBudget(t *testing.T) {
	old := pageDecodeBudget
	pageDecodeBudget = 10000
	t.Cleanup(func() { pageDecodeBudget = old })
	d := boundDigests(t, []int{4000, 4000, 4000}, "/F0 Do /F1 Do /F2 Do /F0 Do")
	if len(d) != 4 || d[0] == "" || d[1] == "" || d[2] != "" || d[3] != d[0] {
		t.Errorf("digests %q, want the third form (past the budget) empty and the repeat cached", d)
	}
	// A budget spent to the byte leaves nothing: the next form is refused, not
	// decoded with a limit of 0 (which could mean "no limit").
	pageDecodeBudget = 4000
	d = boundDigests(t, []int{4000, 4000}, "/F0 Do /F1 Do")
	if len(d) != 2 || d[0] == "" || d[1] != "" {
		t.Errorf("digests %q, want the form after an exhausted budget empty", d)
	}
}
