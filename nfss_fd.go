// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
)

// This file answers one question the way pdfTeX answers it: for a font encoding,
// a family, a series, a shape and a size, WHICH TFM FILE does NFSS load, and at
// what size?
//
// The answer is not a property of the family. It is read out of the family's
// .fd file with the size rules of latex.ltx, and this file keeps both halves
// apart so each can be checked against its source:
//
//   - nfssLMShapes and nfssCMShapes hold the shape bodies of the \DeclareFontShape
//     lines, transcribed WITHOUT EDIT from ot1cmr.fd / ot1cmss.fd / ot1cmtt.fd
//     (LaTeX base, v2.5n 2024/11/19) and t1lmr.fd / t1lmss.fd / t1lmtt.fd /
//     ot1lmr.fd / ot1lmss.fd / ot1lmtt.fd (Latin Modern, v1.6.1 2015/05/01);
//   - nfssSelect applies latex.ltx's rules to them: \extract@rangefontinfo
//     (11139-11181), \check@range / \check@single, \try@size@substitution
//     (11188-11230) and the sub*/ssub*/gen* size functions.
//
// # The rules, as latex.ltx has them
//
//   - <a-b> is HALF-OPEN: a <= size < b (\check@range: `\ifdim f@size<lower
//     \else ... \ifdim f@size<upper`). An empty a is 0, an empty b is maxdimen.
//   - <n> is an EXACT size: it matches only when f@size = n, compared in sp.
//     Several <n> in a row share the name that follows them.
//   - The first group that matches wins.
//   - If none matches, NFSS takes the listed EXACT size nearest to the request
//     (a strict "<", so a tie keeps the FIRST listed), switches f@size to it and
//     says "size <x> substituted". The font is then loaded AT THAT size.
//   - gen*cmr names the file cmr<size>: <5>..<12>gen*cmr at 9pt is cmr9.
//   - sub*fam/series/shape and ssub*… load that other shape at the same size.
//
// ⛔ Only the else branch of t1lmtt.fd / ot1lmtt.fd is transcribed. The file
// guards the two with \ifx\lmtt@use@light@as@normal\@empty, a macro nothing
// defines unless a document asks for the light typewriter, and an undefined
// macro is not \ifx-equal to \@empty, so the else branch is the default.

// nfssEncoding is a font encoding NFSS knows how to resolve here.
type nfssEncoding string

const (
	nfssOT1 nfssEncoding = "OT1"
	nfssT1  nfssEncoding = "T1"
)

