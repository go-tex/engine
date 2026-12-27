package engine

import (
	"os"
	"testing"
)

// The expected strings are what BibTeX 0.99d writes to the .bbl with unsrt.bst
// for these author fields.
func TestAuthorsMatchBibtex(t *testing.T) {
	for _, c := range []struct{ field, want string }{
		{"{Qualcomm Technologies, Inc.}", "{Qualcomm Technologies, Inc.}"},
		{"{Barnes and Noble, Inc.} and Smith, John", "{Barnes and Noble, Inc.} and John Smith"},
		{"{Alpha {Beta, Gamma} Delta}", "{Alpha {Beta, Gamma} Delta}"},
		{"{Rock {and} Roll, Inc.} and Smith, John", "{Rock {and} Roll, Inc.} and John Smith"},
		{"{A {B and C} D}", "{A {B and C} D}"},
		{`Kurt G{\"o}del and G{\"o}del, Kurt`, `Kurt G{\"o}del and Kurt G{\"o}del`},
		{`{\'E}cole, Jean`, `Jean {\'E}cole`},
		{"{Company, Inc.}, Jr, First", "First {Company, Inc.}, Jr"},
		{"Ford, Jr., Henry", "Henry Ford, Jr."},
		{"{von Last}, First", "First {von Last}"},
		{"Smith, John and others", "John Smith et~al."},
		{"Smith, John and Doe, Jane and others", "John Smith, Jane Doe, et~al."},
		{"others", "others"},
		{"Smith, John and {others}", "John Smith and {others}"},
		{"Smith, John AND Doe, Jane", "John Smith and Jane Doe"},
	} {
		if got := formatAuthors(c.field); got != c.want {
			t.Errorf("formatAuthors(%q) = %q, want %q", c.field, got, c.want)
		}
	}
}

// One period follows the names, as add.period$ leaves it.
func TestAuthorsEndWithOnePeriod(t *testing.T) {
	for author, want := range map[string]string{
		"Smith, John and others": "John Smith et~al. T.",
		"Ford, Jr., Henry":       "Henry Ford, Jr. T.",
		// add.period$ looks past the closing braces for '.', '?' or '!'.
		"{Alpha, A.}":        "{Alpha, A.} T.",
		"{{Acme Inc.}}":      "{{Acme Inc.}} T.",
		"Beta, Bob and {C.}": "Bob Beta and {C.} T.",
		"{Who, Me?}":         "{Who, Me?} T.",
		"{Yahoo!}":           "{Yahoo!} T.",
		"{Acme} Ltd":         "{Acme} Ltd. T.",
	} {
		b := bibEntry{typ: "misc", fields: map[string]string{"author": author, "title": "T"}}
		if got := formatEntry(b); got != want {
			t.Errorf("formatEntry(%q) = %q, want %q", author, got, want)
		}
	}
}

// The rule is the same after every part, as plain.bst calls add.period$ at
// each block.
func TestEveryPartEndsAsAddPeriodLeavesIt(t *testing.T) {
	for title, want := range map[string]string{
		"Really?":         "Ed Echo. Really? H.",
		"Stop!":           "Ed Echo. Stop! H.",
		"{Braced title.}": "Ed Echo. {Braced title.} H.",
		"Plain":           "Ed Echo. Plain. H.",
		`\emph{Why?}`:     `Ed Echo. \emph{Why?} H.`,
	} {
		b := bibEntry{typ: "misc", fields: map[string]string{"author": "Echo, Ed", "title": title, "howpublished": "H"}}
		if got := formatEntry(b); got != want {
			t.Errorf("formatEntry(%q) = %q, want %q", title, got, want)
		}
	}
}

// The last part, here the only one, is ended by the same rule.
func TestTheLastPartEndsAsAddPeriodLeavesIt(t *testing.T) {
	for title, want := range map[string]string{
		"Really?": "Really?",
		"Stop!":   "Stop!",
		"Done.":   "Done.",
		"{Done.}": "{Done.}",
		"{Why?}":  "{Why?}",
		"{Stop!}": "{Stop!}",
		"Plain":   "Plain.",
		"{Plain}": "{Plain}.",
	} {
		b := bibEntry{typ: "misc", fields: map[string]string{"title": title}}
		if got := formatEntry(b); got != want {
			t.Errorf("formatEntry(%q) = %q, want %q", title, got, want)
		}
	}
}

// add.period$ adds nothing to the null string (bibtex.web, x_add_period).
func TestAnEntryWithNothingToPrintIsEmpty(t *testing.T) {
	for _, typ := range []string{"misc", "article", "book"} {
		b := bibEntry{typ: typ, fields: map[string]string{"title": "  "}}
		if got := formatEntry(b); got != "" {
			t.Errorf("formatEntry(%s) = %q, want empty", typ, got)
		}
	}
}

// A comma with nothing on one side of it adds no separator of its own.
func TestNameWithEmptyParts(t *testing.T) {
	for in, want := range map[string]string{
		"Last, Jr,":        "Last, Jr",
		"Last,, First":     "First Last",
		"Ford, Jr., Henry": "Henry Ford, Jr.",
		"Ford, Jr.,":       "Ford, Jr.",
		"Last, First":      "First Last",
		"Last,":            "Last",
	} {
		if got := formatName(in); got != want {
			t.Errorf("formatName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBracedSurname(t *testing.T) {
	for _, field := range []string{
		"{European Space Agency}",
		"{Qualcomm Technologies, Inc.}",
	} {
		if got := surname(field); got != field {
			t.Errorf("surname(%q) = %q, want it whole", field, got)
		}
	}
	if got := surname("{Barnes and Noble, Inc.} and Smith, John"); got != "{Barnes and Noble, Inc.}" {
		t.Errorf("surname = %q", got)
	}
}

// White space that is not ASCII still separates words.
func TestUnicodeSpaceStillSeparates(t *testing.T) {
	if got := surname("Jean\u00a0Dupont"); got != "Dupont" {
		t.Errorf("surname = %q, want Dupont", got)
	}
}

// A brace that closes nothing does not hide the separators after it.
func TestStrayBraceKeepsNameSeparators(t *testing.T) {
	if got, want := formatAuthors("} Knuth, Donald and Lamport, Leslie"), "Donald } Knuth and Leslie Lamport"; got != want {
		t.Errorf("formatAuthors = %q, want %q", got, want)
	}
}

// BibTeX sorts these as "barnes", "european", "zed": braces do not count.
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
func TestBracedAuthorKeepsBalance(t *testing.T) {
	// A bare name, as a document writes it: a Windows temporary path holds
	// backslashes and "~", which TeX reads as its own.
	t.Chdir(t.TempDir())
	base := "refs"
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
