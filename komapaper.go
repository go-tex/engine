// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strconv"
	"strings"
)

// KOMA-Script's typearea package sets the sheet from the paper option, whose
// value is one of letter, legal, executive, an ISO name (a<n>, b<n>, c<n>, d<n>),
// an explicit <width>:<height>, or an orientation (landscape, portrait, seascape):
// scrkernel-typearea.dtx:383-549 (\KOMA@key{paper}). The old class options a4paper,
// a5paper, b5paper, letterpaper, legalpaper, executivepaper, landscape and portrait
// are declared as aliases of it (scrkernel-typearea.dtx:371-378).
//
// The sheet is carried in Engine.classPaperSize as a key, which geometry and
// doDocumentClass resolve through Engine.paper. A key of this file starts with
// komaPaperPrefix and reads "koma:<base>" or "koma:<base>!l", where <base> is a
// value of the option and "!l" marks the landscape orientation.
const komaPaperPrefix = "koma:"

// isoPaperZero is the 0 member of each ISO series, in millimetres, portrait:
// scrkernel-typearea.dtx:257-278 (A 841x1189, B 1000x1414, C 917x1297, D 771x1090).
var isoPaperZero = map[byte][2]int{
	'a': {841, 1189},
	'b': {1000, 1414},
	'c': {917, 1297},
	'd': {771, 1090},
}

// komaNamed are the values of paper= that name a US sheet, portrait: the code of
// scrkernel-typearea.dtx:440-486 (letter 8.5x11in, legal 8.5x14in, executive
// 7.25x10.5in).
var komaNamed = map[string]paperSize{
	"letter":    {"8.5in", "11in"},
	"legal":     {"8.5in", "14in"},
	"executive": {"7.25in", "10.5in"},
}

// komaISO returns the portrait size in millimetres of ISO member <series><n>.
// Each step halves the long side, rounded down, and the old short side becomes
// the new long side, which is how the series is defined and gives A4 210x297,
// B5 176x250 and C4 229x324.
func komaISO(v string) (w, h int, ok bool) {
	if len(v) < 2 {
		return 0, 0, false
	}
	zero, ok := isoPaperZero[v[0]|0x20]
	if !ok {
		return 0, 0, false
	}
	n, err := strconv.Atoi(v[1:])
	if err != nil || n < 0 || n > 12 {
		// \Ifnumber{#2} in \iso@@paper accepts any number; past A12 a side is
		// under a millimetre, so the sheet is not a paper any more.
		return 0, 0, false
	}
	w, h = zero[0], zero[1]
	for i := 0; i < n; i++ {
		w, h = h/2, w
	}
	return w, h, true
}

// komaPaperDims resolves the value of paper= (without orientation) into the portrait
// dimensions it defines. An explicit pair is width:height, in the order of
// scrkernel-typearea.dtx:515-516 (width first); both halves must be non-empty
// (\maybe@pair, :575-580).
func komaPaperDims(v string) (paperSize, bool) {
	if p, ok := komaNamed[v]; ok {
		return p, true
	}
	if w, h, ok := komaISO(v); ok {
		return paperSize{strconv.Itoa(w) + "mm", strconv.Itoa(h) + "mm"}, true
	}
	if a, b, ok := strings.Cut(v, ":"); ok {
		a, b = strings.TrimSpace(a), strings.TrimSpace(b)
		if a != "" && b != "" && !strings.Contains(b, ":") {
			return paperSize{a, b}, true
		}
	}
	return paperSize{}, false
}

// komaBaseDims resolves the base of a key: a classic paper name first, then a
// paper= value. An unknown base is refused.
func komaBaseDims(base string) (paperSize, bool) {
	if p, found := paperSizes[base]; found {
		return p, true
	}
	p, found := komaPaperDims(base)
	if !found {
		return paperSize{}, false
	}
	return p, true
}

// komaPaperKey resolves a key of this file into its dimensions in scaled points.
// An explicit pair is stated by the document and states its own orientation
// (\scr@setpaperorientation, :3045-3051): a landscape request swaps it only when
// it is taller than wide, a portrait one only when it is wider than tall.
func (e *Engine) komaPaperKey(key string) (w, h int, ok bool) {
	base, land := strings.CutSuffix(strings.TrimPrefix(key, komaPaperPrefix), "!l")
	// An unknown base comes back empty and geomEval refuses it below.
	p, _ := komaBaseDims(base)
	w, wok := e.geomEval(p.w)
	h, hok := e.geomEval(p.h)
	if !wok || !hok || w <= 0 || h <= 0 {
		return 0, 0, false
	}
	if land == (w > h) {
		return w, h, true
	}
	w, h = h, w
	return w, h, true
}

// komaPaperOptions reads the paper options of a KOMA class from its option list and
// returns the key for Engine.classPaperSize, or "" when the list states no paper.
// Options are applied in order, as \ProcessOptions does, so
// `paper=a4,landscape` and `landscape,paper=a4` agree (the orientation is a switch
// that every size option reads, :441-447).
func komaPaperOptions(opts []string, start string) string {
	base, land := start, false
	if strings.HasPrefix(base, komaPaperPrefix) {
		base = strings.TrimPrefix(base, komaPaperPrefix)
		base, land = strings.CutSuffix(base, "!l")
	}
	for _, o := range opts {
		o = strings.TrimSpace(o)
		v := o
		if k, val, ok := strings.Cut(o, "="); ok {
			if strings.TrimSpace(k) != "paper" {
				continue
			}
			v = strings.TrimSpace(val)
		} else if _, ok := paperSizes[o]; ok {
			// the old spelling a4paper, … is paper=a4 (:371-376)
			base = o
			continue
		} else if o != "landscape" && o != "portrait" {
			continue
		}
		switch v {
		case "landscape", "seascape":
			land = true
		case "portrait":
			land = false
		default:
			if _, ok := komaPaperDims(v); ok {
				base = v
			}
		}
	}
	// typearea runs \KOMAExecuteOptions{paper=\defaultpapersize,pagesize} with
	// \defaultpapersize = A4 (scrkernel-typearea.dtx:3348, :3354), so a KOMA class
	// that states no paper, or only an orientation, is A4.
	if base == "" {
		base = "a4paper"
	}
	if land {
		return komaPaperPrefix + base + "!l"
	}
	return komaPaperPrefix + base
}