// nfssLMShapes are the Latin Modern shape bodies. T1 and OT1 differ only in the
// file prefix (ec- / rm-), which is the "@" below; the .fd bodies are otherwise
// letter for letter the same.
var nfssLMShapes = map[string]string{
	"lmr/m/n": `<-5.5>    @lmr5     <5.5-6.5> @lmr6
      <6.5-7.5> @lmr7     <7.5-8.5> @lmr8
      <8.5-9.5> @lmr9     <9.5-11>  @lmr10
      <11-15>   @lmr12
      <15-> @lmr17`,
	"lmr/m/sl": `<-8.5>    @lmro8    <8.5-9.5> @lmro9
      <9.5-11>  @lmro10   <11-15>   @lmro12
      <15-> @lmro17`,
	"lmr/m/it": `<-7.5>    @lmri7
      <7.5-8.5> @lmri8    <8.5-9.5> @lmri9
      <9.5-11>  @lmri10   <11->   @lmri12`,
	"lmr/m/sc":   `<-> @lmcsc10`,
	"lmr/m/ui":   `<-> @lmu10`,
	"lmr/m/scsl": `<-> @lmcsco10`,
	"lmr/b/n":    `<-> @lmb10`,
	"lmr/b/sl":   `<-> @lmbo10`,
	"lmr/bx/n": `<-5.5>   @lmbx5      <5.5-6.5> @lmbx6
      <6.5-7.5> @lmbx7      <7.5-8.5> @lmbx8
      <8.5-9.5> @lmbx9      <9.5-11>  @lmbx10
      <11->   @lmbx12`,
	"lmr/bx/it": `<-> @lmbxi10`,
	"lmr/bx/sl": `<-> @lmbxo10`,
	"lmr/b/it":  `<->sub * lmr/b/sl`,

	"lmss/m/n": `<-8.5> @lmss8
      <8.5-9.5> @lmss9      <9.5-11>  @lmss10
      <11-15.5> @lmss12     <15.5-> @lmss17`,
	"lmss/m/it": `<->ssub*lmss/m/sl`,
	"lmss/m/sl": `<-8.5> @lmsso8
      <8.5-9.5> @lmsso9      <9.5-11>  @lmsso10
      <11-15.5> @lmsso12     <15.5-> @lmsso17`,
	"lmss/m/sc":   `<->sub*lmr/m/sc`,
	"lmss/b/n":    `<->ssub * lmss/bx/n`,
	"lmss/b/sl":   `<->ssub * lmss/bx/sl`,
	"lmss/b/it":   `<->ssub * lmss/bx/it`,
	"lmss/sbc/n":  `<-> @lmssdc10`,
	"lmss/sbc/sl": `<-> @lmssdo10`,
	"lmss/sbc/it": `<->ssub*lmss/sbc/sl`,
	"lmss/bx/n":   `<-> @lmssbx10`,
	"lmss/bx/sl":  `<-> @lmssbo10`,
	"lmss/bx/it":  `<->ssub*lmss/bx/sl`,

	"lmtt/m/n": `<-8.5>   @lmtt8     <8.5-9.5> @lmtt9
      <9.5-11> @lmtt10    <11->     @lmtt12`,
	"lmtt/m/it":   `<-> @lmtti10`,
	"lmtt/m/sl":   `<-> @lmtto10`,
	"lmtt/m/sc":   `<-> @lmtcsc10`,
	"lmtt/m/scsl": `<-> @lmtcso10`,
	"lmtt/l/n":    `<-> @lmtl10`,
	"lmtt/l/it":   `<->sub*lmtt/l/sl`,
	"lmtt/l/sl":   `<-> @lmtlo10`,
	"lmtt/lc/n":   `<-> @lmtlc10`,
	"lmtt/lc/it":  `<->sub*lmtt/lc/sl`,
	"lmtt/lc/sl":  `<-> @lmtlco10`,
	"lmtt/b/n":    `<-> @lmtk10`,
	"lmtt/b/it":   `<->sub*lmtt/b/sl`,
	"lmtt/b/sl":   `<-> @lmtko10`,
	"lmtt/bx/it":  `<->sub*lmtt/b/sl`,
	"lmtt/bx/n":   `<->ssub*lmtt/b/n`,
	"lmtt/bx/sl":  `<->ssub*lmtt/b/sl`,
}

// nfssCMShapes are the Computer Modern (OT1) shape bodies of the LaTeX base.
var nfssCMShapes = map[string]string{
	"cmr/m/n": `<5><6><7><8><9><10><12>gen*cmr
      <10.95>cmr10
      <14.4>cmr12
      <17.28><20.74><24.88>cmr17`,
	"cmr/m/sl": `<5><6><7>cmsl8
      <8><9>gen*cmsl
      <10><10.95>cmsl10
      <12><14.4><17.28><20.74><24.88>cmsl12`,
	"cmr/m/it": `<5><6><7>cmti7
      <8>cmti8
      <9>cmti9
      <10><10.95>cmti10
      <12><14.4><17.28><20.74><24.88>cmti12`,
	"cmr/m/sc": `<5><6><7><8><9><10><10.95><12>
      <14.4><17.28><20.74><24.88>cmcsc10`,
	"cmr/m/ui": `<5><6><7><8><9><10><10.95><12>
      <14.4><17.28><20.74><24.88>cmu10`,
	"cmr/b/n": `<5><6><7><8><9><10><10.95><12>
      <14.4><17.28><20.74><24.88>cmb10`,
	"cmr/bx/n": `<5><6><7><8><9>gen*cmbx
      <10><10.95>cmbx10
      <12><14.4><17.28><20.74><24.88>cmbx12`,
	"cmr/bx/sl": `<5><6><7><8><9>
      <10><10.95><12><14.4><17.28><20.74><24.88>cmbxsl10`,
	"cmr/bx/it": `<5><6><7><8><9>
      <10><10.95><12><14.4><17.28><20.74><24.88>cmbxti10`,
	"cmr/bx/ui": `<->sub*cmr/m/ui`,

	"cmss/m/n": `<5><6><7><8>cmss8
      <9>cmss9
      <10><10.95>cmss10
      <12><14.4>cmss12
      <17.28><20.74><24.88>cmss17`,
	"cmss/m/it": `<->ssub*cmss/m/sl`,
	"cmss/m/sl": `<5><6><7><8>cmssi8<9>cmssi9
      <10><10.95>cmssi10
      <12><14.4>cmssi12
      <17.28><20.74><24.88>cmssi17`,
	"cmss/m/sc": `<->sub*cmr/m/sc`,
	"cmss/m/ui": `<->sub*cmr/m/ui`,
	"cmss/sbc/n": `<5><6><7><8><9>cmssdc10
       <10><10.95><12><14.4><17.28><20.74><24.88>cmssdc10`,
	"cmss/bx/n": `<5><6><7><8><9>cmssbx10
      <10><10.95><12><14.4><17.28><20.74><24.88>cmssbx10`,
	"cmss/bx/ui": `<->sub*cmr/bx/ui`,

	"cmtt/m/n": `<5><6><7><8>cmtt8<9>cmtt9
      <10><10.95>cmtt10
      <12><14.4><17.28><20.74><24.88>cmtt12`,
	"cmtt/m/it": `<5><6><7><8><9>
      <10><10.95><12><14.4><17.28><20.74><24.88>cmitt10`,
	"cmtt/m/sl": `<5><6><7><8><9>
      <10><10.95><12><14.4><17.28><20.74><24.88>cmsltt10`,
	"cmtt/m/sc": `<5><6><7><8><9>
      <10><10.95><12><14.4><17.28><20.74><24.88>cmtcsc10`,
	"cmtt/m/ui":  `<->ssub*cmtt/m/it`,
	"cmtt/bx/n":  `<->ssub*cmtt/m/n`,
	"cmtt/bx/it": `<->ssub*cmtt/m/it`,
	"cmtt/bx/sl": `<->ssub*cmtt/m/n`,
	"cmtt/bx/ui": `<->ssub*cmtt/m/it`,
}

