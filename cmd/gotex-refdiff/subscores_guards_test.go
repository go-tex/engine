// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-tex/engine/cmd/internal/pdfruns"
)

func TestCaptionStart(t *testing.T) {
	w := func(text string, page int, ls bool) wordBox { return wordBox{text: text, page: page, lineStart: ls} }
	cases := []struct {
		name string
		ws   []wordBox
		want bool
	}{
		{"figure colon", []wordBox{w("Figure", 0, true), w("3:", 0, false)}, true},
		{"fig dot, dotted number", []wordBox{w("Fig.", 0, true), w("3.", 0, false)}, true},
		{"table lower case", []wordBox{w("table", 0, true), w("12.", 0, false)}, true},
		{"mid-line mention", []wordBox{w("Figure", 0, false), w("3:", 0, false)}, false},
		{"last word of the stream", []wordBox{w("Figure", 0, true)}, false},
		{"number on the next page", []wordBox{w("Figure", 0, true), w("3:", 1, false)}, false},
		{"no punctuation", []wordBox{w("Figure", 0, true), w("3", 0, false)}, false},
		{"not a number", []wordBox{w("Figure", 0, true), w("shows:", 0, false)}, false},
		{"punctuation before the digit", []wordBox{w("Figure", 0, true), w(":3.", 0, false)}, false},
		{"empty token", []wordBox{w("Figure", 0, true), w("", 0, false)}, false},
		{"other word", []wordBox{w("Section", 0, true), w("3.", 0, false)}, false},
	}
	for _, c := range cases {
		if got := captionStart(c.ws, 0); got != c.want {
			t.Errorf("%s: captionStart = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestFontAtNoRun(t *testing.T) {
	w := wordBox{text: "x", xMin: 100, xMax: 130, yMin: 100, yMax: 110}
	runs := []pdfruns.Run{
		{X: 100, Y: 600, W: 30, Font: "FAR", Size: 9},   // baseline 100 pt below the word
		{X: 400, Y: 692, W: 30, Font: "RIGHT", Size: 9}, // same line, elsewhere
	}
	if f, s := fontAt(runs, 800, w); f != "" || s != 0 {
		t.Errorf("fontAt = %q %v, want no font", f, s)
	}
	runs = append(runs, pdfruns.Run{X: 100, Y: 692, W: 30, Font: "HERE", Size: 9})
	if f, s := fontAt(runs, 800, w); f != "HERE" || s != 9 {
		t.Errorf("fontAt = %q %v, want HERE 9", f, s)
	}
}

func TestAnnotatePDFUnreadable(t *testing.T) {
	pl := pdfLayout{pages: []pageDim{{w: 600, h: 800}}, words: []wordBox{{text: "a", xMin: 1, xMax: 9, yMin: 1, yMax: 9}}}
	annotatePDF(&pl, filepath.Join(t.TempDir(), "missing.pdf"))
	bad := filepath.Join(t.TempDir(), "bad.pdf")
	if err := os.WriteFile(bad, []byte("not a pdf"), 0o644); err != nil {
		t.Fatal(err)
	}
	annotatePDF(&pl, bad)
	if pl.words[0].font != "" || len(pl.graphics) != 0 {
		t.Errorf("an unreadable PDF must leave the layout un-annotated, got %+v", pl)
	}
}

// A report with no scored paper prints nothing: no header over an empty table.
func TestReportSubscoresRows(t *testing.T) {
	var sb strings.Builder
	reportSubscores(nil, &sb)
	reportSubscores([]layoutResult{{id: "x", status: statusGotexFailed}}, &sb)
	if sb.Len() != 0 {
		t.Errorf("nothing scored, yet the report wrote %q", sb.String())
	}
	s := subsOf(subDoc(), nil, nil)
	reportSubscores([]layoutResult{{id: "2601.00001", status: statusOK, score: layoutScore{sub: s}}}, &sb)
	out := sb.String()
	for _, want := range []string{"content", "2601.00001", "mean", "1.000"} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
}
