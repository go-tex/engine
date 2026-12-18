// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"fmt"
	"io"
	"strings"
)

// reportSubscores prints the per-category table in the order of the combined
// ranking, then the corpus mean of each subscore. Only papers both engines
// compiled carry subscores. Each row ends with the dominant (lowest) category and
// the first anchor at which each category went wrong.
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
	fmt.Fprintf(w, "\nsubscores (fidelity, 1 = agree); dominant = lowest; first = anchor of first divergence\n")
	fmt.Fprintf(w, "%-12s %8s %8s %9s %8s %6s  %-9s %s\n",
		"id", "content", "geometry", "placement", "graphics", "style", "dominant", "first")
	var sum [5]float64
	for _, r := range rows {
		s := r.score.sub
		var firsts []string
		for _, c := range categories {
			if f, ok := s.first[c]; ok {
				firsts = append(firsts, c+"@"+f)
			}
		}
		fmt.Fprintf(w, "%-12s %8.3f %8.3f %9.3f %8.3f %6.3f  %-9s %s\n",
			r.id, s.content, s.geometry, s.placement, s.graphics, s.style, s.dominant(), strings.Join(firsts, "; "))
		for i, c := range categories {
			sum[i] += s.value(c)
		}
	}
	n := float64(len(rows))
	fmt.Fprintf(w, "%-12s %8.3f %8.3f %9.3f %8.3f %6.3f\n", "mean",
		sum[0]/n, sum[1]/n, sum[2]/n, sum[3]/n, sum[4]/n)
}
