// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package main

import "strings"

// fontKey reduces a PDF BaseFont name to the typeface it sets, so that the
// reference's Computer Modern face and gotex's Latin Modern face compare equal
// when they are the same family, series and shape: pdflatex embeds CMR10, CMBX12,
// CMTI10; gotex embeds LMRoman10-Regular, LMRoman12-Bold, LMRoman10-Italic. The
// design size in the name (10 in CMR10, 12 in LMRoman12-Bold) is dropped: the
// size of a run is compared separately, from its Tf size, and a face's optical
// design size is not a style difference.
//
// A name that is neither Computer Modern nor Latin Modern keeps its own
// lower-cased name (subset tag stripped), so two different foundry fonts still
// differ and the same one still agrees.
func fontKey(name string) string {
	n := strings.ToLower(name)
	if len(n) > 7 && n[6] == '+' { // ABCDEF+ subset tag
		n = n[7:]
	}
	switch {
	case strings.HasPrefix(n, "lm"):
		if k, ok := lmKey(n[2:]); ok {
			return k
		}
	case strings.HasPrefix(n, "cm"):
		if k, ok := cmKey(n[2:]); ok {
			return k
		}
	}
	return n
}

// trimDigits drops trailing design-size digits ("10", "12", "7").
func trimDigits(s string) string {
	return strings.TrimRight(s, "0123456789")
}

// cmKey maps the part after "cm" (series/shape letters then the design size) to
// a key.
func cmKey(rest string) (string, bool) {
	switch trimDigits(rest) {
	case "r":
		return "roman:regular", true
	case "bx", "b":
		return "roman:bold", true
	case "ti", "i":
		return "roman:italic", true
	case "sl":
		return "roman:slant", true
	case "bxsl":
		return "roman:slantbold", true
	case "bxti":
		return "roman:bolditalic", true
	case "csc":
		return "roman:caps", true
	case "u":
		return "roman:unslanted", true
	case "tt":
		return "mono:regular", true
	case "sltt":
		return "mono:slant", true
	case "ss":
		return "sans:regular", true
	case "ssbx":
		return "sans:bold", true
	case "ssi":
		return "sans:slant", true
	case "mi", "mib":
		return "math:italic", true
	case "sy", "bsy":
		return "math:symbols", true
	case "ex":
		return "math:extension", true
	}
	return "", false
}

// lmFamilies are the Latin Modern family stems, longest first so "romanslant"
// wins over "roman".
var lmFamilies = []struct{ stem, key string }{
	{"romanslant", "roman:slant"},
	{"romancaps", "roman:caps"},
	{"romanunslanted", "roman:unslanted"},
	{"mathitalic", "math:italic"},
	{"mathsymbols", "math:symbols"},
	{"mathextension", "math:extension"},
	{"roman", "roman"},
	{"mono", "mono"},
	{"sans", "sans"},
}

// lmKey maps the part after "lm" (e.g. "roman12-bold") to a key. A stem that
// already names its shape (romanslant) keeps it; otherwise the "-Regular",
// "-Bold", "-Italic", "-Oblique" suffix gives the series and shape, and no
// suffix means regular.
func lmKey(rest string) (string, bool) {
	stem, style, _ := strings.Cut(rest, "-")
	stem = trimDigits(stem)
	for _, f := range lmFamilies {
		if stem != f.stem {
			continue
		}
		if strings.Contains(f.key, ":") {
			if style == "bold" && !strings.HasPrefix(f.key, "math") {
				return f.key + "bold", true
			}
			return f.key, true
		}
		switch style {
		case "", "regular":
			return f.key + ":regular", true
		case "bold", "italic", "bolditalic":
			return f.key + ":" + style, true
		case "oblique":
			return f.key + ":slant", true
		}
		return f.key + ":" + style, true
	}
	return "", false
}
