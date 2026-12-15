// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

//go:build pdftexsweep

package engine

// Differential float-placement sweep against pdfTeX (go-tex/engine#1032).
//
// Three phases, each switched on by an environment variable, so the same file runs in
// the head checkout and in a clean checkout of a baseline tag:
//
//	SWEEP_GEN=cases.json  SWEEP_HOST=<ssh host> SWEEP_DIR=<dir on host> [SWEEP_N=300]
//	    generate N random float sequences (seed 1032) and paginate each with pdflatex on
//	    the host; write the cases with pdfTeX's page of every float.
//	SWEEP_ENGINE=cases.json SWEEP_OUT=engine.json
//	    paginate the same cases with this checkout's engine.
//	SWEEP_COMPARE=cases.json SWEEP_HEAD=head.json SWEEP_BASE=base.json [SWEEP_FAIL=testdata]
//	    count: head = pdfTeX, base = pdfTeX, base = pdfTeX but head differs (regressions);
//	    write the cases on which the head differs from pdfTeX under SWEEP_FAIL.
//
// pdfTeX is run with \textheight and every float parameter in the preamble and a
// \write16 of \thepage inside each float, so the page is the one the float is shipped
// out on.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
)

type sweepFloat struct {
	Env string `json:"env"`
	Pos string `json:"pos"`
	H   int    `json:"h"`
	Gap int    `json:"gap"` // text lines before the float
}

type sweepCase struct {
	ID       int          `json:"id"`
	Total    int          `json:"total"`
	Top      int          `json:"top"`
	Bot      int          `json:"bot"`
	TopFrac  string       `json:"topfrac"`
	BotFrac  string       `json:"botfrac"`
	TextFrac string       `json:"textfrac"`
	Floats   []sweepFloat `json:"floats"`
	PdfTeX   []int        `json:"pdftex,omitempty"`
}

func (c sweepCase) doc(marks bool) string {
	line := `\noindent\rule{1pt}{10pt}\par `
	var b strings.Builder
	b.WriteString(`\documentclass{article}\setlength{\textheight}{400pt}`)
	fmt.Fprintf(&b, `\setcounter{totalnumber}{%d}\setcounter{topnumber}{%d}\setcounter{bottomnumber}{%d}`,
		c.Total, c.Top, c.Bot)
	fmt.Fprintf(&b, `\renewcommand{\topfraction}{%s}\renewcommand{\bottomfraction}{%s}\renewcommand{\textfraction}{%s}`,
		c.TopFrac, c.BotFrac, c.TextFrac)
	b.WriteString(`\begin{document}` + "\n")
	for _, f := range c.Floats {
		b.WriteString(strings.Repeat(line, f.Gap))
		mark := ""
		if marks {
			mark = fmt.Sprintf(`\write16{F%d on page \thepage}`, f.H)
		}
		fmt.Fprintf(&b, `\begin{%s}[%s]\rule{10pt}{%dpt}%s\end{%s}`+"\n", f.Env, f.Pos, f.H, mark, f.Env)
	}
	b.WriteString(strings.Repeat(line, 150) + `\end{document}` + "\n")
	return b.String()
}

func genSweepCases(n int) []sweepCase {
	r := rand.New(rand.NewSource(1032))
	pick := func(s []string) string { return s[r.Intn(len(s))] }
	poss := []string{"t", "b", "tb", "!t", "!b", "p"}
	envs := []string{"figure", "table"}
	var cs []sweepCase
	for i := 0; i < n; i++ {
		c := sweepCase{
			ID: i, Total: 1 + r.Intn(3), Top: 1 + r.Intn(2), Bot: 1 + r.Intn(2),
			TopFrac:  pick([]string{"0.7", "0.5", "0.9"}),
			BotFrac:  pick([]string{"0.3", "0.5"}),
			TextFrac: pick([]string{"0.2", "0.1", "0.3"}),
		}
		used := map[int]bool{}
		for k := 1 + r.Intn(4); k > 0; k-- {
			h := 20 + r.Intn(301)
			for used[h] {
				h = 20 + r.Intn(301)
			}
			used[h] = true
			gap := r.Intn(13)
			if len(c.Floats) == 0 {
				gap = 20 + r.Intn(20)
			}
			c.Floats = append(c.Floats, sweepFloat{pick(envs), pick(poss), h, gap})
		}
		cs = append(cs, c)
	}
	return cs
}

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

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSweepGenerate(t *testing.T) {
	out := os.Getenv("SWEEP_GEN")
	if out == "" {
		t.Skip("SWEEP_GEN not set")
	}
	host, dir := os.Getenv("SWEEP_HOST"), os.Getenv("SWEEP_DIR")
	n := 300
	if s := os.Getenv("SWEEP_N"); s != "" {
		n, _ = strconv.Atoi(s)
	}
	cs := genSweepCases(n)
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
	res := map[string][]int{}
	for _, c := range cs {
		got, pages := flatLandings(t, c.doc(false), 20)
		var have []int
		for _, f := range c.Floats {
			p := 0
			if i := indexOfHeight(got, f.H); i >= 0 {
				p = pages[i] + 1
			}
			have = append(have, p)
		}
		res[strconv.Itoa(c.ID)] = have
	}
	writeJSON(t, os.Getenv("SWEEP_OUT"), res)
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
	var headOK, baseOK, regress int
	var failing, regressions []sweepCase
	for _, c := range cs {
		id := strconv.Itoa(c.ID)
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
	t.Logf("cases %d: head = pdfTeX %d; base = pdfTeX %d; base = pdfTeX but head differs %d",
		len(cs), headOK, baseOK, regress)
	if dir := os.Getenv("SWEEP_FAIL"); dir != "" {
		writeJSON(t, filepath.Join(dir, "floatsweep_head_differs.json"), failing)
		writeJSON(t, filepath.Join(dir, "floatsweep_regressions.json"), regressions)
	}
	if regress != 0 {
		t.Errorf("%d regressions against the baseline", regress)
	}
}
