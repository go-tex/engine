// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import "testing"

// BenchmarkMovingArguments compiles a plain article whose headings and captions
// all go through the moving-argument path, so the cost of setting \protect for it
// shows in allocs/op.
func BenchmarkMovingArguments(b *testing.B) {
	src := []byte(`\documentclass{article}\begin{document}` +
		`\section{One}Text.\subsection{Two \emph{em}}Text.\section{Three}Text.` +
		`\begin{figure}\caption{A caption}\end{figure}\clearpage\tableofcontents\listoffigures\end{document}`)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if _, err := compile(src, Options{Lenient: true}); err != nil {
			b.Fatal(err)
		}
	}
}
