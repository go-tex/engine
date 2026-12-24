// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package pdfruns

import (
	"bytes"
	"compress/lzw"
	"fmt"
	"strings"
	"testing"
)

// formsPDF is a one-page PDF painting n distinct forms, each with the given
// filter, decode parameters and raw bytes.
func formsPDF(n int, filter, parms string, raw []byte) []string {
	var res, paints strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&res, " /F%d %d 0 R", i, 5+i)
		fmt.Fprintf(&paints, "/F%d Do ", i)
	}
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Resources << /XObject <<%s >> >> /Contents 4 0 R >>", res.String()),
		streamObj("", paints.String()),
	}
	dict := "/Type /XObject /Subtype /Form /BBox [0 0 10 10]"
	if filter != "" {
		dict += " /Filter " + filter
	}
	if parms != "" {
		dict += " /DecodeParms " + parms
	}
	for i := 0; i < n; i++ {
		objs = append(objs, streamObj(dict, string(raw)))
	}
	return objs
}

func lzwBytes(t *testing.T, b []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	w := lzw.NewWriter(&out, lzw.MSB, 8)
	if _, err := w.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// runLengthBytes encodes n copies of one byte as runs of 128 (EOD 128).
func runLengthBytes(n int) []byte {
	var out []byte
	for ; n >= 128; n -= 128 {
		out = append(out, 129, ' ') // 257-129 = 128 copies
	}
	if n > 0 {
		out = append(out, byte(257-n), ' ')
	}
	return append(out, 128)
}

// TestEveryFilterIsChargedByTheSameRule is the table the review asked for: one
// document of distinct forms per (filter, outcome), and the number of forms the
// reader decodes before its budget is spent. The rule is closed by default: a
// stage that ran clean is charged what it produced, every other outcome is
// charged the whole limit, so a document of any such forms buys at most
// docDecodeBudget/maxFormBytes decodes.
func TestEveryFilterIsChargedByTheSameRule(t *testing.T) {
	spent := docDecodeBudget / maxFormBytes
	over := maxFormBytes + 1
	small := bytes.Repeat([]byte{' '}, 64)
	garbage := bytes.Repeat([]byte{0xFF, 0x00, 0x13, 0x77}, 16)
	forms := spent + 4

	type outcome struct {
		kind  string
		parms string
		raw   []byte
		n     int // forms in the document
		want  int // decodes
	}
	type fil struct {
		name string
		outs []outcome
	}
	// zlib of a stream past the limit: the reader also tries bare deflate on it and
	// keeps the longest output, which is a few bytes — the review's second PDF.
	bigZlib := zlibBytes(t, bytes.Repeat([]byte{' '}, over))
	cc := func(cols int) string { return fmt.Sprintf("<< /K -1 /Columns %d >>", cols) }
	table := []fil{
		{"/FlateDecode", []outcome{
			{"clean", "", zlibBytes(t, small), forms, forms},
			{"corrupt", "", garbage, forms, spent},
			{"oversized", "", bigZlib, forms, spent},
		}},
		{"/LZWDecode", []outcome{
			{"clean", "", lzwBytes(t, small), forms, forms},
			{"corrupt", "", garbage, forms, spent},
			{"oversized", "", lzwBytes(t, bytes.Repeat([]byte{' '}, over)), forms, spent},
		}},
		{"/RunLengthDecode", []outcome{
			{"clean", "", runLengthBytes(64), forms, forms},
			{"corrupt", "", []byte{200, 1, 2}, forms, spent},
			{"oversized", "", runLengthBytes(over), forms, spent},
		}},
		{"/ASCIIHexDecode", []outcome{
			{"clean", "", []byte("48656C6C6F>"), forms, forms},
			{"corrupt", "", []byte("zz not hex"), forms, spent},
			{"oversized", "", append(bytes.Repeat([]byte("20"), over), '>'), spent + 1, spent},
		}},
		{"/ASCII85Decode", []outcome{
			{"clean", "", []byte("87cURD]i,\"Ebo80~>"), forms, forms},
			{"corrupt", "", []byte("vvvvv~>"), forms, spent},
			{"oversized", "", append(bytes.Repeat([]byte("z"), over/4+1), []byte("~>")...), forms, spent},
		}},
		{"/CCITTFaxDecode", []outcome{
			{"clean", "<< /K -1 /Columns 8 /Rows 1 >>", []byte{0x80, 0x08, 0x01}, forms, forms},
			// The reader decodes noise at 8 columns to a few bytes and calls it clean;
			// a /Rows the data cannot fill is an error.
			{"corrupt", "<< /K -1 /Columns 8 /Rows 1000000000 >>", garbage, forms, spent},
			// The review's first PDF: 75 bytes of 0xFF at 65,536 columns.
			{"oversized", cc(65536), bytes.Repeat([]byte{0xFF}, 75), forms, spent},
		}},
		// The image filters are not run by the reader: it stops at them and the
		// form is read as the encoded bytes it was given. Their work is the raw bytes,
		// which the budget is charged for.
		{"/DCTDecode", []outcome{
			{"clean", "", small, forms, forms},
			{"corrupt", "", garbage, forms, forms},
			{"oversized", "", bytes.Repeat([]byte{' '}, over), spent + 1, spent},
		}},
		{"/JBIG2Decode", []outcome{
			{"clean", "", small, forms, forms},
			{"corrupt", "", garbage, forms, forms},
			{"oversized", "", bytes.Repeat([]byte{' '}, over), spent + 1, spent},
		}},
		{"/JPXDecode", []outcome{
			{"clean", "", small, forms, forms},
			{"corrupt", "", garbage, forms, forms},
			{"oversized", "", bytes.Repeat([]byte{' '}, over), spent + 1, spent},
		}},
		{"/NoSuchDecode", []outcome{
			{"clean", "", small, forms, spent},
			{"corrupt", "", garbage, forms, spent},
			{"oversized", "", bytes.Repeat([]byte{' '}, over), spent + 1, spent},
		}},
	}
	for _, f := range table {
		for _, o := range f.outs {
			t.Run(strings.TrimPrefix(f.name, "/")+"/"+o.kind, func(t *testing.T) {
				gr, pages := readAll(t, formsPDF(o.n, f.name, o.parms, o.raw), 1)
				if len(pages[0]) != o.n {
					t.Fatalf("%d graphics, want %d", len(pages[0]), o.n)
				}
				if gr.decodes != o.want {
					t.Errorf("%d decodes of %d forms, want %d (charged %d bytes)", gr.decodes, o.n, o.want, gr.charged)
				}
			})
		}
	}
}

// A chain is charged at every stage that ran clean: three Flate layers each
// inflate, and the budget sees all three outputs, not the last alone.
func TestEveryCleanStageOfAChainIsCharged(t *testing.T) {
	const n = 1 << 20
	l1 := zlibBytes(t, bytes.Repeat([]byte{' '}, n))
	l2 := zlibBytes(t, l1)
	l3 := zlibBytes(t, l2)
	wrapperHops.Store(0)
	gr, _ := readAll(t, formsPDF(1, "[/FlateDecode /FlateDecode /FlateDecode]", "", l3), 1)
	// Each stage is charged the larger of what it was handed (scanned) and what it
	// produced.
	if want := max(len(l2), len(l3)) + max(len(l1), len(l2)) + n; gr.charged != want {
		t.Errorf("charged %d, want %d: the output of each of the three stages", gr.charged, want)
	}
}
