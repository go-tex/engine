// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"bytes"
	"strings"
	"testing"
)

// The named integer parameters are count registers, so a source that names a
// register by number reaches one of them. Which one has to be the same in every
// run: they were allocated while ranging over a map, and a paper whose package
// does \global\advance\count11 by-3 changed a different parameter each time.
func TestTheSameSourceGivesTheSamePDF(t *testing.T) {
	src := []byte(`\documentclass{article}\begin{document}` +
		`\global\advance\count11 by-3 ` +
		`\the\count11, \the\count12, \the\count13, \the\count20, \the\count40.` +
		`\end{document}`)
	compile := func() []byte {
		var b bytes.Buffer
		if _, err := CompileToPDF(src, Options{}, &b); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	first := compile()
	for i := 1; i < 40; i++ {
		if !bytes.Equal(compile(), first) {
			t.Fatalf("compile %d gave a different PDF from compile 0", i)
		}
	}
}

// Two write streams may be open on one file name. Which of them is read back must
// not depend on map order.
func TestAFileOpenOnTwoStreamsReadsTheSameEveryTime(t *testing.T) {
	e := New()
	e.outName = map[int]string{}
	e.outStream = map[int]*strings.Builder{}
	for n, text := range []string{"zero", "one", "two", "three"} {
		e.outName[n] = "f.toc"
		b := &strings.Builder{}
		b.WriteString(text)
		e.outStream[n] = b
	}
	for i := 0; i < 100; i++ {
		if s, ok := e.fileAtEnd("f.toc"); !ok || s != "zero" {
			t.Fatalf("call %d: got %q %v, want the lowest stream", i, s, ok)
		}
	}
}
