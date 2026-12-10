// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import "strings"

// boldGreek makes \bm and \boldsymbol bold over the Greek symbols and the
// differential operators, which the maths layer draws as one fixed glyph each.
//
// bm.dtx: for a symbol defined by \mathchar or \mathchardef — \alpha, \Gamma,
// \nabla — the family is "changed to the bold slot", so \bm{\alpha} is a bold
// italic alpha and \bm{\Gamma} an upright bold Gamma; amsbsy.dtx's \boldsymbol is
// the same thing ("\mathversion{bold}", and bm makes \boldsymbol an alias of
// \bm). The maths layer maps only LETTERS and digits through \boldsymbol
// (go-tex/math parse.go alphabetFor), so the symbols came out light: measured,
// $\bm{\alpha}$ is exactly as wide as $\alpha$ (6.41) while $\bm{x}$ is wider than
// $x$ (6.59 against 5.72).
//
// The Unicode mathematical bold blocks hold exactly these faces, so inside the
// argument of \bm / \boldsymbol each such control word becomes its bold
// character: lowercase Greek and \partial → bold italic (cmmib), capitals and
// \nabla → bold upright (cmbx), as TeX Live's bold math version draws them.
func boldGreek(src string) string {
	if !strings.Contains(src, `\bm`) && !strings.Contains(src, `\boldsymbol`) {
		return src
	}
	var out strings.Builder
	i := 0
	for i < len(src) {
		j := nextBoldCommand(src, i)
		if j < 0 {
			break
		}
		name := `\bm`
		if strings.HasPrefix(src[j:], `\boldsymbol`) {
			name = `\boldsymbol`
		}
		end := j + len(name)
		out.WriteString(src[i:end])
		k := end
		for k < len(src) && (src[k] == ' ' || src[k] == '\n') {
			k++
		}
		i = end
		if k >= len(src) {
			continue
		}
		switch {
		case src[k] == '{':
			close := matchingBrace(src, k)
			if close < 0 {
				continue
			}
			out.WriteString(src[end:k])
			out.WriteString("{")
			out.WriteString(boldControlWords(src[k+1 : close]))
			out.WriteString("}")
			i = close + 1
		case src[k] == '\\':
			w := controlWordAt(src, k)
			if w == "" {
				continue
			}
			if r, ok := boldGlyph[w]; ok {
				out.WriteString(src[end:k])
				out.WriteRune(r)
				i = k + 1 + len(w)
			}
		}
	}
	out.WriteString(src[i:])
	return out.String()
}

// nextBoldCommand returns the index of the next \bm or \boldsymbol that is a whole
// control word (\bmod, \bmatrix are other commands), or -1.
func nextBoldCommand(s string, from int) int {
	for i := from; i < len(s); i++ {
		if s[i] != '\\' {
			continue
		}
		if w := controlWordAt(s, i); w == "bm" || w == "boldsymbol" {
			return i
		}
	}
	return -1
}

// controlWordAt returns the letters of the control word starting at s[i] == '\\',
// or "" when it is a control symbol.
func controlWordAt(s string, i int) string {
	j := i + 1
	for j < len(s) && (s[j] >= 'a' && s[j] <= 'z' || s[j] >= 'A' && s[j] <= 'Z') {
		j++
	}
	return s[i+1 : j]
}

// matchingBrace returns the index of the } closing the { at s[open], honouring
// escaped braces, or -1.
func matchingBrace(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// boldControlWords replaces every known symbol control word of body by its bold
// glyph. A word is replaced only when it ends at a non-letter, so \alphabet-like
// names are never touched (controlWordAt reads the whole word).
func boldControlWords(body string) string {
	if !strings.Contains(body, `\`) {
		return body
	}
	var b strings.Builder
	for i := 0; i < len(body); i++ {
		if body[i] != '\\' {
			b.WriteByte(body[i])
			continue
		}
		w := controlWordAt(body, i)
		if r, ok := boldGlyph[w]; ok && w != "" {
			b.WriteRune(r)
			i += len(w)
			// TeX skips the blanks after a control word.
			for i+1 < len(body) && body[i+1] == ' ' {
				i++
			}
			continue
		}
		b.WriteByte('\\')
		if w == "" && i+1 < len(body) {
			i++
			b.WriteByte(body[i])
		}
	}
	return b.String()
}

// boldGlyph maps a symbol's control word to its Unicode mathematical bold form.
var boldGlyph = func() map[string]rune {
	m := map[string]rune{}
	lower := []string{"alpha", "beta", "gamma", "delta", "varepsilon", "zeta", "eta", "theta",
		"iota", "kappa", "lambda", "mu", "nu", "xi", "", "pi", "rho", "varsigma", "sigma", "tau",
		"upsilon", "varphi", "chi", "psi", "omega"}
	for i, n := range lower {
		if n != "" {
			m[n] = 0x1D736 + rune(i) // bold italic, from alpha at U+1D736
		}
	}
	m["partial"] = 0x1D74F
	m["epsilon"] = 0x1D750
	m["vartheta"] = 0x1D751
	m["varkappa"] = 0x1D752
	m["phi"] = 0x1D753
	m["varrho"] = 0x1D754
	m["varpi"] = 0x1D755
	upper := map[string]rune{"Gamma": 0x393, "Delta": 0x394, "Theta": 0x398, "Lambda": 0x39B,
		"Xi": 0x39E, "Pi": 0x3A0, "Sigma": 0x3A3, "Upsilon": 0x3A5, "Phi": 0x3A6, "Psi": 0x3A8,
		"Omega": 0x3A9}
	for n, r := range upper {
		m[n] = 0x1D6A8 + (r - 0x391) // bold upright capitals
	}
	m["nabla"] = 0x1D6C1
	return m
}()