// nfssSizeSpec is one <...> of a shape body, in sp (65536 per point), the unit
// latex.ltx compares in.
type nfssSizeSpec struct {
	single bool
	lo, hi int64 // single: lo == hi; range: lo <= size < hi
}

// nfssGroup is the run of <...> that share the name after them.
type nfssGroup struct {
	specs []nfssSizeSpec
	name  string
}

// nfssShape is a parsed shape body.
type nfssShape struct {
	groups  []nfssGroup
	singles []int64 // every <n> in the body, in order: the substitution candidates
}

const nfssMaxDim = int64(1<<30 - 1) // maxdimen, in sp

// nfssSp is f@size as TeX holds it: whole points, rounded to the nearest sp.
func nfssSp(pt float64) int64 { return int64(math.Round(pt * 65536)) }

// parseNFSSShape reads a shape body as \extract@rangefontinfo does.
func parseNFSSShape(body string) (nfssShape, error) {
	var sh nfssShape
	var pending []nfssSizeSpec
	i := 0
	for i < len(body) {
		switch c := body[i]; {
		case c == ' ' || c == '\n' || c == '\t' || c == '\r':
			i++
		case c == '<':
			j := strings.IndexByte(body[i:], '>')
			if j < 0 {
				return sh, fmt.Errorf("unterminated < in %q", body)
			}
			spec, err := parseNFSSSpec(body[i+1 : i+j])
			if err != nil {
				return sh, err
			}
			if spec.single {
				sh.singles = append(sh.singles, spec.lo)
			}
			pending = append(pending, spec)
			i += j + 1
		default:
			j := strings.IndexByte(body[i:], '<')
			if j < 0 {
				j = len(body) - i
			}
			name := strings.TrimSpace(body[i : i+j])
			if len(pending) == 0 {
				return sh, fmt.Errorf("name %q has no size in front of it", name)
			}
			sh.groups = append(sh.groups, nfssGroup{specs: pending, name: name})
			pending = nil
			i += j
		}
	}
	if len(pending) != 0 {
		return sh, fmt.Errorf("sizes with no name after them in %q", body)
	}
	return sh, nil
}

func parseNFSSSpec(s string) (nfssSizeSpec, error) {
	dim := func(t string) (int64, error) {
		v, err := strconv.ParseFloat(t, 64)
		if err != nil {
			return 0, fmt.Errorf("size %q: %w", t, err)
		}
		return nfssSp(v), nil
	}
	lo, hi, isRange := strings.Cut(s, "-")
	if !isRange {
		v, err := dim(s)
		return nfssSizeSpec{single: true, lo: v, hi: v}, err
	}
	var sp nfssSizeSpec
	sp.hi = nfssMaxDim
	var err error
	if lo != "" {
		if sp.lo, err = dim(lo); err != nil {
			return sp, err
		}
	}
	if hi != "" {
		if sp.hi, err = dim(hi); err != nil {
			return sp, err
		}
	}
	return sp, nil
}

