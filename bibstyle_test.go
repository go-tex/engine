// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const styleRefsBib = `@book{zeta, author={Zoe Zeta}, title={Last Book}, publisher={Press}, year={1999}}
@book{alpha, author={Anna Alpha}, title={First Book}, publisher={Press}, year={1998}}
@book{mid, author={Mia Mid}, title={Middle Book}, publisher={Press}, year={2000}}
@book{extra, author={Eve Extra}, title={Extra Book}, publisher={Press}, year={2002}}
`

// styleDoc compiles a document that cites zeta, mid, alpha in that order and returns
// the page text; bst, when not empty, is written beside the document as style.bst.
func styleDoc(t *testing.T, style, bst, tail string) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile(filepath.Join(dir, "refs.bib"), []byte(styleRefsBib), 0o644); err != nil {
		t.Fatal(err)
	}
	if bst != "" {
		if err := os.WriteFile(filepath.Join(dir, style+".bst"), []byte(bst), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e, err := compile([]byte(`\documentclass{article}\begin{document}`+
		`Z\cite{zeta}. M\cite{mid}. A\cite{alpha}. `+
		`\bibliographystyle{`+style+`}\bibliography{refs}`+tail+`\end{document}`),
		Options{Lenient: true})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return pageChars(e)
}

// pdflatex + bibtex 0.99d (TeX Live 2025), cited zeta, mid, alpha: plain numbers
// them [3] [2] [1] (alphabetical); unsrt, ieeetr and the other styles without a SORT
// command number them [1] [2] [3] (citation order).
func TestBibliographyOrderFollowsTheStyle(t *testing.T) {
	for _, tc := range []struct{ style, want string }{
		{"plain", "Z[3].M[2].A[1]."},
		{"abbrv", "Z[3].M[2].A[1]."},
		{"unsrt", "Z[1].M[2].A[3]."},
		{"ieeetr", "Z[1].M[2].A[3]."},
		{"IEEEtran", "Z[1].M[2].A[3]."},
		{"elsarticle-num", "Z[1].M[2].A[3]."},
	} {
		if got := styleDoc(t, tc.style, "", ""); !strings.Contains(got, tc.want) {
			t.Errorf("%s: want %q in page %q", tc.style, tc.want, got)
		}
	}
}

// A .bst on the search path decides, whatever its name: a paper ships spmpsci.bst or
// icml2026.bst, and only its SORT command says whether it reorders.
func TestBibliographyOrderReadsTheBstSortCommand(t *testing.T) {
	const plainLike = "ENTRY { author }\n{}\n{}\n" +
		"FUNCTION {presort} { author empty$ { \"\" } { author #1 \"{ll}\" format.name$ purify$ } if$ 'sort.key$ := }\n" +
		"READ\nITERATE {presort}\nSORT\n"
	// unsrtnat.bst: SORT is there, but the key is a sequence number.
	const seqLike = "ENTRY { author }\n{}\n{}\nINTEGERS { seq.num }\n" +
		"FUNCTION {presort} { #1000 seq.num + int.to.str$ 'sort.key$ := seq.num #1 + 'seq.num := }\n" +
		"READ\nITERATE {presort}\nSORT\n"
	// SORT with every key empty: ties keep citation order.
	const emptyKeys = "ENTRY { author }\n{}\n{}\nREAD\nSORT\n"
	const lower = "ENTRY { author }\n{}\n{}\nREAD\nITERATE {presort}\nsort\n" +
		"FUNCTION {presort} { author #1 \"{ll}\" format.name$ 'sort.key$ := }\n"
	const oneLine = "ENTRY { author }\n{}\n{}\n" +
		"FUNCTION {presort} { author #1 \"{ll}\" format.name$ 'sort.key$ := }\n" +
		"READ ITERATE {presort} SORT\n"
	const unsorted = "ENTRY { author }\n{}\n{}\nREAD\n% SORT is only a comment\nITERATE {call.type$}\n"
	for _, tc := range []struct{ name, bst, want string }{
		{"plain-like", plainLike, "Z[3].M[2].A[1]."},
		{"seq-number key", seqLike, "Z[1].M[2].A[3]."},
		{"empty keys", emptyKeys, "Z[1].M[2].A[3]."},
		{"one line", oneLine, "Z[3].M[2].A[1]."},
		{"no SORT", unsorted, "Z[1].M[2].A[3]."},
	} {
		// "plain" is the name that would say alphabetical: the file decides.
		if got := styleDoc(t, "plain", tc.bst, ""); !strings.Contains(got, tc.want) {
			t.Errorf("%s: want %q; page %q", tc.name, tc.want, got)
		}
	}
	// A style that only the interpreter cannot read falls back to the SORT token.
	if got := styleDoc(t, "mystyle", lower, ""); !strings.Contains(got, "Z[3].M[2].A[1].") {
		t.Errorf("lowercase sort must sort; page %q", got)
	}
}

// An empty style name names no .bst, even when a file called ".bst" is there.
func TestBibliographyEmptyStyleNameSorts(t *testing.T) {
	if got := styleDoc(t, "", "ENTRY { author }\n", ""); !strings.Contains(got, "Z[3].M[2].A[1].") {
		t.Errorf("an empty style sorts as plain; page %q", got)
	}
}

// \nocite{*} after \bibliography: the cited entries first in citation order, then the
// rest in database order (BibTeX expands * to every entry not yet cited).
func TestBibliographyCitationOrderThenNociteAll(t *testing.T) {
	got := styleDoc(t, "unsrt", "", `\nocite{*}`)
	if !strings.Contains(got, "Z[1].M[2].A[3].") {
		t.Errorf("want Z[1].M[2].A[3]; page %q", got)
	}
	zi, mi, ai, ei := strings.Index(got, "LastBook"), strings.Index(got, "MiddleBook"),
		strings.Index(got, "FirstBook"), strings.Index(got, "ExtraBook")
	if !(zi >= 0 && zi < mi && mi < ai && ai < ei) {
		t.Errorf("want Last, Middle, First, Extra order; page %q", got)
	}
}

// pdflatex + bibtex, rerun: a cite above \bibliography and cites (and a \nocite)
// below it are numbered together from the whole document's entries.
func TestBibliographyNumbersCitesOnBothSidesOfIt(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile(filepath.Join(dir, "refs.bib"), []byte(styleRefsBib), 0o644); err != nil {
		t.Fatal(err)
	}
	e, err := compile([]byte(`\documentclass{article}\begin{document}`+
		`Early \cite{zeta}. \bibliographystyle{plain}\bibliography{refs}`+
		`Late \cite{alpha}. \nocite{extra}\end{document}`), Options{Lenient: true})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	got := pageChars(e)
	// Alpha 1, Extra 2, Zeta 3.
	if !strings.Contains(got, "Early[3].") || !strings.Contains(got, "Late[1].") {
		t.Errorf("want Early[3] and Late[1]; page %q", got)
	}
}

// bstHasSort reads commands as bibtex.web 3476-3578 does: case-insensitively,
// anywhere on a line, never from a comment, a string or a function body's name.
func TestBstHasSort(t *testing.T) {
	for src, want := range map[string]bool{
		"SORT\n":                             true,
		"  SORT {x}\n":                       true,
		"sort\n":                             true,
		"Sort\n":                             true,
		"READ ITERATE {presort} SORT\n":      true,
		"READ\nITERATE {presort} sort % x\n": true,
		"% SORT\n":                           false,
		"ITERATE {x}\n":                      false,
		"FUNCTION {sorted}{ \"SORT\" }":      false,
		"FUNCTION {sort}{ skip$ }":           false,
		"":                                   false,
	} {
		if got := bstHasSort(src); got != want {
			t.Errorf("bstHasSort(%q) = %v, want %v", src, got, want)
		}
	}
}
