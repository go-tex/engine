package engine

import "strings"

// storedSpaces are format.go's spacing commands, with their widths in ems. They
// are \protected, so a text that LaTeX stores for later — a label, a
// cross-reference name, a contents title — keeps each of them by NAME, as
// latex.ltx's robust ones are kept in the .aux file (\label writes through
// \protected@write, latex.ltx:13331).
var storedSpaces = []struct {
	name string
	em   float64
}{
	{",", .16667}, {":", .22222}, {";", .27778}, {"!", -.16667},
	{"thinspace", .16667}, {"enspace", .5}, {"negthinspace", -.16667},
}

// storedSpacing reads those names back, in characters made from a stored string,
// as the commands they are. Everything else stays the characters it was. A
// command word was written with a space behind it, which is taken with it, and
// its name is matched whatever its case: cleveref's other case of a \crefname is
// made by uppercasing the whole stored text.
func storedSpacing(ts []tok) []tok {
	out := make([]tok, 0, len(ts))
	for i := 0; i < len(ts); i++ {
		if ts[i].cs_ || ts[i].ch != '\\' {
			out = append(out, ts[i])
			continue
		}
		if i+1 < len(ts) && ts[i+1].ch == '\\' {
			out = append(out, ts[i], ts[i+1])
			i++
			continue
		}
		name, width := storedSpaceAt(ts[i+1:])
		if width == 0 {
			out = append(out, ts[i])
			continue
		}
		out = append(out, csTok(name))
		i += width
	}
	return out
}

// storedSpaceAt returns the spacing command whose written name starts ts, and the
// number of characters it takes; 0 if none does.
func storedSpaceAt(ts []tok) (string, int) {
	for _, s := range storedSpaces {
		written := s.name
		if isWord(written) {
			written += " "
		}
		if len(ts) < len(written) {
			continue
		}
		var b strings.Builder
		for _, t := range ts[:len(written)] {
			b.WriteRune(t.ch)
		}
		if strings.EqualFold(b.String(), written) {
			return s.name, len(written)
		}
	}
	return "", 0
}

// storedSpaceKern is the kern a spacing command stands for, at a font size in
// points: what a stored text set without the macro machinery needs.
func storedSpaceKern(name string, size float64) kernNode {
	var em float64
	for _, s := range storedSpaces {
		if s.name == name {
			em = s.em
		}
	}
	return kernNode{width: int(em * size * float64(unity)), space: em > 0}
}

// pushStored is pushString for a text that was stored by LaTeX.
func (e *Engine) pushStored(s string) { e.push(storedSpacing(otherToks(s))) }