func (sp nfssSizeSpec) matches(size int64) bool {
	if sp.single {
		return size == sp.lo
	}
	return size >= sp.lo && size < sp.hi
}

var (
	nfssParsedMu sync.Mutex
	nfssParsed   = map[string]nfssShape{}
)

// nfssLookup finds and parses the shape body for (encoding, family/series/shape),
// and returns the file prefix its names take. ok is false when the family has no
// declaration in this encoding.
func nfssLookup(enc nfssEncoding, fss string) (sh nfssShape, prefix string, ok bool) {
	var body string
	switch {
	case strings.HasPrefix(fss, "lm"):
		body, ok = nfssLMShapes[fss]
		switch enc {
		case nfssT1:
			prefix = "ec-"
		case nfssOT1:
			prefix = "rm-"
		default:
			ok = false
		}
	case strings.HasPrefix(fss, "cm"):
		if enc == nfssOT1 {
			body, ok = nfssCMShapes[fss]
		}
	}
	if !ok {
		return sh, "", false
	}
	key := string(enc) + ":" + fss
	nfssParsedMu.Lock()
	defer nfssParsedMu.Unlock()
	if p, hit := nfssParsed[key]; hit {
		return p, prefix, true
	}
	p, err := parseNFSSShape(strings.ReplaceAll(body, "@", prefix))
	if err != nil {
		// The bodies are literals in this file and TestNFSSTablesParse parses
		// every one, so this is a build-time mistake and never a document's.
		panic("engine: nfss shape " + fss + ": " + err.Error())
	}
	nfssParsed[key] = p
	return p, prefix, true
}

// nfssFont is the answer: a TFM file name (no extension) and the size it is
// loaded at, in sp. Substituted says NFSS changed the size.
type nfssFont struct {
	File        string
	AtSp        int64
	Substituted bool
	// Errors are the TeX errors the selection raises, without "! " or the final
	// period, in the order TeX reports them (see nfssSelect).
	Errors []string
}

// AtPt is the size in points.
func (f nfssFont) AtPt() float64 { return float64(f.AtSp) / 65536 }

// nfssSelect is the TFM that pdfTeX loads for \fontencoding{enc}
// \fontfamily{family} \fontseries{series} \fontshape{shape} \fontsize{pt}.
// ok is false when the shape is declared nowhere, where LaTeX would fall back to
// its default font with a warning.
//
// An improper size does not fail, because TeX does not: tex.web §1259 (module
// "Put the (positive) `at' size into s", tex.web:23392-23402) reports
// "Improper `at' size (<s>pt), replaced by 10pt" and loads the font at 10pt. s is
// the size \font receives, the one the shape's own range or substitution gave
// (f.AtSp), not necessarily the size NFSS asked for; the design is the one
// chosen for that. The error text comes back in Errors, since
// this selector has no log to print to. s <= 0 or s >= 2^27 sp (2048pt) is
// improper, s being the size rounded to sp: on the unrounded v = pt*65536
// (Round is half away from zero) v < 0.5 or v >= 2^27-0.5. A size no declared
// range covers (negative, or past maxdimen, which \fontsize clamps with its own
// "Dimension too large") is still ok=false: LaTeX falls back to its default
// font there, measured against pdflatex in nfss_improper_test.go. NaN and Inf are not dimensions TeX can scan, so they stay refused (they also
// convert to int64 differently on arm64 and amd64).
func nfssSelect(enc nfssEncoding, family, series, shape string, pt float64) (nfssFont, bool) {
	v := pt * 65536
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nfssFont{}, false
	}
	const lim = float64(1 << 62)
	v = math.Max(-lim, math.Min(lim, v))
	size := sizeToInt64(math.Round(v))
	f, ok := nfssSelectDepth(enc, family+"/"+series+"/"+shape, size, 0)
	if !ok {
		return nfssFont{}, false
	}
	// TeX judges the size \font receives, which is the size the shape loads
	// (f.AtSp, after \try@size@substitution), not the one NFSS asked for:
	// ltfsstrc.dtx \try@size@substitution sets \f@size to the nearest listed size
	// before \font@name is built, so OT1 cmr at 0pt or 3000pt loads cmr5 or cmr17
	// at 24.88pt with no error (tectonic 0.17.0, nfss_improper_test.go).
	if msg, improper := improperAtSize(f.AtSp); improper {
		f.AtSp = 10 * 65536
		f.Errors = []string{msg}
	}
	return f, true
}

