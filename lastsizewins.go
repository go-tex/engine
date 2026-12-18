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
	return classStarReach(name, func(class string) string {
		data, _, _ := e.findTeXFile(class, []string{".cls"}) // unfound: no source, no star
		return string(data)
	})
}

// classStarReach walks the \LoadClass graph breadth first from name, reading each class once
// (a visited set, so a cycle ends at once and the work is linear in the number of classes, not
// fan-out to the power of the depth) and never deeper than maxLoadClassDepth. Breadth first
// gives each class its shortest distance, so the depth bound cuts exactly what it did before.
// read returns a class's source ("" when it cannot be found).
func classStarReach(name string, read func(class string) string) bool {
	type item struct {
		name  string
		depth int
	}
	seen := map[string]bool{name: true}
	queue := []item{{name, 0}}
	for len(queue) > 0 {
		it := queue[0]
		queue = queue[1:]
		if last, known := measuredSizeRule(it.name); known {
			if last {
				return true
			}
			continue // measured as not a star class: its source does not speak
		}
		src := stripClassComments(read(it.name))
		if starAfterProcessOptions(src) {
			return true
		}
		if it.depth >= maxLoadClassDepth {
			continue
		}
		for _, parent := range loadedClasses(src) {
			if !seen[parent] {
				seen[parent] = true
				queue = append(queue, item{parent, it.depth + 1})
			}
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
	afterCut := false // the previous line ended in a comment, which swallowed its line end
	for _, line := range strings.Split(src, "\n") {
		// A line holding only blanks is a \par, because every line starts in state N: so it
		// still is one after a comment that ate the previous line end, and the two newlines a
		// \par needs here must be written out (the comment's own newline is gone).
		if afterCut && strings.TrimSpace(line) == "" {
			b.WriteString("\n\n")
			afterCut = false
			continue
		}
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
		afterCut = cut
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
