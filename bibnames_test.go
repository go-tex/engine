package engine

import (
	"os"
	"path/filepath"
	"testing"
)

// The expected strings are what BibTeX 0.99d writes to the .bbl with plain.bst
// for these author fields.
func TestBracedAuthorsMatchBibtex(t *testing.T) {
	for _, c := range []struct{ field, names, surname string }{
		{"{Qualcomm Technologies, Inc.}", "{Qualcomm Technologies, Inc.}", "{Qualcomm Technologies, Inc.}"},
		{"{Barnes and Noble, Inc.} and Smith, John", "{Barnes and Noble, Inc.} and John Smith", "{Barnes and Noble, Inc.}"},
		{"{European Space Agency}", "{European Space Agency}", "{European Space Agency}"},
	} {
		if got := formatAuthors(c.field); got != c.names {
			t.Errorf("formatAuthors(%q) = %q, want %q", c.field, got, c.names)
		}
		if got := surname(c.field); got != c.surname {
			t.Errorf("surname(%q) = %q, want %q", c.field, got, c.surname)
		}
	}
}

// A brace that closes nothing does not hide the separators after it.
func TestStrayBraceKeepsNameSeparators(t *testing.T) {
	if got, want := formatAuthors("} Knuth, Donald and Lamport, Leslie"), "Donald } Knuth and Leslie Lamport"; got != want {
		t.Errorf("formatAuthors = %q, want %q", got, want)
	}
}

// BibTeX sorts these as "barnes..., european..., zed": braces do not count.
func TestPlainSortIgnoresBraces(t *testing.T) {
	entry := func(key, author string) bibEntry {
		return bibEntry{key: key, fields: map[string]string{"author": author}}
	}
	es := []bibEntry{entry("z", "Zed, Amy"), entry("e", "{European Space Agency}"), entry("b", "Barnes, Bob")}
	sortEntriesPlain(es)
	if got := es[0].key + es[1].key + es[2].key; got != "bez" {
		t.Errorf("order = %q, want bez", got)
	}
}

// An unbalanced group from a split name closed the list and restarted its
// numbering.
func TestBracedAuthorKeepsNumbering(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	base := filepath.Join(dir, "refs")
	bib := "@misc{a, author = {{Qualcomm Technologies, Inc.}}, title = {Codec}, year = {2025}}\n" +
		"@misc{b, author = {Smith, John}, title = {Books}, year = {2026}}\n"
	if err := os.WriteFile(base+".bib", []byte(bib), 0o644); err != nil {
		t.Fatal(err)
	}
	e := runTwoPass(t, `\noindent \cite{a} \cite{b}\bibliographystyle{unsrt}\bibliography{`+base+`}`)
	if e.labels["a"] != "1" || e.labels["b"] != "2" {
		t.Fatalf("numbers = %q/%q, want 1/2", e.labels["a"], e.labels["b"])
	}
}
