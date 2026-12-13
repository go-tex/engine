// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// lfChars reads the characters of a page, through rotations and boxes.
func lfChars(nodes []node, b *strings.Builder) {
	for _, n := range nodes {
		switch v := n.(type) {
		case charNode:
			b.WriteRune(rune(v.ch))
		case *boxNode:
			lfChars(v.list, b)
		case transformNode:
			lfChars(v.inner.list, b)
		}
	}
}

func lfFirstPage(t *testing.T, src string) string {
	t.Helper()
	e := New()
	e.LoadLaTeX()
	e.SetFont(spMock{})
	if _, err := e.Run(src); err != nil {
		t.Fatal(err)
	}
	pages := e.Pages()
	if len(pages) == 0 {
		t.Fatal("no page")
	}
	var b strings.Builder
	lfChars([]node{pages[0]}, &b)
	return b.String()
}

// LoadFormat run from inside \usepackage must not read the caller's input. \usepackage
// has peeked past its arguments, leaving \begin{document} on the pending lists, and
// the format's main loop typeset its argument as the word "document".
func TestLoadFormatFromUsepackageLeavesThePendingListsAlone(t *testing.T) {
	got := lfFirstPage(t, "\\documentclass{article}\n\\usepackage{apacite}\n\\begin{document}\nHELLO\n\\end{document}")
	if strings.Contains(got, "document") || !strings.Contains(got, "HELLO") {
		t.Errorf("page text %q: want HELLO and no stray \"document\"", got)
	}
}

// The format's main loop used to run past the format, pop the \input level and
// execute the rest of the preamble file — and the document — as package code, which
// is where \newtheorem lost its label.
func TestLoadFormatFromAnInputFileStopsAtItsOwnEnd(t *testing.T) {
	dir := t.TempDir()
	pre := "\\usepackage{apacite}\n\\newtheorem{lem}{Lemma}\n"
	if err := os.WriteFile(filepath.Join(dir, "zzlfpre.tex"), []byte(pre), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEXINPUTS", dir)
	got := lfFirstPage(t, "\\documentclass{article}\n\\input{zzlfpre}\n\\begin{document}\n\\begin{lem}Ceiling.\\end{lem}\n\\end{document}")
	if !strings.Contains(got, "Lemma1") || !strings.Contains(got, "Ceiling") || strings.Contains(got, "document") {
		t.Errorf("page text %q: want the numbered lemma and no stray \"document\"", got)
	}
}

// The other callers (beamer, IEEEtran, acmart) pass before and after the change, as
// measured on main: they are guards that keep it so, not reproductions of the defect.
func TestLoadFormatCallersLeaveTheDocumentAlone(t *testing.T) {
	for _, tc := range []struct{ name, pre string }{
		{"beamer as a package", "\\documentclass{article}\n\\usepackage{beamer}"},
		{"IEEEtran", "\\documentclass{IEEEtran}"},
		{"acmart", "\\documentclass{acmart}"},
	} {
		got := lfFirstPage(t, tc.pre+"\n\\begin{document}\nHELLO\n\\end{document}")
		if strings.Contains(got, "document") || !strings.Contains(got, "HELLO") {
			t.Errorf("%s: stray \"document\" in %q", tc.name, got)
		}
	}
}
