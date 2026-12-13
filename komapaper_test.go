// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

func kpChars(nodes []node, b *strings.Builder) {
	for _, n := range nodes {
		switch v := n.(type) {
		case charNode:
			b.WriteRune(rune(v.ch))
		case *boxNode:
			kpChars(v.list, b)
		}
	}
}

// kpSheet runs a document of the given class line and reports which of the
// candidate sheets \paperwidth x \paperheight equals, read by TeX itself.
func kpSheet(t *testing.T, class string) string {
	t.Helper()
	e := New()
	e.LoadLaTeX()
	e.SetFont(spMock{})
	src := class + `
\begin{document}
\ifdim\paperwidth=210mm \ifdim\paperheight=297mm SHEETA4\fi\fi
\ifdim\paperwidth=297mm \ifdim\paperheight=210mm SHEETA4L\fi\fi
\ifdim\paperwidth=8.5in \ifdim\paperheight=11in SHEETLETTER\fi\fi
\ifdim\paperwidth=11in \ifdim\paperheight=8.5in SHEETLETTERL\fi\fi
\ifdim\paperwidth=297mm \ifdim\paperheight=420mm SHEETA3\fi\fi
\ifdim\paperwidth=148mm \ifdim\paperheight=210mm SHEETA5\fi\fi
\ifdim\paperwidth=8.5in \ifdim\paperheight=14in SHEETLEGAL\fi\fi
\ifdim\paperwidth=200mm \ifdim\paperheight=100mm SHEETCUSTOM\fi\fi
\ifdim\paperwidth=100mm \ifdim\paperheight=200mm SHEETCUSTOMP\fi\fi
\end{document}`
	if _, err := e.Run(src); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, p := range e.Pages() {
		kpChars([]node{p}, &b)
	}
	s := b.String()
	i := strings.Index(s, "SHEET")
	if i < 0 {
		return "NONE(" + s + ")"
	}
	return s[i:]
}

// KOMA paper= (scrkernel-typearea.dtx:398-549) and the old class options it aliases
// (:371-378).
func TestKomaPaperOption(t *testing.T) {
	for _, tc := range []struct{ class, want string }{
		{`\documentclass[paper=a4,11pt]{scrartcl}`, "SHEETA4"},
		{`\documentclass[paper=a4,11pt,american,pagesize,DIV=12]{scrartcl}`, "SHEETA4"},
		{`\documentclass[paper = a4]{scrartcl}`, "SHEETA4"},
		{`\documentclass[paper=A4]{scrartcl}`, "SHEETA4"}, // \iso@@paper accepts a capital series letter (:3077-3084)
		{`\documentclass[paper=a5]{scrbook}`, "SHEETA5"},
		{`\documentclass[paper=a3]{scrreprt}`, "SHEETA3"},
		{`\documentclass[paper=letter]{scrartcl}`, "SHEETLETTER"},
		{`\documentclass[paper=legal]{scrartcl}`, "SHEETLEGAL"},
		// an explicit pair is put in the orientation asked for, portrait by default
		// (\scr@setpaperorientation, :527, :3045-3051)
		{`\documentclass[paper=200mm:100mm]{scrartcl}`, "SHEETCUSTOMP"},
		{`\documentclass[paper=200mm:100mm,landscape]{scrartcl}`, "SHEETCUSTOM"},
		{`\documentclass[a4paper]{scrartcl}`, "SHEETA4"},
		{`\documentclass[paper=a4,landscape]{scrartcl}`, "SHEETA4L"},
		{`\documentclass[landscape,paper=a4]{scrartcl}`, "SHEETA4L"},
		{`\documentclass[paper=a4,paper=landscape]{scrartcl}`, "SHEETA4L"},
		{`\documentclass[paper=letter,paper=landscape,paper=portrait]{scrartcl}`, "SHEETLETTER"},
		// no paper option: \defaultpapersize is A4 (:3348, :3354), not letter
		{`\documentclass{scrartcl}`, "SHEETA4"},
		{`\documentclass[11pt]{scrreprt}`, "SHEETA4"},
		{`\documentclass{scrbook}`, "SHEETA4"},
		{`\documentclass[landscape]{scrartcl}`, "SHEETA4L"},
		{`\documentclass[portrait]{scrartcl}`, "SHEETA4"},
		// not a KOMA class: paper= is not its option (the folio "1" is on the page)
		{`\documentclass[paper=a4]{article}`, "SHEETLETTER1"},
	} {
		if got := kpSheet(t, tc.class); got != tc.want {
			t.Errorf("%s: sheet %q, want %q", tc.class, got, tc.want)
		}
	}
}

