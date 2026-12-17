package engine

import (
	_ "embed"
	"strings"
	"sync"
)

// lastSizeWinsFixture holds pdflatex (TeX Live 2025, Debian) \the\baselineskip for every class
// of the TeX Live tree that calls \ProcessOptions* or loads memoir, plus article, report, book,
// elsarticle and llncs, each with [12pt,10pt] and [12pt,11pt]. One row per class and option list:
// "class [12pt,10pt] [BS12.0pt]".
//
//go:embed testdata/lastsizewins-texlive.txt
var lastSizeWinsFixture string

var (
	measuredOnce  sync.Once
	measuredLast  map[string]bool // 12.0pt and 13.6pt: the last size named wins
	measuredLarge map[string]bool // 14.5pt for both: the largest size named wins
)

// measuredSizeRule consults the pdflatex measurements before any reading of the class source:
// they are what the engine must reproduce, and the source scan is only a proxy for them (a class
// that loads memoir through \LoadClass has no star of its own, a class such as usthesis calls the
// star and still gives the largest size). It reports (lastWins, known).
func measuredSizeRule(name string) (lastWins, known bool) {
	measuredOnce.Do(func() {
		rows := map[string][2]string{}
		for _, line := range strings.Split(lastSizeWinsFixture, "\n") {
			if line == "" || line[0] == '#' {
				continue
			}
			class, rest, _ := strings.Cut(line, " ")
			opts, bs, _ := strings.Cut(rest, " ")
			m := rows[class]
			switch opts {
			case "[12pt,10pt]":
				m[0] = bs
			case "[12pt,11pt]":
				m[1] = bs
			}
			rows[class] = m
		}
		measuredLast, measuredLarge = map[string]bool{}, map[string]bool{}
		for class, m := range rows {
			switch {
			case m[0] == "[BS12.0pt]" && m[1] == "[BS13.6pt]":
				measuredLast[class] = true
			case m[0] == "[BS14.5pt]" && m[1] == "[BS14.5pt]":
				measuredLarge[class] = true
			}
		}
	})
	if measuredLast[name] {
		return true, true
	}
	return false, measuredLarge[name]
}

// maxLoadClassDepth bounds the \LoadClass chain followed to a parent class.
const maxLoadClassDepth = 4

// classCallsStarProcessOptions reports whether the class named keeps the LAST of several size
// options (the form that runs the options in the document's order, \ProcessOptions*).
//
// Order of evidence: the measured rows first (both "last wins" and "largest wins"); then, for a
// class that was not measured, its source, followed through \LoadClass to the parent class. A
// class whose source cannot be read and that was not measured is not a star class: the
// largest-size rule applies, as it does to article.
func (e *Engine) classCallsStarProcessOptions(name string) bool {
	return e.classStarDepth(name, 0)
}

func (e *Engine) classStarDepth(name string, depth int) bool {
	if last, known := measuredSizeRule(name); known {
		return last
	}
	if depth > maxLoadClassDepth {
		return false
	}
	data, _, _ := e.findTeXFile(name, []string{".cls"}) // unfound: no source, no star
	src := stripClassComments(string(data))
	if starAfterProcessOptions(src) {
		return true
	}
	for _, parent := range loadedClasses(src) {
		if parent != name && e.classStarDepth(parent, depth+1) {
			return true
		}
	}
	return false
}

// sourceCallsStarProcessOptions reports whether a class source calls \ProcessOptions*, with
// blanks or one line break between the command and the star (a blank line is a \par, not a
// star), ignoring what a % comment hides.
func sourceCallsStarProcessOptions(src string) bool {
	return starAfterProcessOptions(stripClassComments(src))
}

// stripClassComments removes % comments together with the line end they swallow, as TeX does;
// \% stays.
func stripClassComments(src string) string {
	var b strings.Builder
	for _, line := range strings.Split(src, "\n") {
		cut := false
		for i := 0; i < len(line); i++ {
			if line[i] == '\\' {
				i++ // an escaped character, including \%
				continue
			}
			if line[i] == '%' {
				line = line[:i]
				cut = true
				break
			}
		}
		b.WriteString(line)
		if !cut {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func starAfterProcessOptions(src string) bool {
	const cmd = `\ProcessOptions`
	// every part after the first follows one \ProcessOptions
	for _, after := range strings.Split(src, cmd)[1:] {
		rest := strings.TrimLeft(after, " \t\r\n")
		if !strings.HasPrefix(rest, "*") {
			continue
		}
		blanks := strings.ReplaceAll(after[:len(after)-len(rest)], "\r", "")
		blanks = strings.ReplaceAll(strings.ReplaceAll(blanks, " ", ""), "\t", "")
		if !strings.Contains(blanks, "\n\n") { // a blank line is a \par
			return true
		}
	}
	return false
}

// loadedClasses returns the class names a source loads with \LoadClass[...]{x} or
// \LoadClassWithOptions{x}.
func loadedClasses(src string) []string {
	const cmd = `\LoadClass`
	var out []string
	// every part after the first follows one \LoadClass
	for _, after := range strings.Split(src, cmd)[1:] {
		rest := strings.TrimLeft(strings.TrimPrefix(after, "WithOptions"), " \t\r\n")
		if strings.HasPrefix(rest, "[") {
			_, tail, ok := strings.Cut(rest, "]")
			if !ok {
				continue
			}
			rest = strings.TrimLeft(tail, " \t\r\n")
		}
		if !strings.HasPrefix(rest, "{") {
			continue
		}
		name, _, ok := strings.Cut(rest[1:], "}")
		if !ok {
			continue
		}
		if name = strings.TrimSpace(name); name != "" {
			out = append(out, name)
		}
	}
	return out
}
