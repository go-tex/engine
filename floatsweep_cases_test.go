// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

// The float-placement sweep of go-tex/engine#1032, without pdfTeX: the cases, the engine
// runner and the committed oracle. pdfTeX's page of every float is a field of
// testdata/floatsweep/floatsweep_cases.json, written once by the pdftexsweep-tagged
// TestSweepGenerate (floatsweep_test.go), so this test needs no TeX installation.

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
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
	FpFrac   string       `json:"fpfrac,omitempty"` // \floatpagefraction, when not the default
	FpSep    int          `json:"fpsep,omitempty"`  // \@fpsep in pt, when not the class's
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
	if c.FpFrac != "" {
		fmt.Fprintf(&b, `\renewcommand{\floatpagefraction}{%s}`, c.FpFrac)
	}
	if c.FpSep != 0 {
		fmt.Fprintf(&b, `\makeatletter\@fpsep=%dpt\makeatother`, c.FpSep)
	}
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

// genSweepCases is the first family: n random sequences of one to four floats with the
// plain specs, seed 1032. Its output must not change, or the committed pdfTeX pages stop
// describing it.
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

// genSweepPageCases is the second family (go-tex/engine#1033 reviewer note 3): runs of two
// to six floats of 60 to 300pt whose specs are [p], [tbp] and [!tbp], so that the page start
// replays a deferred list through \@tryfcolumn and a float page is made (or refused) by
// \@fpmin and \@fpsep. Half of the cases carry a \floatpagefraction of .35 to .8 and a third
// an \@fpsep of 4, 20 or 30pt. Seed 1033; ids follow those of the first family.
func genSweepPageCases(n, firstID int) []sweepCase {
	r := rand.New(rand.NewSource(1033))
	pick := func(s []string) string { return s[r.Intn(len(s))] }
	poss := []string{"p", "tbp", "tbp", "!tbp", "p", "tb"}
	envs := []string{"figure", "table"}
	var cs []sweepCase
	for i := 0; i < n; i++ {
		c := sweepCase{
			ID: firstID + i, Total: 1 + r.Intn(4), Top: 1 + r.Intn(2), Bot: 1 + r.Intn(2),
			TopFrac:  pick([]string{"0.7", "0.5", "0.9"}),
			BotFrac:  pick([]string{"0.3", "0.5"}),
			TextFrac: pick([]string{"0.2", "0.1", "0.3"}),
		}
		if r.Intn(2) == 0 {
			c.FpFrac = pick([]string{"0.35", "0.5", "0.65", "0.8"})
		}
		if r.Intn(3) == 0 {
			c.FpSep = []int{4, 20, 30}[r.Intn(3)]
		}
		used := map[int]bool{}
		for k := 2 + r.Intn(5); k > 0; k-- {
			h := 60 + r.Intn(241)
			for used[h] {
				h = 60 + r.Intn(241)
			}
			used[h] = true
			gap := r.Intn(8)
			if len(c.Floats) == 0 {
				gap = 5 + r.Intn(30)
			}
			c.Floats = append(c.Floats, sweepFloat{pick(envs), pick(poss), h, gap})
		}
		cs = append(cs, c)
	}
	return cs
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

// sweepEnginePages paginates every case with this checkout's engine: the page of each
// float, 0 for a float that was not found.
func sweepEnginePages(t *testing.T, cs []sweepCase) map[string][]int {
	t.Helper()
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
	return res
}

// sweepOracleProblems judges the committed oracle files themselves, before any engine run:
// every case needs a recorded entry with exactly one page per float, a page is 1 or more (0
// is "float not found", an answer that was never a page), no entry may name a case that does
// not exist, and a case's pdfTeX pages hold one page per float as well.
//
// Three more rules come from the document and from LaTeX. Case ids are unique (the recorded
// file is keyed by id, so a repeat would answer for two cases). A page cannot lie beyond the
// document's end: the document is the gap lines before the floats plus 150 closing lines, and
// every page holds at least one line of 10pt or one float, so it has at most
// floats + ceil(lines/10) pages (the bound is loose on purpose: it refuses nonsense, not a
// near miss). And floats of one type keep their order (latex.ltx \@testfp, \@addtocurcol: a
// float cannot pass an earlier deferred one of its own type), so within one environment the
// pages never decrease; both the pdfTeX pages and the recorded ones are held to it.
func sweepOracleProblems(cs []sweepCase, want map[string][]int) []string {
	var out []string
	ids := map[string]bool{}
	for _, c := range cs {
		id := strconv.Itoa(c.ID)
		if ids[id] {
			out = append(out, fmt.Sprintf("case %d: id used by more than one case", c.ID))
		}
		ids[id] = true
		lines := 150
		for _, f := range c.Floats {
			lines += f.Gap
		}
		last := len(c.Floats) + (lines+9)/10
		order := func(what string, pages []int) {
			if len(pages) != len(c.Floats) {
				return // the length is reported separately
			}
			prev := map[string]int{}
			for i, p := range pages {
				if p > last {
					out = append(out, fmt.Sprintf("case %d: %s page %d beyond the document's %d at most", c.ID, what, p, last))
				}
				env := c.Floats[i].Env
				if p < prev[env] {
					out = append(out, fmt.Sprintf("case %d: %s page %d of a %s before an earlier %s on page %d: LaTeX keeps floats of one type in order",
						c.ID, what, p, env, env, prev[env]))
				}
				prev[env] = max(prev[env], p)
			}
		}
		if len(c.PdfTeX) != len(c.Floats) {
			out = append(out, fmt.Sprintf("case %d: %d pdfTeX pages for %d floats", c.ID, len(c.PdfTeX), len(c.Floats)))
		}
		for _, p := range c.PdfTeX {
			if p < 1 {
				out = append(out, fmt.Sprintf("case %d: pdfTeX page %d", c.ID, p))
			}
		}
		order("pdfTeX", c.PdfTeX)
		w, ok := want[id]
		if !ok {
			out = append(out, fmt.Sprintf("case %d: no recorded entry", c.ID))
			continue
		}
		if len(w) != len(c.Floats) {
			out = append(out, fmt.Sprintf("case %d: recorded %d pages for %d floats", c.ID, len(w), len(c.Floats)))
		}
		for _, p := range w {
			if p < 1 {
				out = append(out, fmt.Sprintf("case %d: recorded page %d (float not found)", c.ID, p))
			}
		}
		order("recorded", w)
	}
	for id := range want {
		if !ids[id] {
			out = append(out, "recorded entry "+id+" names no case")
		}
	}
	sort.Strings(out)
	return out
}

// TestSweepOracleRefusesMalformedFiles proves sweepOracleProblems can fail: the committed
// files pass, and a copy mutated each way the oracle can rot is refused.
func TestSweepOracleRefusesMalformedFiles(t *testing.T) {
	dir := filepath.Join("testdata", "floatsweep")
	var cs []sweepCase
	var want map[string][]int
	readJSON(t, filepath.Join(dir, "floatsweep_cases.json"), &cs)
	readJSON(t, filepath.Join(dir, "floatsweep_expected.json"), &want)
	if p := sweepOracleProblems(cs, want); len(p) != 0 {
		t.Fatalf("the committed oracle is malformed: %v", p)
	}
	// Every mutation runs on a deep copy and at three places, the first, a middle and the last
	// case, so a check that only looks at cs[0] (or stops early) is caught.
	deep := func() ([]sweepCase, map[string][]int) {
		c2 := make([]sweepCase, len(cs))
		for i, c := range cs {
			c2[i] = c
			c2[i].PdfTeX = append([]int(nil), c.PdfTeX...)
		}
		m := map[string][]int{}
		for k, v := range want {
			m[k] = append([]int(nil), v...)
		}
		return c2, m
	}
	// swappable finds, from index i on (wrapping), a case with two floats of one type on
	// different pages in both oracles, and the indices of that pair: swapping their pages
	// makes a type's pages decrease.
	swappable := func(i int) (idx, a, b int) {
		for n := 0; n < len(cs); n++ {
			k := (i + n) % len(cs)
			c := cs[k]
			w := want[strconv.Itoa(c.ID)]
			for x := range c.Floats {
				for y := x + 1; y < len(c.Floats); y++ {
					if c.Floats[x].Env == c.Floats[y].Env && c.PdfTeX[x] < c.PdfTeX[y] && w[x] < w[y] {
						return k, x, y
					}
				}
			}
		}
		t.Fatal("no case with two floats of one type on different pages: the order rule cannot be tried")
		return
	}
	for _, at := range []int{0, len(cs) / 2, len(cs) - 1} {
		id := strconv.Itoa(cs[at].ID)
		type mutation func(c []sweepCase, m map[string][]int)
		for name, mutate := range map[string]mutation{
			"a zero page":     func(c []sweepCase, m map[string][]int) { m[id][0] = 0 },
			"a page too many": func(c []sweepCase, m map[string][]int) { m[id] = append(m[id], 1) },
			"a page too few":  func(c []sweepCase, m map[string][]int) { m[id] = m[id][:len(m[id])-1] },
			"an empty entry":  func(c []sweepCase, m map[string][]int) { m[id] = nil },
			"a missing entry": func(c []sweepCase, m map[string][]int) { delete(m, id) },
			"an orphan entry": func(c []sweepCase, m map[string][]int) { m["999999"] = []int{1} },
			"a negative page": func(c []sweepCase, m map[string][]int) { m[id][0] = -1 },
			"a page past the end": func(c []sweepCase, m map[string][]int) {
				m[id][0] = 1000
			},
			"a pdfTeX zero page":     func(c []sweepCase, m map[string][]int) { c[at].PdfTeX[0] = 0 },
			"a pdfTeX negative page": func(c []sweepCase, m map[string][]int) { c[at].PdfTeX[0] = -3 },
			"a pdfTeX page past the end": func(c []sweepCase, m map[string][]int) {
				c[at].PdfTeX[len(c[at].PdfTeX)-1] = 1000
			},
			"a pdfTeX page too few": func(c []sweepCase, m map[string][]int) {
				c[at].PdfTeX = c[at].PdfTeX[:len(c[at].PdfTeX)-1]
			},
			"a duplicate id": func(c []sweepCase, m map[string][]int) {
				c[at].ID = c[(at+1)%len(c)].ID
			},
			"pdfTeX pages of one type out of order": func(c []sweepCase, m map[string][]int) {
				k, x, y := swappable(at)
				c[k].PdfTeX[x], c[k].PdfTeX[y] = c[k].PdfTeX[y], c[k].PdfTeX[x]
			},
			"recorded pages of one type out of order": func(c []sweepCase, m map[string][]int) {
				k, x, y := swappable(at)
				w := m[strconv.Itoa(c[k].ID)]
				w[x], w[y] = w[y], w[x]
			},
		} {
			c, m := deep()
			mutate(c, m)
			if len(sweepOracleProblems(c, m)) == 0 {
				t.Errorf("case index %d, %s: the oracle check accepted it", at, name)
			}
		}
	}
}

// TestSweepOracleCallsItsCheck is the guard behind the check: sweepOracleProblems judges the
// files only if TestSweepOracle calls it, and a call deleted from that test would leave every
// other test green. The test's own source is parsed and must call it.
func TestSweepOracleCallsItsCheck(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "floatsweep_cases_test.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var calls int
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || fd.Name.Name != "TestSweepOracle" {
			continue
		}
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			if ce, ok := n.(*ast.CallExpr); ok {
				if id, ok := ce.Fun.(*ast.Ident); ok && id.Name == "sweepOracleProblems" {
					calls++
				}
			}
			return true
		})
	}
	if calls == 0 {
		t.Error("TestSweepOracle does not call sweepOracleProblems: the oracle files are not judged")
	}
}

