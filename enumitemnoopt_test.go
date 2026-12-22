// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"reflect"
	"strings"
	"testing"
)

// doEnumitemOpt consumes the list body token first and re-pushes it as
// `<PRE> body {<POST>}`. With no option that changes anything, PRE and POST are
// empty and the output is `body {}`. An early return on "no options" would drop
// the body token and with it every \item. This pins that contract (#1060): a
// list opened with no option, with an empty [], or with only keys that set
// nothing typesets exactly as the same list without any option bracket, and
// every item's text is present.
func TestEnumitemNoEffectiveOptionsLeavesListUnchanged(t *testing.T) {
	kinds := []struct {
		name  string
		items string
		// text is the full typeset text expected for the bare list.
		text string
	}{
		{"itemize", `\item alpha\item beta\item gamma`, "•alpha•beta•gamma"},
		{"enumerate", `\item alpha\item beta\item gamma`, "1.alpha2.beta3.gamma"},
		{"description", `\item[X] alpha\item[Y] beta\item[Z] gamma`, "XalphaYbetaZgamma"},
	}
	variants := []struct{ name, opt string }{
		{"none", ``},
		{"empty", `[]`},
		{"ignored keys", `[font=\bfseries, align=left]`},
		{"unknown key", `[widest=99]`},
	}
	for _, k := range kinds {
		bare := runEI(t, `\begin{`+k.name+`}`+k.items+`\end{`+k.name+`}`)
		wantText := mvlText(bare.mvl)
		if wantText != k.text {
			t.Fatalf("%s: bare list typeset %q, want %q", k.name, wantText, k.text)
		}
		for _, w := range []string{"alpha", "beta", "gamma"} {
			if !strings.Contains(wantText, w) {
				t.Fatalf("%s: bare list lost item %q: %q", k.name, w, wantText)
			}
		}
		wantGlue := itemLeadGlue(bare.mvl)
		for _, v := range variants {
			src := `\begin{` + k.name + `}` + v.opt + k.items + `\end{` + k.name + `}`
			e := runEI(t, src)
			if got := mvlText(e.mvl); got != wantText {
				t.Errorf("%s %s: typeset %q, want %q", k.name, v.name, got, wantText)
			}
			if got := itemLeadGlue(e.mvl); !reflect.DeepEqual(got, wantGlue) {
				t.Errorf("%s %s: item glue %v, want %v", k.name, v.name, got, wantGlue)
			}
		}
	}
}
