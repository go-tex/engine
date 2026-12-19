// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/go-tex/engine/cmd/internal/pdfruns"
)

// cell formats a subscore, or "n/a" when it was not measured.
func cell(s subScores, cat string) string {
	if !s.measured(cat) {
		return "n/a"
	}
	return fmt.Sprintf("%.3f", s.value(cat))
}

// evidence names how many comparisons stand behind each subscore, so an n/a is
// read as "0 pairs" and a 1.000 as "1.000 over how many".
func evidence(s subScores) string {
	return fmt.Sprintf("body %d float %d style %d gfx %d/%d caps %d/%d",
		s.bodyPairs, s.floatPairs, s.stylePairs, s.refGfx, s.gotGfx, s.refCaps, s.gotCaps)
}

// sizeOnlyNote says how many of the forms compared had no digest, so were
// compared by size alone (which cannot see two equal-size figures swapped), and
// why: "sizeonly 3/12 (budget 2, limit 1)". It is empty when every form had a
// digest. The reasons are pdfruns.Why*, in a fixed order.
func sizeOnlyNote(s subScores) string {
	if s.formsSizeOnly == 0 {
		return ""
	}
	var parts []string
	for _, why := range []string{pdfruns.WhyLimit, pdfruns.WhyBudget, pdfruns.WhyUndecodable, pdfruns.WhyChain} {
		if n := s.sizeOnlyWhy[why]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", why, n))
		}
	}
	return fmt.Sprintf("sizeonly %d/%d (%s)", s.formsSizeOnly, s.forms, strings.Join(parts, ", "))
}

// reportSubscores prints the per-category table in the order of the combined
// ranking, then the corpus mean of each subscore. Only papers both engines
// compiled carry subscores. Each row ends with the dominant (lowest measured)
// category, the evidence counts and the first anchor at which each category went
// wrong. A subscore that was not measured prints n/a and is left out of the
// dominant pick and of the mean; the mean line says over how many papers it was
// taken. What could not be read from a PDF is listed after the table.
func reportSubscores(scored []layoutResult, w io.Writer) {
	var rows []layoutResult
	for _, r := range scored {
		if r.status == statusOK {
			rows = append(rows, r)
		}
	}
	if len(rows) == 0 {
		return
	}
	engines := map[string]bool{}
	for _, r := range rows {
		if r.refEngine != "" {
			engines[r.refEngine] = true
		}
	}
	var names []string
	for e := range engines {
		names = append(names, e)
	}
	sort.Strings(names)
	fmt.Fprintf(w, "\nsubscores (fidelity, 1 = agree, n/a = not measured); reference: %s\n", strings.Join(names, ", "))
	fmt.Fprintf(w, "dominant = lowest measured; first = anchor of first divergence\n")
	fmt.Fprintf(w, "%-12s %8s %8s %9s %8s %6s  %-9s %s\n",
		"id", "content", "geometry", "placement", "graphics", "style", "dominant", "evidence / first")
	var sum [5]float64
	var cnt [5]int
	for _, r := range rows {
		s := r.score.sub
		var firsts []string
		for _, c := range categories {
			if f, ok := s.first[c]; ok {
				firsts = append(firsts, c+"@"+f)
			}
		}
		fmt.Fprintf(w, "%-12s %8s %8s %9s %8s %6s  %-9s %s",
			r.id, cell(s, "content"), cell(s, "geometry"), cell(s, "placement"), cell(s, "graphics"), cell(s, "style"),
			s.dominant(), evidence(s))
		if s.gfxMoved > 0 {
			fmt.Fprintf(w, " moved %d", s.gfxMoved)
		}
		if t := sizeOnlyNote(s); t != "" {
			fmt.Fprintf(w, " %s", t)
		}
		if s.clustersBySize > 0 {
			fmt.Fprintf(w, " sizecluster %d", s.clustersBySize)
		}
		if s.gfxTiny > 0 {
			fmt.Fprintf(w, " tiny %d", s.gfxTiny)
		}
		if s.gfxApprox {
			fmt.Fprintf(w, " alignapprox")
		}
		if s.digestsSkipped {
			fmt.Fprintf(w, " digestsskipped")
		}
		if len(firsts) > 0 {
			fmt.Fprintf(w, " | %s", strings.Join(firsts, "; "))
		}
		fmt.Fprintln(w)
		for i, c := range categories {
			if s.measured(c) {
				sum[i] += s.value(c)
				cnt[i]++
			}
		}
	}
	mean := func(i int) string {
		if cnt[i] == 0 {
			return "n/a"
		}
		return fmt.Sprintf("%.3f", sum[i]/float64(cnt[i]))
	}
	fmt.Fprintf(w, "%-12s %8s %8s %9s %8s %6s\n", "mean", mean(0), mean(1), mean(2), mean(3), mean(4))
	fmt.Fprintf(w, "%-12s %8d %8d %9d %8d %6d  (papers the mean is over, of %d)\n", "measured",
		cnt[0], cnt[1], cnt[2], cnt[3], cnt[4], len(rows))
	for _, r := range rows {
		for _, e := range r.readErrs {
			fmt.Fprintf(w, "read error %s: %s\n", r.id, e)
		}
	}
}