// TestSweepOracle runs the committed sweep cases through the engine and holds every one to
// two committed answers: pdfTeX's (the cases file) and the engine's own as of the commit
// that wrote floatsweep_expected.json. A case must land where pdfTeX does or where the
// engine was recorded to, so a case that agrees with pdfTeX cannot start to differ, and a
// recorded difference (go-tex/engine#1035) cannot move without the file being rewritten
// (SWEEP_WRITE_EXPECTED=1). The test cannot pass empty: no cases, or no case compared, fail
// it, and the one way to skip (-short) says how many cases it left uncompared.
func TestSweepOracle(t *testing.T) {
	dir := filepath.Join("testdata", "floatsweep")
	var cs []sweepCase
	readJSON(t, filepath.Join(dir, "floatsweep_cases.json"), &cs)
	if len(cs) == 0 {
		t.Fatal("floatsweep_cases.json holds no case: the sweep would pass without comparing anything")
	}
	if testing.Short() {
		t.Skipf("-short: %d sweep cases left uncompared against the committed pdfTeX pages", len(cs))
	}
	have := sweepEnginePages(t, cs)
	expPath := filepath.Join(dir, "floatsweep_expected.json")
	if os.Getenv("SWEEP_WRITE_EXPECTED") != "" {
		writeJSON(t, expPath, have)
	}
	var want map[string][]int
	readJSON(t, expPath, &want)
	for _, p := range sweepOracleProblems(cs, want) {
		t.Error(p)
	}
	var compared, agree, pinned int
	for _, c := range cs {
		if len(c.PdfTeX) == 0 {
			t.Errorf("case %d carries no pdfTeX pages", c.ID)
			continue
		}
		id := strconv.Itoa(c.ID)
		compared++
		got := fmt.Sprint(have[id])
		switch {
		case got == fmt.Sprint(c.PdfTeX):
			agree++
		case got == fmt.Sprint(want[id]):
			pinned++
		default:
			t.Errorf("case %d: engine %v, pdfTeX %v, recorded %v: %s", c.ID, have[id], c.PdfTeX, want[id], c.doc(false))
		}
	}
	if compared == 0 {
		t.Fatal("0 sweep cases compared")
	}
	t.Logf("%d cases compared: %d agree with pdfTeX, %d differ as recorded (go-tex/engine#1035)", compared, agree, pinned)
	if agree < compared/2 {
		t.Errorf("only %d of %d cases agree with pdfTeX", agree, compared)
	}
}
