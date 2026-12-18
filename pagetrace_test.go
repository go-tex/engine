// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import "testing"

// printScaled is tex.web §103; these values are the ones the reference prints.
func TestPrintScaled(t *testing.T) {
	for _, c := range []struct {
		sp   int
		want string
	}{
		{0, "0.0"},
		{unity, "1.0"},
		{10 * unity, "10.0"},
		{1, "0.00002"},
		{unity / 2, "0.5"},
		{-unity * 3 / 2, "-1.5"},
		{unity * 643, "643.0"},
		{unity / 3, "0.33333"},
	} {
		if got := printScaled(c.sp); got != c.want {
			t.Errorf("printScaled(%d) = %q, want %q", c.sp, got, c.want)
		}
	}
}

func TestPrintTotals(t *testing.T) {
	p := pageSoFar{total: 10 * unity, stretch: [4]int{unity, 0, 2 * unity, 0}, shrink: unity / 2}
	if got, want := p.printTotals(), "10.0 plus 1.0 plus 2.0fill minus 0.5"; got != want {
		t.Errorf("printTotals = %q, want %q", got, want)
	}
}
