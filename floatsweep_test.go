// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

//go:build pdftexsweep

package engine

// Differential float-placement sweep against pdfTeX (go-tex/engine#1032), the regeneration
// half. The cases, their generators and the committed oracle test (TestSweepOracle, which
// needs no pdfTeX) live in floatsweep_cases_test.go; this file, behind the build tag,
// regenerates pdfTeX's pages and compares two engine builds. Three phases, each switched on
// by an environment variable, so the same file runs in the head checkout and in a clean
// checkout of a baseline tag:
//
//	SWEEP_GEN=cases.json  SWEEP_HOST=<ssh host> SWEEP_DIR=<dir on host> [SWEEP_N=300] [SWEEP_M=300]
//	    generate N random float sequences (seed 1032) and M [p]/[tbp] page sequences
//	    (seed 1033) and paginate each with pdflatex on the host; write the cases with
//	    pdfTeX's page of every float.
//	SWEEP_ENGINE=cases.json SWEEP_OUT=engine.json
//	    paginate the same cases with this checkout's engine.
//	SWEEP_COMPARE=cases.json SWEEP_HEAD=head.json SWEEP_BASE=base.json [SWEEP_FAIL=testdata]
//	    count: head = pdfTeX, base = pdfTeX, base = pdfTeX but head differs (regressions);
//	    write the cases on which the head differs from pdfTeX under SWEEP_FAIL.
//	    An empty case list, or no case compared, fails.
//
// pdfTeX is run with \textheight and every float parameter in the preamble and a
// \write16 of \thepage inside each float, so the page is the one the float is shipped
// out on. After a regeneration, copy cases.json to testdata/floatsweep/floatsweep_cases.json
// and rewrite the recorded engine pages with SWEEP_WRITE_EXPECTED=1 (TestSweepOracle).

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
)

var sweepMark = regexp.MustCompile(`F(\d+) on page (\d+)`)

func pdftexPages(host, dir string, c sweepCase) ([]int, error) {
	name := fmt.Sprintf("sweep%d", c.ID)
	cmd := exec.Command("ssh", host, fmt.Sprintf(
		"cat > %s/%s.tex && cd %s && pdflatex -interaction=nonstopmode %s.tex </dev/null", dir, name, dir, name))
	cmd.Stdin = strings.NewReader(c.doc(true))
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	_ = cmd.Run() // pdflatex exits 1 on any warning-level error; the marks decide
	page := map[int]int{}
	for _, m := range sweepMark.FindAllStringSubmatch(out.String(), -1) {
		h, _ := strconv.Atoi(m[1])
		p, _ := strconv.Atoi(m[2])
		page[h] = p
	}
	var res []int
	for _, f := range c.Floats {
		p, ok := page[f.H]
		if !ok {
			return nil, fmt.Errorf("case %d: no mark for float %dpt", c.ID, f.H)
		}
		res = append(res, p)
	}
	return res, nil
}

func TestSweepGenerate(t *testing.T) {
	out := os.Getenv("SWEEP_GEN")
	if out == "" {
		t.Skip("SWEEP_GEN not set")
	}
	host, dir := os.Getenv("SWEEP_HOST"), os.Getenv("SWEEP_DIR")
	n, m := 300, 300
	if s := os.Getenv("SWEEP_N"); s != "" {
		n, _ = strconv.Atoi(s)
	}
	if s := os.Getenv("SWEEP_M"); s != "" {
		m, _ = strconv.Atoi(s)
	}
	cs := append(genSweepCases(n), genSweepPageCases(m, n)...)
	if len(cs) == 0 {
		t.Fatal("no case generated")
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	errs := make([]error, len(cs))
	for i := range cs {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int) {
			defer wg.Done()
			defer func() { <-sem }()
			cs[i].PdfTeX, errs[i] = pdftexPages(host, dir, cs[i])
		}(i)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	writeJSON(t, out, cs)
}

func TestSweepEngine(t *testing.T) {
	in := os.Getenv("SWEEP_ENGINE")
	if in == "" {
		t.Skip("SWEEP_ENGINE not set")
	}
	var cs []sweepCase
	readJSON(t, in, &cs)
	if len(cs) == 0 {
		t.Fatal("no case to paginate")
	}
	writeJSON(t, os.Getenv("SWEEP_OUT"), sweepEnginePages(t, cs))
}

func TestSweepCompare(t *testing.T) {
	in := os.Getenv("SWEEP_COMPARE")
	if in == "" {
		t.Skip("SWEEP_COMPARE not set")
	}
	var cs []sweepCase
	var head, base map[string][]int
	readJSON(t, in, &cs)
	readJSON(t, os.Getenv("SWEEP_HEAD"), &head)
	readJSON(t, os.Getenv("SWEEP_BASE"), &base)
	if len(cs) == 0 {
		t.Fatal("the case list is empty: nothing to compare")
	}
	var headOK, baseOK, regress, compared int
	var failing, regressions []sweepCase
	for _, c := range cs {
		id := strconv.Itoa(c.ID)
		if len(c.PdfTeX) == 0 || len(head[id]) == 0 || len(base[id]) == 0 {
			t.Errorf("case %d lacks a pdfTeX, head or base answer", c.ID)
			continue
		}
		compared++
		h := fmt.Sprint(head[id]) == fmt.Sprint(c.PdfTeX)
		b := fmt.Sprint(base[id]) == fmt.Sprint(c.PdfTeX)
		if h {
			headOK++
		} else {
			failing = append(failing, c)
			if os.Getenv("SWEEP_VERBOSE") != "" {
				t.Logf("case %d tot%d top%d bot%d tf%s bf%s xf%s %v pdftex %v head %v base %v",
					c.ID, c.Total, c.Top, c.Bot, c.TopFrac, c.BotFrac, c.TextFrac, c.Floats, c.PdfTeX, head[id], base[id])
			}
		}
		if b {
			baseOK++
		}
		if b && !h {
			regress++
			regressions = append(regressions, c)
			t.Logf("REGRESSION case %d pdftex %v head %v base %v: %s", c.ID, c.PdfTeX, head[id], base[id], c.doc(false))
		}
	}
	if compared == 0 {
		t.Fatal("0 cases compared")
	}
	t.Logf("cases %d (compared %d): head = pdfTeX %d; base = pdfTeX %d; base = pdfTeX but head differs %d",
		len(cs), compared, headOK, baseOK, regress)
	if dir := os.Getenv("SWEEP_FAIL"); dir != "" {
		writeJSON(t, filepath.Join(dir, "floatsweep_head_differs.json"), failing)
		writeJSON(t, filepath.Join(dir, "floatsweep_regressions.json"), regressions)
	}
	if regress != 0 {
		t.Errorf("%d regressions against the baseline", regress)
	}
}
