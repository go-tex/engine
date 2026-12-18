// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package main

import (
	"bufio"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// Formats read here are the ones tex.web prints:
//
//	\tracingparagraphs  §846 (node line), §856-857 (candidate lines), §863 (passes)
//	\tracingpages       §986 (goal line), §1005 (cost line)
//
// A pdflatex log wraps its lines at max_print_line (79) characters, so a
// physical line that is exactly that long is joined to the next when the next
// does not itself start a record. The same parser reads gotex's stderr, which
// is not wrapped.
const maxPrintLine = 79

// maxLineBytes bounds one physical line: a log is untrusted input and a
// single line must not be allowed to exhaust memory.
const maxLineBytes = 1 << 20

var (
	reGoal = regexp.MustCompile(`^%% goal height=(\S+), max depth=(\S+)$`)
	reCost = regexp.MustCompile(`^% t=(.*?) g=(\S+) b=(\S+) p=(-?\d+) c=([^#\s]+)(#?)$`)
	rePass = regexp.MustCompile(`^@(firstpass|secondpass|emergencypass)$`)
	reCand = regexp.MustCompile(`^@(\\[A-Za-z]+)? via @@(\d+) b=(\S+) p=(-?\d+) d=(\S+)$`)
	reNode = regexp.MustCompile(`^@@(\d+): line (\d+)\.(\d)(-)? t=(-?\d+) -> @@(\d+)$`)
)

// PageLine is one `% t=.. g=.. b=.. p=.. c=..#` record.
type PageLine struct {
	T, G, B, P, C string
	Best          bool // the trailing # : this break is the best so far
	Src           int  // 1-based physical line in the log
}

func (l PageLine) String() string {
	m := ""
	if l.Best {
		m = "#"
	}
	return "% t=" + l.T + " g=" + l.G + " b=" + l.B + " p=" + l.P + " c=" + l.C + m
}

// Page is everything traced between one `%% goal` line and the next.
type Page struct {
	Goal, MaxDepth string
	Src            int
	Lines          []PageLine
}

// Cand is one `@ via @@n b=.. p=.. d=..` line: a feasible (or starred) way to
// reach a break from active node From.
type Cand struct {
	Kind    string // "" for glue, else `\penalty`, `\discretionary`, `\kern`, `\math`, `\par`
	From    int
	B, P, D string
	Src     int
}

func (c Cand) String() string {
	return "@" + c.Kind + " via @@" + strconv.Itoa(c.From) + " b=" + c.B + " p=" + c.P + " d=" + c.D
}

// Node is a `@@n: line l.f t=.. -> @@m` line: an active node that survived.
type Node struct {
	Serial, Line, Fit int
	Hyphen            bool
	T                 int
	Prev              int
	Src               int
}

func (n Node) String() string {
	h := ""
	if n.Hyphen {
		h = "-"
	}
	return "@@" + strconv.Itoa(n.Serial) + ": line " + strconv.Itoa(n.Line) + "." + strconv.Itoa(n.Fit) + h +
		" t=" + strconv.Itoa(n.T) + " -> @@" + strconv.Itoa(n.Prev)
}

// Break is one candidate breakpoint: the text TeX printed up to it, the
// candidate lines tried there, and the active nodes it created.
type Break struct {
	Text  string
	Cands []Cand
	Nodes []Node
}

// Pass is one of @firstpass, @secondpass, @emergencypass.
type Pass struct {
	Name   string
	Src    int
	Breaks []Break
}

// Paragraph is the passes TeX ran over one paragraph.
type Paragraph struct {
	Passes []Pass
}

// Trace is a parsed log.
type Trace struct {
	Pages      []Page
	Paragraphs []Paragraph
}

// unwrap joins physical lines that the 79-column wrap split. A line is a
// continuation only when its predecessor was exactly maxPrintLine long and it
// does not itself begin a record.
func startsRecord(s string) bool {
	return strings.HasPrefix(s, "@") || strings.HasPrefix(s, "%")
}

// passComplete reports whether a pass reached the end of the paragraph with a
// feasible final break (a node created at `@\par`): TeX then stops, so a
// following @secondpass belongs to the NEXT paragraph.
func passComplete(p Pass) bool {
	if len(p.Breaks) == 0 {
		return false
	}
	b := p.Breaks[len(p.Breaks)-1]
	if len(b.Nodes) == 0 {
		return false
	}
	for _, c := range b.Cands {
		if c.Kind == `\par` {
			return true
		}
	}
	return false
}

// Parse reads a log. It never fails on content: lines that match no record are
// either paragraph text (inside a paragraph) or ignored.
func Parse(r io.Reader) (*Trace, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), maxLineBytes)
	type phys struct {
		s   string
		src int
	}
	var lines []phys
	n := 0
	for sc.Scan() {
		n++
		s := strings.TrimRight(sc.Text(), "\r")
		if k := len(lines); k > 0 && len([]rune(lines[k-1].s)) == maxPrintLine && !startsRecord(s) &&
			(startsRecord(lines[k-1].s)) {
			lines[k-1].s += s
			continue
		}
		lines = append(lines, phys{s, n})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}

	t := &Trace{}
	var para *Paragraph
	var pass *Pass
	var brk *Break
	pending := ""
	afterNode := false
	closePass := func() {
		if pass != nil && para != nil {
			para.Passes = append(para.Passes, *pass)
		}
		pass, brk = nil, nil
	}
	closePara := func() {
		closePass()
		if para != nil && len(para.Passes) > 0 {
			t.Paragraphs = append(t.Paragraphs, *para)
		}
		para = nil
	}
	for _, p := range lines {
		s := p.s
		if m := reGoal.FindStringSubmatch(s); m != nil {
			t.Pages = append(t.Pages, Page{Goal: m[1], MaxDepth: m[2], Src: p.src})
			continue
		}
		if m := reCost.FindStringSubmatch(s); m != nil {
			if len(t.Pages) == 0 {
				continue // a cost line with no goal line before it: nothing to attach to
			}
			pg := &t.Pages[len(t.Pages)-1]
			pg.Lines = append(pg.Lines, PageLine{T: m[1], G: m[2], B: m[3], P: m[4], C: m[5], Best: m[6] == "#", Src: p.src})
			continue
		}
		if m := rePass.FindStringSubmatch(s); m != nil {
			// @firstpass opens a paragraph; a later pass joins it unless the
			// previous paragraph is already complete (pretolerance<0 starts
			// directly at @secondpass).
			closePass()
			if m[1] == "firstpass" || para == nil || len(para.Passes) == 0 || passComplete(para.Passes[len(para.Passes)-1]) {
				closePara()
				para = &Paragraph{}
			}
			pass = &Pass{Name: m[1], Src: p.src}
			pending, afterNode = "", true
			continue
		}
		if pass == nil {
			continue
		}
		if m := reCand.FindStringSubmatch(s); m != nil {
			if brk == nil || afterNode || pending != "" {
				pass.Breaks = append(pass.Breaks, Break{Text: pending})
				brk = &pass.Breaks[len(pass.Breaks)-1]
				pending = ""
			}
			afterNode = false
			from, _ := strconv.Atoi(m[2])
			brk.Cands = append(brk.Cands, Cand{Kind: m[1], From: from, B: m[3], P: m[4], D: m[5], Src: p.src})
			continue
		}
		if m := reNode.FindStringSubmatch(s); m != nil {
			if brk == nil {
				pass.Breaks = append(pass.Breaks, Break{Text: pending})
				pending = ""
			}
			brk = &pass.Breaks[len(pass.Breaks)-1]
			a := func(i int) int { v, _ := strconv.Atoi(m[i]); return v }
			brk.Nodes = append(brk.Nodes, Node{Serial: a(1), Line: a(2), Fit: a(3), Hyphen: m[4] == "-", T: a(5), Prev: a(6), Src: p.src})
			afterNode = true
			continue
		}
		if strings.HasPrefix(s, "@") || strings.TrimSpace(s) == "" {
			continue
		}
		// paragraph text printed by short_display
		if pending != "" {
			pending += " "
		}
		pending += strings.TrimSpace(s)
	}
	closePara()
	return t, nil
}
