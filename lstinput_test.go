// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseLstLineRange(t *testing.T) {
	cases := map[string][]lstRange{
		"1-40":          {{1, 40}},
		"1-4,6-7,10-14": {{1, 4}, {6, 7}, {10, 14}},
		" 3 , 5- ,-2":   {{3, 3}, {5, 0}, {1, 2}},
		"start-end,2-3": {{2, 3}},
		"":              nil,
		"x":             nil,
		"0-3":           nil,
		"12-21,30":      {{12, 21}, {30, 30}},
		"-":             {{1, 0}},
	}
	for in, want := range cases {
		if got := parseLstLineRange(in); !reflect.DeepEqual(got, want) {
			t.Errorf("parseLstLineRange(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestSelectListingLines(t *testing.T) {
	all := splitFileLines("a\nb\nc\nd\ne\nf\n")
	if len(all) != 6 {
		t.Fatalf("splitFileLines kept %d lines, want 6", len(all))
	}
	type res struct {
		lines string
		nums  []int
	}
	run := func(opts string) res {
		l, n := selectListingLines(all, parseLstOptions(opts))
		return res{strings.Join(l, ""), n}
	}
	// Two ranges, consecutive numbering across both (the listings default), starting
	// at the first selected line (firstnumber=auto of a stand-alone file).
	if got, want := run("linerange={2-3,5-6}"), (res{"bcef", []int{2, 3, 4, 5}}); !reflect.DeepEqual(got, want) {
		t.Errorf("two ranges = %v, want %v", got, want)
	}
	// consecutivenumbers=false: each line keeps its place in the file.
	if got, want := run("linerange={2-3,5-6},consecutivenumbers=false"), (res{"bcef", []int{2, 3, 5, 6}}); !reflect.DeepEqual(got, want) {
		t.Errorf("nonconsecutive = %v, want %v", got, want)
	}
	// One pass (listings.dtx 3947-3954): a range starting behind the cursor is clamped.
	if got := run("linerange={3-4,1-2}"); got.lines != "cd" {
		t.Errorf("unsorted ranges = %q, want cd", got.lines)
	}
	if got := run("linerange={1-3,2-4}"); got.lines != "abcd" {
		t.Errorf("overlapping ranges = %q, want abcd", got.lines)
	}
	// Repeated open ranges print the file once: the output is bounded by the file.
	if got := run("linerange={" + strings.Repeat("1-,", 1000) + "1-}"); got.lines != "abcdef" || len(got.nums) != 6 {
		t.Errorf("repeated open ranges = %q (%d numbers), want abcdef once", got.lines, len(got.nums))
	}
	// consecutivenumbers=false follows the source line even with firstnumber.
	if got, want := run("linerange={2-3,5-6},consecutivenumbers=false,firstnumber=42"), (res{"bcef", []int{2, 3, 5, 6}}); !reflect.DeepEqual(got, want) {
		t.Errorf("nonconsecutive+firstnumber = %v, want %v", got, want)
	}
	// A huge firstnumber is refused (numbers restart at 1), never wrapped negative.
	if got := run("linerange=1-2,firstnumber=9223372036854775807"); got.nums[0] != 1 || got.nums[1] != 2 {
		t.Errorf("huge firstnumber numbers = %v, want 1 2", got.nums)
	}
	// An empty file has no line.
	if l, _ := selectListingLines(splitFileLines(""), parseLstOptions("")); len(l) != 0 {
		t.Errorf("empty file gave %q, want nothing", l)
	}
	// An explicit firstnumber wins.
	if got, want := run("linerange=4-5,firstnumber=42"), (res{"de", []int{42, 43}}); !reflect.DeepEqual(got, want) {
		t.Errorf("firstnumber = %v, want %v", got, want)
	}
	// firstline/lastline, and an end past EOF is clamped.
	if got := run("firstline=2,lastline=3"); got.lines != "bc" {
		t.Errorf("firstline/lastline = %q, want bc", got.lines)
	}
	if got := run("firstline=5,lastline=99"); got.lines != "ef" {
		t.Errorf("lastline past EOF = %q, want ef", got.lines)
	}
	if got := run(""); got.lines != "abcdef" {
		t.Errorf("no selection = %q, want the whole file", got.lines)
	}
}

func runInputListing(t *testing.T, dir, body string) *Engine {
	t.Helper()
	t.Chdir(dir)
	e := New()
	e.LoadLaTeX()
	e.SetFont(spMock{})
	if _, err := e.Run(body); err != nil {
		t.Fatal(err)
	}
	return e
}

// The 2402.02523 shape: options with language=, linerange=a-b and firstnumber=a.
// The option list must not appear as text; the selected lines must, and the file
// name must not.
func TestLstinputlistingLinerange2402_02523(t *testing.T) {
	dir := t.TempDir()
	py := "import a\nimport b\n\ndef f():\n    return 1\n\nx = f()\n"
	if err := os.WriteFile(filepath.Join(dir, "mixed_poisson.py"), []byte(py), 0o644); err != nil {
		t.Fatal(err)
	}
	src := "\\begin{lstlisting}\n\\end{lstlisting}\n" + // lstlisting loaded
		"\\lstinputlisting[language=python,linerange=4-5,firstnumber=4]{mixed_poisson.py}\n" +
		"AFTER\n"
	e := runInputListing(t, dir, src)
	got := mvlText(e.mvl)
	for _, bad := range []string{"language", "linerange", "firstnumber", "mixed_poisson"} {
		if strings.Contains(got, bad) {
			t.Errorf("text %q leaks %q", got, bad)
		}
	}
	if want := "deff():return1AFTER"; !strings.Contains(got, want) {
		t.Errorf("text %q does not contain %q", got, want)
	}
	if strings.Contains(got, "import") {
		t.Errorf("text %q holds a line outside linerange", got)
	}
}

func TestLstinputlistingNumbersFollowFirstnumber(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "f.py"), []byte("a\nb\nc\nd\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := runInputListing(t, dir, "\\lstinputlisting[numbers=left,linerange={2-3}]{f.py}\n")
	if got, want := mvlText(e.mvl), "2b3c"; got != want {
		t.Errorf("numbered range = %q, want %q", got, want)
	}
}

// #551: a listing file is read through the same gate as \input, so an absolute
// path outside the search roots and a ../ walk read nothing.
func TestLstinputlistingRefusesOutsideRoots(t *testing.T) {
	outer := t.TempDir()
	if err := os.WriteFile(filepath.Join(outer, "secret.txt"), []byte("SECRETLINE\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	inner := filepath.Join(outer, "doc")
	if err := os.Mkdir(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{filepath.Join(outer, "secret.txt"), "../secret.txt"} {
		t.Chdir(inner)
		e := New()
		e.LoadLaTeX()
		e.SetFont(spMock{})
		e.lenient = true
		_, _ = e.Run("\\lstinputlisting{" + name + "}\n")
		if got := mvlText(e.mvl); strings.Contains(got, "SECRETLINE") {
			t.Errorf("%s was read: %q", name, got)
		}
	}
}

// A missing file is tallied (lenient) or an error (strict); an empty file argument
// and a selection past the end of the file typeset nothing and do not eat the text
// that follows.
func TestLstinputlistingMissingEmptyAndOutOfRange(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "f.py"), []byte("a\nb\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	e := New()
	e.LoadLaTeX()
	e.SetFont(spMock{})
	e.lenient = true
	if _, err := e.Run("\\lstinputlisting{nope.py}\nZ\n"); err != nil {
		t.Fatal(err)
	}
	if e.filesMissing["lstinputlisting"] != 1 {
		t.Errorf("filesMissing = %v, want one lstinputlisting", e.filesMissing)
	}

	e = New()
	e.LoadLaTeX()
	e.SetFont(spMock{})
	if _, err := e.Run("\\lstinputlisting{nope.py}\n"); err == nil {
		t.Error("strict run of a missing listing file returned no error")
	}

	for name, src := range map[string]string{
		"empty name":   "\\lstinputlisting{}\nZ\n",
		"past the end": "\\lstinputlisting[linerange=9-12]{f.py}\nZ\n",
	} {
		e = New()
		e.LoadLaTeX()
		e.SetFont(spMock{})
		if _, err := e.Run(src); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := mvlText(e.mvl); got != "Z" {
			t.Errorf("%s: text = %q, want Z", name, got)
		}
		// An empty selection must not leave a blank code line behind: only Z's line.
		if n := len(mvlBoxes(e.mvl)); n != 1 {
			t.Errorf("%s: %d line boxes, want 1 (just Z)", name, n)
		}
	}
}

// Inside a figure the body is captured as tokens before it is typeset, so the
// arguments must come from the token lists, not the character buffer — the shape
// 2402.02523 actually has (every listing is in a figure).
func TestLstinputlistingInsideFigure(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mixed_poisson.py"), []byte("a\nb\nc\nd\ne\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := "\\begin{figure}\n\\lstinputlisting[language=python,linerange={2-3,5-5},firstnumber=2]{mixed_poisson.py}\n" +
		"\\caption{CAP}\n\\end{figure}\nAFTER\n"
	e := runInputListing(t, dir, src)
	got := mvlText(e.mvl)
	for _, bad := range []string{"language", "linerange", "mixed"} {
		if strings.Contains(got, bad) {
			t.Errorf("text %q leaks %q", got, bad)
		}
	}
	if !strings.Contains(got, "bce") || !strings.Contains(got, "AFTER") {
		t.Errorf("text %q lacks the selected lines bce or AFTER", got)
	}
}

// The token-list branch of doLstinputlisting (e.lists non-empty) is reached when the
// command comes out of a macro body or a captured float: the arguments are then
// tokens, and reading the character buffer instead typesets the option text. Every
// shape below must list the chosen lines and never the option text.
func TestLstinputlistingFromTokenLists(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "f.py"), []byte("a\nb\nc\nd\ne\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string]string{
		"macro body":  "\\newcommand{\\L}{\\lstinputlisting[language=python,linerange={2-3,5-5}]{f.py}}\n\\L\nAFTER\n",
		"in a figure": "\\newcommand{\\L}{\\lstinputlisting[language=python,linerange={2-3,5-5}]{f.py}}\n\\begin{figure}\n\\L\n\\caption{CAP}\n\\end{figure}\nAFTER\n",
		"in minipage": "\\begin{minipage}{5cm}\n\\lstinputlisting[language=python,linerange={2-3,5-5}]{f.py}\n\\end{minipage}\nAFTER\n",
	} {
		e := runInputListing(t, dir, src)
		got := mvlText(e.mvl)
		for _, bad := range []string{"language", "linerange", "f.py"} {
			if strings.Contains(got, bad) {
				t.Errorf("%s: text %q leaks %q", name, got, bad)
			}
		}
		if !strings.Contains(got, "bce") || !strings.Contains(got, "AFTER") {
			t.Errorf("%s: text %q lacks the selected lines bce or AFTER", name, got)
		}
	}
}