// improperAtSize is tex.web §1259's test on an `at' size of s sp, and the error
// TeX prints for it: s <= 0 or s >= 2^27 sp (2048pt) is improper and replaced by
// 10pt. nfssSelect and the engine's own size path (checkFontSize) share it, so
// the rule measured against pdflatex is the one a document gets.
func improperAtSize(size int64) (string, bool) {
	if size > 0 && size < 1<<27 {
		return "", false
	}
	return "Improper `at' size (" + nfssPrintScaled(size) + "pt), replaced by 10pt", true
}

// sizeToInt64 converts a rounded size to int64. It is a variable only so a test
// can give it the arm64 answer for NaN (0) on a host where the hardware answers
// MinInt64: the NaN guard in nfssSelect is observable on arm64 alone.
var sizeToInt64 = func(v float64) int64 { return int64(v) }

// nfssPrintScaled is tex.web §103 print_scaled: s in sp as a decimal number of
// points with the fewest digits that read back as the same sp.
func nfssPrintScaled(s int64) string {
	var b strings.Builder
	if s < 0 {
		b.WriteByte('-')
		s = -s
	}
	b.WriteString(strconv.FormatInt(s/65536, 10))
	b.WriteByte('.')
	s = 10*(s%65536) + 5
	delta := int64(10)
	for {
		if delta > 65536 {
			s = s + 32768 - 50000 // round the last digit
		}
		b.WriteByte(byte('0' + s/65536))
		s = 10 * (s % 65536)
		delta *= 10
		if s <= delta {
			break
		}
	}
	return b.String()
}

func nfssSelectDepth(enc nfssEncoding, fss string, size int64, depth int) (nfssFont, bool) {
	if depth > 6 {
		return nfssFont{}, false
	}
	// An undeclared shape comes back as the zero shape, which has no group and
	// no exact size, so it falls out below as "not resolved".
	sh, _, _ := nfssLookup(enc, fss)
	if g, ok := sh.match(size); ok {
		return nfssResolve(enc, g.name, size, false, depth)
	}
	// \try@size@substitution: the nearest exact size, the first listed on a tie.
	best, bestDist := int64(-1), nfssMaxDim
	for _, s := range sh.singles {
		d := s - size
		if d < 0 {
			d = -d
		}
		if d < bestDist {
			best, bestDist = s, d
		}
	}
	// best is -1 when the body lists no exact size, and no spec matches -1.
	g, ok := sh.match(best)
	if !ok {
		return nfssFont{}, false
	}
	return nfssResolve(enc, g.name, best, true, depth)
}

func (sh nfssShape) match(size int64) (nfssGroup, bool) {
	for _, g := range sh.groups {
		for _, sp := range g.specs {
			if sp.matches(size) {
				return g, true
			}
		}
	}
	return nfssGroup{}, false
}

// nfssResolve turns a group's name into a file: gen*, sub*/ssub* or a plain name.
func nfssResolve(enc nfssEncoding, name string, size int64, substituted bool, depth int) (nfssFont, bool) {
	compact := strings.ReplaceAll(name, " ", "")
	switch {
	case strings.HasPrefix(compact, "gen*"):
		// \s@fct@gen: the size is appended to the name, as the integer it is.
		pt := float64(size) / 65536
		return nfssFont{File: compact[len("gen*"):] + strconv.FormatFloat(pt, 'f', -1, 64), AtSp: size, Substituted: substituted}, true
	case strings.HasPrefix(compact, "ssub*"):
		return nfssSub(enc, compact[len("ssub*"):], size, substituted, depth)
	case strings.HasPrefix(compact, "sub*"):
		return nfssSub(enc, compact[len("sub*"):], size, substituted, depth)
	}
	return nfssFont{File: name, AtSp: size, Substituted: substituted}, true
}

func nfssSub(enc nfssEncoding, target string, size int64, substituted bool, depth int) (nfssFont, bool) {
	f, ok := nfssSelectDepth(enc, target, size, depth+1)
	if ok && substituted {
		f.Substituted = true
	}
	return f, ok
}
