package engine

import (
	"os"
	"strings"
	"testing"
)

// \ProcessOptions runs the class's DECLARED options in declaration order (ltclass.dtx
// \@options), whatever order the document wrote them in; \ProcessOptions* runs them in
// the order the document wrote them. Options the class never declared come after, in
// the document's order, through \DeclareOption*.
//
// The largest-declared-size rule follows the same switch: a class that calls
// \ProcessOptions* keeps the LAST size named. pdfTeX (TeX Live 2025) \the\baselineskip with
// memoir.cls (:702 \ProcessOptions*): [12pt,10pt] 12.0pt, [12pt,11pt] 13.6pt, [10pt,12pt]
// 14.5pt; with a plain \ProcessOptions the largest wins (article [12pt,10pt] 14.5pt).
func TestProcessOptionsStarKeepsTheLastSize(t *testing.T) {
	sizes := `\DeclareOption{10pt}{}\DeclareOption{11pt}{}\DeclareOption{12pt}{}`
	withTempDir(t, map[string]string{
		"plainsz.cls": sizes + `\ProcessOptions\relax`,
		"starsz.cls":  sizes + `\ProcessOptions*\relax`,
	}, func() {
		for _, c := range []struct{ class, opts, want string }{
			{"starsz", "12pt,10pt", "[BS12.0pt]"},
			{"starsz", "12pt,11pt", "[BS13.6pt]"},
			{"starsz", "10pt,12pt", "[BS14.5pt]"},
			{"plainsz", "12pt,10pt", "[BS14.5pt]"},
			{"plainsz", "12pt,11pt", "[BS14.5pt]"},
		} {
			out, _ := runLaTeX(t, `\documentclass[`+c.opts+`]{`+c.class+`}\begin{document}\typeout{[BS\the\baselineskip]}\end{document}`)
			if !strings.Contains(out, c.want) {
				t.Errorf("%s [%s]: %q, want %s", c.class, c.opts, out, c.want)
			}
		}
	})
}

// The measured configuration: memoir.cls is NOT on the path (TEXINPUTS unset, nothing in the
// working directory). The engine cannot read the class source, so it must not apply the
// largest-size rule to a class pdfTeX treats as last-size-wins: memoir [12pt,10pt] is 12.0pt
// and [12pt,11pt] is 13.6pt, while the classes pdfTeX gives 14.5pt for both (elsarticle,
// llncs: not on the path either) keep the largest-size rule.
func TestUnfoundLastSizeWinsClassKeepsTheLastSize(t *testing.T) {
	withTempDir(t, map[string]string{}, func() {
		for _, c := range []struct{ class, opts, want string }{
			{"memoir", "12pt,10pt", "[BS12.0pt]"},
			{"memoir", "12pt,11pt", "[BS13.6pt]"},
			{"memoir", "10pt,12pt", "[BS14.5pt]"},
			{"msu-thesis", "12pt,10pt", "[BS12.0pt]"},
			{"msu-thesis", "12pt,11pt", "[BS13.6pt]"},
			{"elsarticle", "12pt,10pt", "[BS14.5pt]"},
			{"elsarticle", "12pt,11pt", "[BS14.5pt]"},
			{"llncs", "12pt,11pt", "[BS14.5pt]"},
		} {
			out, _ := runLaTeX(t, `\documentclass[`+c.opts+`]{`+c.class+`}\begin{document}\typeout{[BS\the\baselineskip]}\end{document}`)
			if !strings.Contains(out, c.want) {
				t.Errorf("%s [%s]: %q, want %s", c.class, c.opts, out, c.want)
			}
		}
	})
}

// A class source calls \ProcessOptions* when the star follows on the next line, and a
// commented-out call does not count.
func TestSourceCallsStarProcessOptions(t *testing.T) {
	for _, c := range []struct {
		src  string
		want bool
	}{
		{`\ProcessOptions*\relax`, true},
		{"\\ProcessOptions \t*\\relax", true},
		{"\\ProcessOptions\n*\\relax", true},
		{"\\ProcessOptions\r\n  *\\relax", true},
		{`\ProcessOptions\relax`, false},
		{`\ProcessOptionsBeamer*`, false},
		{"% \\ProcessOptions*\n\\ProcessOptions\\relax", false},
		{"\\ProcessOptions\\relax % \\ProcessOptions*", false},
		{"\\def\\x{\\%}\\ProcessOptions*", true},
		{"\\ProcessOptions\\relax\n\\ProcessOptions*", true},
		{``, false},
	} {
		if got := sourceCallsStarProcessOptions(c.src); got != c.want {
			t.Errorf("%q: %v, want %v", c.src, got, c.want)
		}
	}
}

// lastSizeWinsClasses is the set measured with pdflatex, not a list that drifted.
func TestLastSizeWinsClassesMatchTeXLive(t *testing.T) {
	data, err := os.ReadFile("testdata/lastsizewins-texlive.txt")
	if err != nil {
		t.Fatal(err)
	}
	measured := map[string][2]string{}
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" || line[0] == '#' {
			continue
		}
		name, rest, _ := strings.Cut(line, " ")
		opts, bs, _ := strings.Cut(rest, " ")
		m := measured[name]
		switch opts {
		case "[12pt,10pt]":
			m[0] = bs
		case "[12pt,11pt]":
			m[1] = bs
		default:
			t.Fatalf("unexpected row %q", line)
		}
		measured[name] = m
	}
	want := map[string]bool{}
	for name, m := range measured {
		if m[0] == "[BS12.0pt]" && m[1] == "[BS13.6pt]" {
			want[name] = true
		}
	}
	if len(want) != len(lastSizeWinsClasses) {
		t.Errorf("lastSizeWinsClasses has %d classes, the TeX Live measurement %d", len(lastSizeWinsClasses), len(want))
	}
	for name := range want {
		if !lastSizeWinsClasses[name] {
			t.Errorf("%s is last-size-wins in TeX Live but missing from lastSizeWinsClasses", name)
		}
	}
	for name := range lastSizeWinsClasses {
		if !want[name] {
			t.Errorf("%s is in lastSizeWinsClasses but TeX Live does not measure it last-size-wins", name)
		}
	}
}

func TestProcessOptionsOrder(t *testing.T) {
	decl := `\DeclareOption{a}{\message{[RUN-a]}}\DeclareOption{b}{\message{[RUN-b]}}` +
		`\DeclareOption*{\message{[RUN-\CurrentOption]}}`
	withTempDir(t, map[string]string{
		"plain.cls": decl + `\ProcessOptions\relax`,
		"star.cls":  decl + `\ProcessOptions*\relax`,
	}, func() {
		for _, c := range []struct{ class, want string }{
			{"plain", "[RUN-a][RUN-b][RUN-z]"},
			{"star", "[RUN-z][RUN-b][RUN-a]"},
		} {
			out, _ := runLaTeX(t, `\documentclass[z,b,a]{`+c.class+`}`)
			if got := strings.ReplaceAll(strings.ReplaceAll(out, "\n", ""), " ", ""); !strings.Contains(got, c.want) {
				t.Errorf("%s with [z,b,a]: %q, want %s in that order", c.class, out, c.want)
			}
		}
	})
}
