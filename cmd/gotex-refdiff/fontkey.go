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
// The Latin Modern side is checked against the Latin Modern map files themselves
// (testdata/lm-ec.map, lm-math.map, TeX Live's fonts/map/dvips/lm): every
// PostScript name they list must have a key, and the key must equal the Computer
// Modern face the map's TeX name stands for (lmtto10 is cmsltt10, lmtti10 is
// cmitt10, ...). See TestFontKeyCoversLatinModernMaps.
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
	case strings.HasPrefix(n, "latinmodernmath"):
		return mathOTF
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

// mathOTF is the key of Latin Modern Math, the one OpenType font gotex sets all
// of mathematics in; pdflatex spreads the same glyphs over CMMI, CMSY and CMEX.
const mathOTF = "math:otf"

// fontsAgree reports whether two BaseFont names set the same typeface. Latin
// Modern Math stands for every Computer Modern math face, so it agrees with any
// of them.
func fontsAgree(a, b string) bool {
	ka, kb := fontKey(a), fontKey(b)
	if ka == kb {
		return true
	}
	return (ka == mathOTF && mathFamily(kb)) || (kb == mathOTF && mathFamily(ka))
}

// mathFamily reports whether a key is a face LaTeX sets mathematics in: the
// math:* faces (CMMI, CMSY, CMEX), and the roman regular and bold series that
// fontmath.ltx declares as the "operators" symbol font (line 59:
// \DeclareSymbolFont{operators}{OT1}{cmr}{m}{n}; line 63: its bold version is
// cmr bx), which carries math digits, parentheses and operators. Latin Modern
// Math sets all of those glyphs, so pdflatex's CMR10 in a formula is the same
// family as gotex's LatinModernMath, not a style disagreement. The letters font
// (line 60, cmm) and symbols font (line 61, cmsy) are the math:* keys, matching
// lm-math.map's lmmi10 and lmsy10 lines.
func mathFamily(k string) bool {
	return strings.HasPrefix(k, "math:") || k == "roman:regular" || k == "roman:bold"
}

// trimDigits drops trailing design-size digits ("10", "12", "7").
func trimDigits(s string) string {
	return strings.TrimRight(s, "0123456789")
}

// cmKeys maps the part after "cm" (series/shape letters, the design size
// dropped) to a key.
var cmKeys = map[string]string{
	"r":    "roman:regular",
	"bx":   "roman:bold",
	"b":    "roman:bold",
	"ti":   "roman:italic",
	"i":    "roman:italic",
	"sl":   "roman:slant",
	"bxsl": "roman:slantbold",
	"bsl":  "roman:slantbold",
	"bxti": "roman:bolditalic",
	"csc":  "roman:caps",
	"u":    "roman:unslanted",
	"dunh": "roman:dunhill",
	"tt":   "mono:regular",
	"sltt": "mono:slant",
	"itt":  "mono:italic",
	"tcsc": "monocaps:regular",
	"ss":   "sans:regular",
	"ssbx": "sans:bold",
	"ssi":  "sans:slant",
	"ssdc": "sansdemicond:regular",
	"ssq":  "sansquot:regular",
	"mi":   "math:italic",
	"mib":  "math:bolditalic",
	"sy":   "math:symbols",
	"bsy":  "math:symbolsbold",
	"ex":   "math:extension",
}

func cmKey(rest string) (string, bool) {
	k, ok := cmKeys[trimDigits(rest)]
	return k, ok
}

// lmSpecial are the Latin Modern stems (the part of the PostScript name before the
// design size, lower-cased, "lm" removed) whose key is not simply
// "<stem>:<shape>": the roman variants that fold into a Computer Modern shape,
// and the math faces, which are keyed by the shape the style suffix gives.
var lmSpecial = map[string]string{
	"romanslant": "roman:slant", // LMRomanSlant10-Regular is cmsl10; -Bold is cmbxsl10
	"romandemi":  "roman:bold",  // LMRomanDemi10 is cmb10 (bold, not extended)
	"romanunsl":  "roman:unslanted",
	"romancaps":  "roman:caps",
	"romandunh":  "roman:dunhill",
	"monoslant":  "mono:slant", // LMMonoSlant10-Regular is cmsltt10
}

// lmKey maps the part after "lm" (e.g. "roman12-bold") to a key. The stem names
// the family (and, for a few, the shape); the "-Regular", "-Bold", "-Italic",
// "-Oblique", "-BoldItalic", "-BoldOblique" suffix gives the series and shape.
func lmKey(rest string) (string, bool) {
	stem, style, _ := strings.Cut(rest, "-")
	stem = trimDigits(stem) // an empty stem is in no table below and falls out at the end
	if strings.HasPrefix(stem, "math") {
		switch stem {
		case "mathitalic":
			if style == "bold" {
				return "math:bolditalic", true
			}
			return "math:italic", true
		case "mathsymbols":
			if style == "bold" {
				return "math:symbolsbold", true
			}
			return "math:symbols", true
		case "mathextension":
			return "math:extension", true
		}
		return "", false
	}
	if k, ok := lmSpecial[stem]; ok {
		switch {
		case stem == "romanslant" && style == "bold":
			return "roman:slantbold", true
		case stem == "romandemi" && style == "oblique":
			return "roman:slantbold", true
		case stem == "romandemi":
			return "roman:bold", true // cmb10 and cmbx10 are one series here
		}
		return k, true
	}
	var shape string
	switch style {
	case "", "regular":
		shape = "regular"
	case "oblique":
		shape = "slant"
	case "boldoblique":
		shape = "slantbold"
	default: // bold, italic, bolditalic
		shape = style
	}
	switch stem {
	case "roman", "mono", "sans":
		return stem + ":" + shape, true
	case "monocaps", "monolt", "monoltcond", "monoprop", "monoproplt", "sansdemicond", "sansquot":
		return stem + ":" + shape, true
	}
	return "", false
}
