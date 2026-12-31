// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A command made by \newmintinline or \newmint already holds its language
// (minted.sty 1915-1930 and 1872-1887): it reads [options] and the code only.
func TestDerivedMintCommandsReadNoLanguage(t *testing.T) {
	for name, src := range map[string]string{
		"braces":                  `\newmintinline{jl}{}AA \jlinline{code} BB`,
		"delimiters":              `\newmintinline{jl}{}AA \jlinline|code| BB`,
		"options and braces":      `\newmintinline{jl}{}AA \jlinline[breaklines]{code} BB`,
		"options and delimiters":  `\newmintinline{jl}{}AA \jlinline[breaklines]|code| BB`,
		"default options":         `\newmintinline{jl}{fontsize=\small}AA \jlinline{code} BB`,
		"chosen name":             `\newmintinline[code]{julia}{}AA \code{code} BB`,
		"newmint braces":          `\newmint{jl}{}AA \jl{code} BB`,
		"newmint options":         `\newmint{jl}{}AA \jl[linenos]|code| BB`,
		"newmint chosen name":     `\newmint[snip]{julia}{}AA \snip{code} BB`,
		"mintinline braces":       `AA \mintinline{julia}{code} BB`,
		"mintinline delimiters":   `AA \mintinline{julia}|code| BB`,
		"mintinline with options": `AA \mintinline[breaklines]{julia}{code} BB`,
		"mint with options":       `AA \mint[linenos]{julia}|code| BB`,
	} {
		t.Run(name, func(t *testing.T) {
			e := runInputListing(t, t.TempDir(), src+`\par`)
			if got, want := mvlText(e.mvl), "AAcodeBB"; got != want {
				t.Errorf("text = %q, want %q", got, want)
			}
		})
	}
}

func mintedDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "prog.jl"), []byte("aa\nbb\ncc\ndd\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// \inputminted[options]{language}{file} typesets the file (minted.sty 1797-1843).
func TestInputmintedTypesetsTheFile(t *testing.T) {
	for name, c := range map[string]struct{ src, want string }{
		"whole file":       {`\inputminted{julia}{prog.jl}`, "aabbccddEND"},
		"line numbers":     {`\inputminted[linenos]{julia}{prog.jl}`, "1aa2bb3cc4ddEND"},
		"a range":          {`\inputminted[firstline=2,lastline=3]{julia}{prog.jl}`, "bbccEND"},
		"inside a macro":   {`\long\def\wrap#1{#1}\wrap{\inputminted{julia}{prog.jl}}`, "aabbccddEND"},
		"options in macro": {`\long\def\wrap#1{#1}\wrap{\inputminted[firstline=4]{julia}{prog.jl}}`, "ddEND"},
		"in a figure":      {"\\begin{figure}\n\\inputminted{julia}{prog.jl}\n\\end{figure}\n", "aabbccddEND"},
		"a macro in name":  {`\def\stem{prog}\long\def\wrap#1{#1}\wrap{\inputminted{julia}{\stem.jl}}`, "aabbccddEND"},
		"no file named":    {`\inputminted{julia}{}`, "END"},
	} {
		t.Run(name, func(t *testing.T) {
			e := runInputListing(t, mintedDir(t), c.src+" END\\par")
			got := mvlText(e.mvl)
			if got != c.want {
				t.Errorf("text = %q, want %q", got, c.want)
			}
			if len(e.filesMissing) != 0 {
				t.Errorf("files missing = %v, want none", e.filesMissing)
			}
		})
	}
}

// A file the document may not read is held to the same policy as
// \lstinputlisting: an absolute path outside the roots and a ../ walk are refused.
// A file that is not there fails the same way. Either is tallied under the
// command's own name when the run is lenient, and stops a strict one.
func TestInputmintedRefusesOutsideRoots(t *testing.T) {
	outer := t.TempDir()
	secret := filepath.Join(outer, "secret.txt")
	if err := os.WriteFile(secret, []byte("SECRETLINE\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	inner := filepath.Join(outer, "doc")
	if err := os.Mkdir(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{secret, "../secret.txt", "absent.txt"} {
		for form, src := range map[string]string{
			"raw":    `\inputminted{text}{` + name + `} END\par`,
			"tokens": `\long\def\wrap#1{#1}\wrap{\inputminted{text}{` + name + `}} END\par`,
		} {
			t.Chdir(inner)
			e := New()
			e.LoadLaTeX()
			e.SetFont(spMock{})
			e.lenient = true
			if _, err := e.Run(src); err != nil {
				t.Fatalf("%s %s: %v", form, name, err)
			}
			if got := mvlText(e.mvl); got != "END" {
				t.Errorf("%s %s: text = %q, want END only", form, name, got)
			}
			if e.filesMissing["inputminted"] != 1 {
				t.Errorf("%s %s: files missing = %v, want one inputminted", form, name, e.filesMissing)
			}

			strict := New()
			strict.LoadLaTeX()
			strict.SetFont(spMock{})
			_, err := strict.Run(src)
			if err == nil || !strings.Contains(err.Error(), "listing file not found") {
				t.Errorf("%s %s: strict error = %v, want a refusal", form, name, err)
			}
			if got := mvlText(strict.mvl); strings.Contains(got, "SECRETLINE") {
				t.Errorf("%s %s was read: %q", form, name, got)
			}
		}
	}
}
