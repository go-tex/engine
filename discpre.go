// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

// discPreCloses reports whether the braced pre-break list of a \discretionary that
// starts at the next token has its closing brace before the input ends.
//
// The list is executed (see the "discretionary" primitive), and an unclosed one
// would run the rest of the document inside it. A brace that TeX itself takes as a
// character code does not close the list: after \char the backtick makes the NEXT
// token a number (tex.web §442, scan_int reads one token after "`"), so
// \discretionary{\char`}{}{} leaves the list open.
//
// The tokens are read raw and put back. When the list closes they go back whole
// and the primitive runs it. When it does not, the opening brace is dropped and
// the rest goes back as ordinary input; false is returned and the caller reports.
// A next token that is not an opening brace is left where it was and reported as
// closing: the primitive then finds no list at all.
func (e *Engine) discPreCloses() bool {
	var read []tok
	closed := false
	depth := 0
	const (
		plain = iota
		afterChar
		afterBacktick
	)
	state := plain
scan:
	for {
		t, ok := e.getNext()
		if !ok {
			break
		}
		read = append(read, t)
		if depth == 0 {
			if !t.cs_ && t.cat == catSpace {
				continue
			}
			if t.cs_ || t.cat != catBegin {
				closed = true // not a braced list: nothing to scan
				break scan
			}
			depth = 1
			continue
		}
		switch state {
		case afterBacktick:
			state = plain
			continue
		case afterChar:
			state = plain
			if !t.cs_ && t.ch == '`' {
				state = afterBacktick
				continue
			}
		}
		switch {
		case t.cs_ && t.cs == "char":
			state = afterChar
		case !t.cs_ && t.cat == catBegin:
			depth++
		case !t.cs_ && t.cat == catEnd:
			depth--
			if depth == 0 {
				closed = true
				break scan
			}
		}
	}
	if !closed {
		// Drop the unmatched opening brace (the leading space tokens stay).
		for i, t := range read {
			if !t.cs_ && t.cat == catBegin {
				read = append(read[:i:i], read[i+1:]...)
				break
			}
		}
	}
	e.push(read)
	return closed
}
