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
		{"\\ProcessOptions\n\n*\\relax", false},
		{"\\ProcessOptions \n \t\r\n*\\relax", false},
		{"\\ProcessOptions\n% note\n*\\relax", true},
		{"\\ProcessOptions%\n*\\relax", true},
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
	if string(data) != lastSizeWinsFixture {
		t.Fatal("the embedded fixture differs from the file")
	}
	for _, c := range []struct {
		name        string
		last, known bool
	}{
		{"memoir", true, true},
		{"msu-thesis", true, true},
		{"tudabeamer", true, true},
		{"usthesis", false, true},
		{"stb-thesis", false, true},
		{"article", false, true},
		{"elsarticle", false, true},
		{"llncs", false, true},
		{"no-such-class", false, false},
	} {
		last, known := measuredSizeRule(c.name)
		if last != c.last || known != c.known {
			t.Errorf("%s: measuredSizeRule = (%v, %v), want (%v, %v)", c.name, last, known, c.last, c.known)
		}
	}
	if len(measuredLast) != 9 {
		t.Errorf("%d last-wins classes measured, want 9", len(measuredLast))
	}
}

// The measured rows decide before the source scan, in both directions. msu-thesis loads memoir
// through \LoadClass and has no star of its own (msu-thesis.cls:275): pdflatex gives 12.0pt and
// 13.6pt. usthesis calls the star and pdflatex still gives 14.5pt for both.
func TestMeasuredRowsDecideBeforeTheScan(t *testing.T) {
	sizes := `\DeclareOption{10pt}{}\DeclareOption{11pt}{}\DeclareOption{12pt}{}`
	withTempDir(t, map[string]string{
		"msu-thesis.cls": sizes + "\\LoadClass[\n11pt]{memoir}\\ProcessOptions\\relax",
		"usthesis.cls":   sizes + `\ProcessOptions*\relax`,
	}, func() {
		for _, c := range []struct{ class, opts, want string }{
			{"msu-thesis", "12pt,10pt", "[BS12.0pt]"},
			{"msu-thesis", "12pt,11pt", "[BS13.6pt]"},
			{"usthesis", "12pt,10pt", "[BS14.5pt]"},
			{"usthesis", "12pt,11pt", "[BS14.5pt]"},
		} {
			out, _ := runLaTeX(t, `\documentclass[`+c.opts+`]{`+c.class+`}\begin{document}\typeout{[BS\the\baselineskip]}\end{document}`)
			if !strings.Contains(out, c.want) {
				t.Errorf("%s [%s]: %q, want %s", c.class, c.opts, out, c.want)
			}
		}
	})
}

// An unmeasured class that loads a star class through \LoadClass keeps the last size too; a
// parent that is plain does not make the child a star class.
func TestUnmeasuredClassFollowsLoadClass(t *testing.T) {
	sizes := `\DeclareOption{10pt}{}\DeclareOption{11pt}{}\DeclareOption{12pt}{}`
	withTempDir(t, map[string]string{
		"myparent.cls":   sizes + `\ProcessOptions*\relax`,
		"mychild.cls":    `\LoadClassWithOptions{myparent}`,
		"myplain.cls":    sizes + `\ProcessOptions\relax`,
		"myplainkid.cls": `\LoadClass{myplain}`,
	}, func() {
		for _, c := range []struct{ class, want string }{
			{"mychild", "[BS12.0pt]"},
			{"myplainkid", "[BS14.5pt]"},
		} {
			out, _ := runLaTeX(t, `\documentclass[12pt,10pt]{`+c.class+`}\begin{document}\typeout{[BS\the\baselineskip]}\end{document}`)
			if !strings.Contains(out, c.want) {
				t.Errorf("%s: %q, want %s", c.class, out, c.want)
			}
		}
	})
}

// The \LoadClass chain is bounded: a cycle terminates, the star four levels down is seen, the
// one five levels down is not.
func TestLoadClassChainIsBounded(t *testing.T) {
	withTempDir(t, map[string]string{
		"cyca.cls": `\LoadClass{cycb}`,
		"cycb.cls": `\LoadClass{cyca}`,
		"ch0.cls":  `\LoadClass{ch1}`,
		"ch1.cls":  `\LoadClass{ch2}`,
		"ch2.cls":  `\LoadClass{ch3}`,
		"ch3.cls":  `\LoadClass{ch4}`,
		"ch4.cls":  `\ProcessOptions*\relax`,
		"dp0.cls":  `\LoadClass{ch0}`,
	}, func() {
		e := New()
		for _, c := range []struct {
			class string
			want  bool
		}{
			{"cyca", false},
			{"ch0", true},  // ch4 is four levels down
			{"dp0", false}, // five levels down
			{"ch4", true},
		} {
			if got := e.classCallsStarProcessOptions(c.class); got != c.want {
				t.Errorf("%s: %v, want %v", c.class, got, c.want)
			}
		}
	})
}

func TestLoadedClasses(t *testing.T) {
	for _, c := range []struct {
		src  string
		want string
	}{
		{`\LoadClass{memoir}`, "memoir"},
		{"\\LoadClass[11pt, a4paper]\n {memoir}", "memoir"},
		{`\LoadClassWithOptions{article}`, "article"},
		{`\LoadClass{a}\LoadClass{b}`, "a b"},
		{`\LoadClass[oops`, ""},
		{`\LoadClass{abc`, ""},
		{`\LoadClass{ }`, ""},
		{`\LoadClass[x]{a}\LoadClass[oops`, "a"},
		{`\LoadClass[x] z{a}`, ""},
		{``, ""},
	} {
		if got := strings.Join(loadedClasses(c.src), " "); got != c.want {
			t.Errorf("%q: %q, want %q", c.src, got, c.want)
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