// ISO series sizes, from the zero member of each series (:257-278).
func TestKomaISOSizes(t *testing.T) {
	for _, tc := range []struct {
		v    string
		w, h int
	}{
		{"a0", 841, 1189}, {"a3", 297, 420}, {"a4", 210, 297}, {"a5", 148, 210},
		{"a6", 105, 148}, {"b0", 1000, 1414}, {"b4", 250, 353}, {"b5", 176, 250},
		{"c4", 229, 324}, {"d0", 771, 1090},
	} {
		w, h, ok := komaISO(tc.v)
		if !ok || w != tc.w || h != tc.h {
			t.Errorf("%s: %dx%d ok=%v, want %dx%d", tc.v, w, h, ok, tc.w, tc.h)
		}
	}
	for _, bad := range []string{"", "a", "a-1", "e4", "a99", "4a"} {
		if _, _, ok := komaISO(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

// TestKomaPaperKeyRefusals pins the guards of komaPaperKey and komaPaperOptions:
// a key that does not resolve is refused, and a list with no paper option gives no key.
func TestKomaPaperKeyRefusals(t *testing.T) {
	e := New()
	for _, key := range []string{"koma:bogus", "koma:0mm:5mm", "koma:5mm:0mm", "koma:-3mm:5mm", "koma:wide:5mm", "koma:5mm:tall"} {
		if w, h, ok := e.komaPaperKey(key); ok || w != 0 || h != 0 {
			t.Errorf("komaPaperKey(%q) = %d,%d,%v; want refusal", key, w, h, ok)
		}
	}
	for _, base := range []string{"bogus", "", "a4:", ":a4"} {
		if p, ok := komaBaseDims(base); ok || p != (paperSize{}) {
			t.Errorf("komaBaseDims(%q) = %v,%v; want refusal", base, p, ok)
		}
	}
	for _, base := range []string{"a4paper", "a4", "200mm:100mm", "letter"} {
		if p, ok := komaBaseDims(base); !ok || p == (paperSize{}) {
			t.Errorf("komaBaseDims(%q) = %v,%v; want a size", base, p, ok)
		}
	}
	if _, _, ok := e.komaPaperKey("koma:a4"); !ok {
		t.Errorf("komaPaperKey(koma:a4) refused")
	}
	if _, _, ok := e.komaPaperKey("koma:200mm:100mm"); !ok {
		t.Errorf("komaPaperKey(koma:200mm:100mm) refused")
	}
	for _, c := range []struct {
		opts  []string
		start string
		want  string
	}{
		// no paper stated: typearea's \defaultpapersize is A4 (:3348, :3354)
		{nil, "", "koma:a4paper"},
		{[]string{"11pt", "twoside", "paper=bogus"}, "", "koma:a4paper"},
		{[]string{"11pt"}, "letterpaper", "koma:letterpaper"},
		{[]string{"11pt"}, "koma:a3!l", "koma:a3!l"},
		{[]string{"landscape"}, "", "koma:a4paper!l"},
		{[]string{"portrait"}, "", "koma:a4paper"},
		{[]string{"paper=a4", "landscape"}, "", "koma:a4!l"},
		{[]string{"paper=a4", "landscape", "portrait"}, "", "koma:a4"},
		{[]string{"paper=a4"}, "", "koma:a4"},
		{[]string{"portrait"}, "koma:a3!l", "koma:a3"},
	} {
		if got := komaPaperOptions(c.opts, c.start); got != c.want {
			t.Errorf("komaPaperOptions(%q, %q) = %q; want %q", c.opts, c.start, got, c.want)
		}
	}
}
