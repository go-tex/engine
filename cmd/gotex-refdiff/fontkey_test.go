// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mapEntry is one line of a Latin Modern dvips map: the TeX font name and the
// PostScript name pdfTeX/gotex write as BaseFont.
type mapEntry struct{ tex, ps string }

// readMap parses a dvips .map file from testdata (TeX Live
// fonts/map/dvips/lm/<name>): the first two fields of every non-comment line.
func readMap(t *testing.T, name string) []mapEntry {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	var out []mapEntry
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 || strings.HasPrefix(f[0], "%") {
			continue
		}
		out = append(out, mapEntry{f[0], f[1]})
	}
	if len(out) == 0 {
		t.Fatalf("%s: no entry parsed", name)
	}
	return out
}

// lmToCM is the Computer Modern name a Latin Modern TeX name stands for, by the
// letters after "lm" with the design size dropped: LM renamed the shape letters
// (lmri is cmti, lmro is cmsl, lmtto is cmsltt, lmtti is cmitt), everything else
// keeps them. A letter group with no Computer Modern face is absent.
var lmToCM = map[string]string{
	"r": "r", "bx": "bx", "b": "b", "bo": "bsl",
	"ri": "ti", "ro": "sl", "bxo": "bxsl", "bxi": "bxti",
	"csc": "csc", "u": "u", "dunh": "dunh",
	"tt": "tt", "tto": "sltt", "tti": "itt", "tcsc": "tcsc",
	"ss": "ss", "sso": "ssi", "ssbx": "ssbx", "ssdc": "ssdc", "ssq": "ssq",
	"mi": "mi", "mib": "mib", "sy": "sy", "bsy": "bsy", "ex": "ex",
}

// TestFontKeyCoversLatinModernMaps: every PostScript name in the Latin Modern
// maps has a key of its own (not the raw-name fallback), and where the map's TeX
// name has a Computer Modern twin the two keys are equal. The maps are the
// authority on which names exist; the table above only pairs shape letters.
func TestFontKeyCoversLatinModernMaps(t *testing.T) {
	var entries []mapEntry
	for _, m := range []string{"lm-ec.map", "lm-math.map"} {
		for _, e := range readMap(t, m) {
			e.tex = strings.TrimPrefix(e.tex, "ec-")
			entries = append(entries, e)
		}
	}
	twins := 0
	for _, e := range entries {
		if fontKey(e.ps) == strings.ToLower(e.ps) {
			t.Errorf("%s (TeX %s): no key, fell back to the raw name", e.ps, e.tex)
			continue
		}
		letters := trimDigits(strings.TrimPrefix(e.tex, "lm"))
		cm, ok := lmToCM[letters]
		if !ok {
			continue // a face Computer Modern does not have (Light, Proportional, Quote...)
		}
		twins++
		if got, want := fontKey(e.ps), fontKey("CM"+cm+"10"); got != want {
			t.Errorf("%s = %q, but its Computer Modern twin cm%s10 = %q", e.ps, got, cm, want)
		}
	}
	if twins < 30 {
		t.Errorf("only %d Computer Modern twins checked; the maps were not read", twins)
	}
}

// TestFontKeyEveryEmbeddedFace: every Latin Modern face the engine embeds
// (fonts/lm) is named in the maps (so the key is checked against the map) and
// keys to a recognised face.
func TestFontKeyEveryEmbeddedFace(t *testing.T) {
	ps := map[string]string{} // lower-cased PostScript name -> itself
	for _, m := range []string{"lm-ec.map", "lm-math.map"} {
		for _, e := range readMap(t, m) {
			ps[strings.ToLower(e.ps)] = e.ps
		}
	}
	files, err := filepath.Glob(filepath.Join("..", "..", "fonts", "lm", "*.otf"))
	if err != nil || len(files) < 40 {
		t.Fatalf("embedded faces: %v, %d files", err, len(files))
	}
	for _, f := range files {
		stem := strings.TrimSuffix(filepath.Base(f), ".otf")
		if stem == "latinmodern-math" {
			continue // one OpenType math font, see TestFontKeyMathOTF
		}
		name, ok := ps[stem]
		if !ok {
			t.Errorf("%s: no PostScript name in the Latin Modern maps", f)
			continue
		}
		if fontKey(name) == strings.ToLower(name) {
			t.Errorf("%s: %s has no key", f, name)
		}
	}
}

// TestFontKeyMonoShapes: the typewriter shapes gotex emits agree with the
// reference's. They were missing from the table: LMMonoSlant10-Regular is cmsltt10
// and LMMono10-Italic is cmitt10, and the two differ from each other and from the
// upright.
func TestFontKeyMonoShapes(t *testing.T) {
	for _, c := range [][2]string{
		{"CMSLTT10", "LMMonoSlant10-Regular"},
		{"CMITT10", "LMMono10-Italic"},
		{"ABCDEF+CMTT10", "LMMono10-Regular"},
	} {
		if !fontsAgree(c[0], c[1]) {
			t.Errorf("%s vs %s: %q vs %q, want agreement", c[0], c[1], fontKey(c[0]), fontKey(c[1]))
		}
	}
	if fontsAgree("LMMonoSlant10-Regular", "LMMono10-Italic") || fontsAgree("LMMono10-Regular", "LMMono10-Italic") {
		t.Error("slanted, italic and upright typewriter must differ")
	}
}

// TestFontKeyMathOTF: Latin Modern Math is one font standing for every
// Computer Modern math face; it agrees with them and with nothing else.
func TestFontKeyMathOTF(t *testing.T) {
	for _, cm := range []string{"CMMI10", "CMSY10", "CMEX10", "CMMIB10"} {
		if !fontsAgree("LatinModernMath-Regular", cm) || !fontsAgree(cm, "ABCDEF+LatinModernMath-Regular") {
			t.Errorf("LatinModernMath vs %s: no agreement", cm)
		}
	}
	// The operators font (cmr, cmbx) is a math family too.
	for _, op := range []string{"CMR10", "CMBX10", "LMRoman10-Regular"} {
		if !fontsAgree("LatinModernMath-Regular", op) || !fontsAgree(op, "LatinModernMath-Regular") {
			t.Errorf("LatinModernMath vs %s: operators font must agree", op)
		}
	}
	for _, other := range []string{"CMTI10", "CMTT10", "CMSS10", "Times-Roman"} {
		if fontsAgree("LatinModernMath-Regular", other) {
			t.Errorf("LatinModernMath agrees with %s", other)
		}
	}
}
