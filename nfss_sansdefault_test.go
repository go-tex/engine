// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"strings"
	"testing"
)

// sayPreamble runs a document with the given preamble and returns what it put
// through \message.
func sayPreamble(t *testing.T, pre, body string) string {
	t.Helper()
	e, err := buildEngine(Options{Lenient: true}, true)
	if err != nil {
		t.Fatalf("buildEngine: %v", err)
	}
	out, err := e.Run(`\documentclass{minimal}` + pre + `\begin{document}` + body + `\end{document}`)
	if err != nil {
		t.Fatalf("run %q: %v", body, err)
	}
	return out
}

// With \renewcommand\familydefault{\sfdefault}, \bfseries is \fontseries\bfdefault
// \selectfont (ltfssini.dtx:950-982) in the family \normalfont/\begin{document}
// installed from \familydefault (ltfssdcl.dtx:910, ltfssini.dtx:2184): bx/n of the
// sans family, LM Sans bold extended, which tulmss.fd binds to lmsans10-bold
// ("<-> lmsans10-bold"; \bfdefault is b, fontdef.dtx:572, a substitution of bx).
// \itshape on top is bx/sl, lmsans10-boldoblique. The face was already set; it had
// no NAME, so \fontname said "unknown" for it, as the reproduction showed:
//
//	[base:lmsans10-regular] [bf:unknown] [it:lmsans10-oblique]
func TestSansFamilyDefaultBoldSeriesNamesItsFace(t *testing.T) {
	for _, tc := range []struct{ name, cmd, want string }{
		{"base", ``, "lmsans10-regular"},
		{"bfseries", `\bfseries`, "lmsans10-bold"},
		{"bfseries itshape", `\bfseries\itshape`, "lmsans10-boldoblique"},
		{"itshape bfseries", `\itshape\bfseries`, "lmsans10-boldoblique"},
		{"itshape", `\itshape`, "lmsans10-oblique"},
		{"textbf", `\textbf{\message{[F=\fontname\font]}}`, "lmsans10-bold"},
		{"mdseries back", `\bfseries\mdseries`, "lmsans10-regular"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{` + tc.cmd + `\message{[F=\fontname\font]}X}`
			if strings.HasPrefix(tc.cmd, `\textbf`) {
				body = tc.cmd
			}
			got := sayPreamble(t, `\renewcommand\familydefault{\sfdefault}`, body)
			if !strings.Contains(got, "[F="+tc.want+"]") {
				t.Errorf("%s: \\fontname said %q, want [F=%s]", tc.cmd, got, tc.want)
			}
		})
	}
}

// The same bold sans face reached through \sffamily on the default (roman) family:
// the NAME must not depend on how the sans family was entered.
func TestSansBoldIsNamedWhicheverWayItIsReached(t *testing.T) {
	for _, cmd := range []string{`\sffamily\bfseries`, `\bfseries\sffamily`, `\textsf{\bfseries`} {
		close := ""
		if strings.HasPrefix(cmd, `\textsf`) {
			close = `}`
		}
		got := sayPreamble(t, ``, `{`+cmd+`\message{[F=\fontname\font]}`+close+`}`)
		if !strings.Contains(got, "[F=lmsans10-bold]") {
			t.Errorf("%s: \\fontname said %q, want [F=lmsans10-bold]", cmd, got)
		}
	}
}

// LoadLaTeX always loads LaTeX2eClassKernel (latex.go:2581), which defines
// \familydefault (classkernel.go:597), so this test deletes the entry to reach the
// path the class kernel normally covers. Before the change \document guarded its
// \normalfont with \ifx\familydefault\@undefined and skipped it, leaving the body
// in whatever \begin{document} found; the change removes that guard, which
// defaultFamily already covers (an undefined entry reads as rm).
//
// LaTeX: \familydefault is ALWAYS defined (fontdef.dtx:593) and \begin{document}
// (\document → \process@table) sets \f@family from it whatever the preamble left
// (ltfssdcl.dtx:909-912; no \selectfont there, the next \normalsize installs it,
// ltfiles.dtx:302). So \sffamily\begin{document} is ROMAN text in LaTeX, and here:
// lmroman10-regular.
func TestClasslessBeginDocumentResetsTheFamily(t *testing.T) {
	e, err := buildEngine(Options{Lenient: true}, true)
	if err != nil {
		t.Fatal(err)
	}
	// No class: the table has no \familydefault entry at all (as the guard in
	// \document tests with \ifx…\@undefined).
	delete(e.eq, "familydefault")
	out, err := e.Run(`\makeatletter\message{[U=\ifx\familydefault\@undefined yes\else no\fi]}\makeatother` +
		`\sffamily\begin{document}\message{[F=\fontname\font]}\end{document}`)
	if err != nil {
		t.Fatal(err)
	}
	// The premise: \familydefault really is undefined here.
	if !strings.Contains(out, "[U=yes]") {
		t.Fatalf("\\familydefault is defined without a class (%q): the classless path is not under test", out)
	}
	if !strings.Contains(out, "[F=lmroman10-regular]") {
		t.Errorf("classless {\\sffamily\\begin{document}: \\fontname said %q, want [F=lmroman10-regular]", out)
	}
}
