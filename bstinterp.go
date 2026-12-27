package engine

import (
	"sort"
	"strings"
)

// A small interpreter for BibTeX's .bst language, used for one purpose: to find
// the order in which a style lists its references.
//
// The order is not a property of a token. A style lists references in the order
// of the entries' sort.key$ strings after its last SORT command, and a style
// that has SORT (unsrtnat.bst has two) can still end in citation order, because
// its presort function files every entry under its citation number. So the
// answer is computed: the style's own ENTRY / FUNCTION / READ / EXECUTE /
// ITERATE / REVERSE / SORT commands run over the cited entries, and the entries
// come back in the order SORT left them.
//
// References are bibtex.web (BibTeX 0.99d), by line: the command loop and
// command names 3476-3578; function bodies 4279-4570; SORT and its comparison
// (bytewise, a prefix is smaller, ties by cite index) 7020-7200; execute_fn
// 7691; format.name$ 9338-10290; change.case$ 8876; purify$ 10577;
// substring$ 10757; text.length$ 10897; text.prefix$ 10974.
//
// The interpreter is deliberately bounded: it stops, answering "not known", on a
// syntax error, an undefined name, a builtin it does not model, or when a step,
// stack, string or nesting cap is hit. The caller then falls back to the
// token-level test bstHasSort. Output builtins (write$, newline$, warning$,
// top$, stack$) do nothing, since only the sort keys are wanted.

const (
	bstMaxSteps  = 400000
	bstMaxStack  = 1000
	bstMaxDepth  = 40
	bstMaxString = 100000
	bstEntStrCap = 250  // BibTeX's ent_str_size
	bstGlobStr   = 5000 // BibTeX's glob_str_size
)

type bstSymKind int

const (
	symBuiltin bstSymKind = iota
	symWiz
	symField
	symEntInt
	symEntStr
	symGInt
	symGStr
)

type bstSym struct {
	kind bstSymKind
	name string
	ops  []bstOp
	idx  int
	gi   int
	gs   string
}

type bstOpKind int

const (
	opInt bstOpKind = iota
	opStr
	opQuote
	opCall
)

type bstOp struct {
	kind bstOpKind
	i    int
	s    string
	sym  *bstSym
}

type bstValKind int

const (
	vEmpty bstValKind = iota // popping an empty stack
	vInt
	vStr
	vSym
	vMissing
)

type bstVal struct {
	k   bstValKind
	i   int
	s   string
	sym *bstSym
}

type bstEnt struct {
	be   bibEntry
	ints []int
	strs []string
	idx  int // cite index, for ties
}

type bstFail struct{}

type bstMachine struct {
	src       string
	p         int
	syms      map[string]*bstSym
	ents      []bstEnt
	cur       int
	inEntry   bool
	entrySeen bool
	readSeen  bool
	nInts     int
	nStrs     int
	stack     []bstVal
	steps     int
	depth     int
}

var bstBuiltins = []string{
	">", "<", "=", "+", "-", "*", ":=", "add.period$", "call.type$", "change.case$",
	"chr.to.int$", "cite$", "duplicate$", "empty$", "format.name$", "if$",
	"int.to.chr$", "int.to.str$", "missing$", "newline$", "num.names$", "pop$",
	"preamble$", "purify$", "quote$", "skip$", "stack$", "substring$", "swap$",
	"text.length$", "text.prefix$", "top$", "type$", "warning$", "while$",
	"width$", "write$", "entry.max$", "global.max$",
}

func bstFailNow() { panic(bstFail{}) }

// bstOrder runs the .bst source src over entries (given in the order BibTeX
// receives them: the citation order) and returns them in the order the last
// SORT left them. ok is false when the style cannot be interpreted faithfully.
func bstOrder(src string, entries []bibEntry) (out []bibEntry, ok bool) {
	m := &bstMachine{src: src, syms: map[string]*bstSym{}}
	for _, b := range bstBuiltins {
		m.syms[b] = &bstSym{kind: symBuiltin, name: b}
	}
	for i, be := range entries {
		m.ents = append(m.ents, bstEnt{be: be, idx: i})
	}
	defer func() {
		if r := recover(); r != nil {
			out, ok = nil, false
		}
	}()
	m.run()
	out = make([]bibEntry, len(m.ents))
	for i, en := range m.ents {
		out[i] = en.be
	}
	return out, true
}

// bstHasSort is the token-level fallback: does the source contain a SORT
// command? Commands are read as bibtex.web 3476-3578 reads them (letters only,
// case-insensitively, anywhere on a line, "%" comments skipped, braces and string
// literals stepped over), so "sort", "READ ITERATE {presort} SORT" and a
// "% SORT" comment are all told apart.
func bstHasSort(src string) bool {
	m := &bstMachine{src: src}
	defer func() { _ = recover() }()
	found := false
	for {
		m.skipWS()
		if m.p >= len(m.src) {
			return found
		}
		c := m.src[m.p]
		switch {
		case bstLetter(c):
			q := m.p
			for m.p < len(m.src) && bstLetter(m.src[m.p]) {
				m.p++
			}
			if strings.EqualFold(m.src[q:m.p], "sort") {
				found = true
			}
		case c == '{':
			m.skipBraces()
		default:
			m.p++
		}
	}
}

func bstLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// skipBraces steps over one balanced {...}, honouring string literals and
// comments inside it.
func (m *bstMachine) skipBraces() {
	depth := 0
	for m.p < len(m.src) {
		switch m.src[m.p] {
		case '{':
			depth++
			m.p++
		case '}':
			depth--
			m.p++
			if depth == 0 {
				return
			}
		case '"':
			m.p++
			for m.p < len(m.src) && m.src[m.p] != '"' && m.src[m.p] != '\n' {
				m.p++
			}
			if m.p < len(m.src) && m.src[m.p] == '"' {
				m.p++
			}
		case '%':
			for m.p < len(m.src) && m.src[m.p] != '\n' {
				m.p++
			}
		default:
			m.p++
		}
	}
}

// skipWS is eat_bst_white_space: whitespace and %-comments, across lines.
func (m *bstMachine) skipWS() {
	for m.p < len(m.src) {
		switch m.src[m.p] {
		case ' ', '\t', '\n', '\r', '\f':
			m.p++
		case '%':
			for m.p < len(m.src) && m.src[m.p] != '\n' {
				m.p++
			}
		default:
			return
		}
	}
}

func bstIdentByte(c byte) bool {
	if c <= ' ' || c == 127 {
		return false
	}
	switch c {
	case '"', '#', '%', '\'', '(', ')', ',', '=', '{', '}':
		return false
	}
	return true
}

func (m *bstMachine) ident() string {
	q := m.p
	for m.p < len(m.src) && bstIdentByte(m.src[m.p]) {
		m.p++
	}
	if q == m.p {
		bstFailNow()
	}
	return strings.ToLower(m.src[q:m.p])
}

func (m *bstMachine) expect(c byte) {
	m.skipWS()
	if m.p >= len(m.src) || m.src[m.p] != c {
		bstFailNow()
	}
	m.p++
}

// braceIdent reads "{ name }".
func (m *bstMachine) braceIdent() string {
	m.expect('{')
	m.skipWS()
	n := m.ident()
	m.expect('}')
	return n
}

// identList reads "{ name name ... }".
func (m *bstMachine) identList() []string {
	m.expect('{')
	var out []string
	for {
		m.skipWS()
		if m.p >= len(m.src) {
			bstFailNow()
		}
		if m.src[m.p] == '}' {
			m.p++
			return out
		}
		out = append(out, m.ident())
	}
}

func (m *bstMachine) define(name string, s *bstSym) {
	if _, dup := m.syms[name]; dup {
		bstFailNow()
	}
	s.name = name
	m.syms[name] = s
}

func (m *bstMachine) lookup(name string) *bstSym {
	s, ok := m.syms[name]
	if !ok {
		bstFailNow()
	}
	return s
}

// run is the command loop, bibtex.web 3476-3481.
func (m *bstMachine) run() {
	for {
		m.skipWS()
		if m.p >= len(m.src) {
			return
		}
		q := m.p
		for m.p < len(m.src) && bstLetter(m.src[m.p]) {
			m.p++
		}
		if q == m.p {
			bstFailNow()
		}
		cmd := strings.ToLower(m.src[q:m.p])
		switch cmd {
		case "entry":
			m.cmdEntry()
		case "strings":
			for _, n := range m.identList() {
				m.define(n, &bstSym{kind: symGStr})
			}
		case "integers":
			for _, n := range m.identList() {
				m.define(n, &bstSym{kind: symGInt})
			}
		case "function":
			name := m.braceIdent()
			s := &bstSym{kind: symWiz}
			m.define(name, s) // defined first, as bibtex.web does: a body may not call itself usefully, the cap bounds it
			m.expect('{')
			s.ops = m.body(0)
		case "macro":
			m.braceIdent()
			m.expect('{')
			m.skipWS()
			if m.p >= len(m.src) || m.src[m.p] != '"' {
				bstFailNow()
			}
			m.p++
			for m.p < len(m.src) && m.src[m.p] != '"' && m.src[m.p] != '\n' {
				m.p++
			}
			if m.p >= len(m.src) || m.src[m.p] != '"' {
				bstFailNow()
			}
			m.p++
			m.expect('}')
		case "read":
			if m.readSeen || !m.entrySeen {
				bstFailNow()
			}
			m.readSeen = true
		case "execute":
			s := m.lookup(m.braceIdent())
			m.inEntry = false
			m.exec(s)
		case "iterate", "reverse":
			if !m.readSeen {
				bstFailNow()
			}
			s := m.lookup(m.braceIdent())
			m.inEntry = true
			if cmd == "reverse" {
				for i := len(m.ents) - 1; i >= 0; i-- {
					m.cur = i
					m.exec(s)
				}
			} else {
				for i := range m.ents {
					m.cur = i
					m.exec(s)
				}
			}
			m.inEntry = false
		case "sort":
			if !m.readSeen {
				bstFailNow()
			}
			m.sortEntries()
		default:
			bstFailNow()
		}
	}
}

func (m *bstMachine) cmdEntry() {
	if m.entrySeen {
		bstFailNow()
	}
	m.entrySeen = true
	// "crossref" is a pre-defined field; a style may list it again.
	m.define("crossref", &bstSym{kind: symField})
	for _, n := range m.identList() {
		if n != "crossref" {
			m.define(n, &bstSym{kind: symField})
		}
	}
	for _, n := range m.identList() {
		m.define(n, &bstSym{kind: symEntInt, idx: m.nInts})
		m.nInts++
	}
	strs := m.identList()
	m.define("sort.key$", &bstSym{kind: symEntStr, idx: 0})
	m.nStrs = 1
	for _, n := range strs {
		m.define(n, &bstSym{kind: symEntStr, idx: m.nStrs})
		m.nStrs++
	}
	for i := range m.ents {
		m.ents[i].ints = make([]int, m.nInts)
		m.ents[i].strs = make([]string, m.nStrs)
	}
}

// body parses a function body after its "{", bibtex.web 4279-4570.
func (m *bstMachine) body(depth int) []bstOp {
	if depth > bstMaxDepth {
		bstFailNow()
	}
	var ops []bstOp
	for {
		m.skipWS()
		if m.p >= len(m.src) {
			bstFailNow()
		}
		switch c := m.src[m.p]; c {
		case '}':
			m.p++
			return ops
		case '#':
			m.p++
			neg := false
			if m.p < len(m.src) && m.src[m.p] == '-' {
				neg = true
				m.p++
			}
			n, digits := 0, 0
			for m.p < len(m.src) && m.src[m.p] >= '0' && m.src[m.p] <= '9' {
				n = n*10 + int(m.src[m.p]-'0')
				if n > 1<<30 {
					bstFailNow()
				}
				digits++
				m.p++
			}
			if digits == 0 {
				bstFailNow()
			}
			if neg {
				n = -n
			}
			ops = append(ops, bstOp{kind: opInt, i: n})
		case '"':
			m.p++
			q := m.p
			for m.p < len(m.src) && m.src[m.p] != '"' && m.src[m.p] != '\n' {
				m.p++
			}
			if m.p >= len(m.src) || m.src[m.p] != '"' {
				bstFailNow()
			}
			ops = append(ops, bstOp{kind: opStr, s: m.src[q:m.p]})
			m.p++
		case '\'':
			m.p++
			ops = append(ops, bstOp{kind: opQuote, sym: m.lookup(m.bodyName())})
		case '{':
			m.p++
			s := &bstSym{kind: symWiz, ops: m.body(depth + 1)}
			ops = append(ops, bstOp{kind: opQuote, sym: s})
		default:
			ops = append(ops, bstOp{kind: opCall, sym: m.lookup(m.bodyName())})
		}
	}
}

// bodyName reads a name inside a function body, which runs to white space, "}"
// or "%" (bibtex.web 4279-4570); that is how ":=" and "=" are single names.
func (m *bstMachine) bodyName() string {
	q := m.p
	for m.p < len(m.src) {
		c := m.src[m.p]
		if isWhite(c) || c == '}' || c == '%' {
			break
		}
		m.p++
	}
	if q == m.p {
		bstFailNow()
	}
	return strings.ToLower(m.src[q:m.p])
}

func (m *bstMachine) push(v bstVal) {
	if len(m.stack) >= bstMaxStack {
		bstFailNow()
	}
	m.stack = append(m.stack, v)
}

func (m *bstMachine) pop() bstVal {
	if len(m.stack) == 0 {
		return bstVal{k: vEmpty}
	}
	v := m.stack[len(m.stack)-1]
	m.stack = m.stack[:len(m.stack)-1]
	return v
}

func (m *bstMachine) pushInt(i int)    { m.push(bstVal{k: vInt, i: i}) }
func (m *bstMachine) pushStr(s string) { m.push(bstVal{k: vStr, s: clipStr(s, bstMaxString)}) }

func clipStr(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func (m *bstMachine) popInt() int {
	if v := m.pop(); v.k == vInt {
		return v.i
	}
	return 0
}

func (m *bstMachine) popStr() string {
	if v := m.pop(); v.k == vStr {
		return v.s
	}
	return ""
}

func (m *bstMachine) ent() *bstEnt {
	if !m.inEntry || m.cur < 0 || m.cur >= len(m.ents) {
		bstFailNow()
	}
	return &m.ents[m.cur]
}

// exec runs a symbol as execute_fn does (bibtex.web 7691).
func (m *bstMachine) exec(s *bstSym) {
	m.steps++
	if m.steps > bstMaxSteps {
		bstFailNow()
	}
	switch s.kind {
	case symWiz:
		m.depth++
		if m.depth > bstMaxDepth {
			bstFailNow()
		}
		for _, op := range s.ops {
			m.steps++
			if m.steps > bstMaxSteps {
				bstFailNow()
			}
			switch op.kind {
			case opInt:
				m.pushInt(op.i)
			case opStr:
				m.pushStr(op.s)
			case opQuote:
				m.push(bstVal{k: vSym, sym: op.sym})
			case opCall:
				m.exec(op.sym)
			}
		}
		m.depth--
	case symField:
		v, ok := m.ent().be.fields[s.name]
		if !ok {
			m.push(bstVal{k: vMissing})
		} else {
			m.pushStr(v)
		}
	case symEntInt:
		m.pushInt(m.ent().ints[s.idx])
	case symEntStr:
		m.pushStr(m.ent().strs[s.idx])
	case symGInt:
		m.pushInt(s.gi)
	case symGStr:
		m.pushStr(s.gs)
	case symBuiltin:
		m.builtin(s.name)
	}
}

func (m *bstMachine) assign() {
	target := m.pop()
	val := m.pop()
	if target.k != vSym {
		return
	}
	s := target.sym
	switch s.kind {
	case symGInt:
		if val.k == vInt {
			s.gi = val.i
		}
	case symGStr:
		if val.k == vStr {
			s.gs = clipStr(val.s, bstGlobStr)
		}
	case symEntInt:
		if val.k == vInt {
			m.ent().ints[s.idx] = val.i
		}
	case symEntStr:
		if val.k == vStr {
			m.ent().strs[s.idx] = clipStr(val.s, bstEntStrCap)
		}
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (m *bstMachine) builtin(name string) {
	switch name {
	case ":=":
		m.assign()
	case ">":
		b, a := m.popInt(), m.popInt()
		m.pushInt(b2i(a > b))
	case "<":
		b, a := m.popInt(), m.popInt()
		m.pushInt(b2i(a < b))
	case "=":
		b, a := m.pop(), m.pop()
		switch {
		case a.k == vInt && b.k == vInt:
			m.pushInt(b2i(a.i == b.i))
		case a.k == vStr && b.k == vStr:
			m.pushInt(b2i(a.s == b.s))
		default:
			m.pushInt(0)
		}
	case "+":
		b, a := m.popInt(), m.popInt()
		m.pushInt(a + b)
	case "-":
		b, a := m.popInt(), m.popInt()
		m.pushInt(a - b)
	case "*":
		b, a := m.popStr(), m.popStr()
		m.pushStr(a + b)
	case "add.period$":
		m.pushStr(bstAddPeriod(m.popStr()))
	case "call.type$":
		t := m.ent().be.typ
		s, ok := m.syms[strings.ToLower(t)]
		if !ok || s.kind != symWiz {
			s, ok = m.syms["default.type"]
			if !ok || s.kind != symWiz {
				bstFailNow()
			}
		}
		m.exec(s)
	case "change.case$":
		spec, s := m.popStr(), m.popStr()
		m.pushStr(bstChangeCase(s, spec))
	case "chr.to.int$":
		s := m.popStr()
		if len(s) == 1 {
			m.pushInt(int(s[0]))
		} else {
			m.pushInt(0)
		}
	case "cite$":
		m.pushStr(m.ent().be.key)
	case "duplicate$":
		v := m.pop()
		if v.k == vEmpty {
			m.push(bstVal{k: vEmpty})
			return
		}
		m.push(v)
		m.push(v)
	case "empty$":
		v := m.pop()
		switch v.k {
		case vMissing:
			m.pushInt(1)
		case vStr:
			m.pushInt(b2i(strings.TrimSpace(v.s) == ""))
		default:
			m.pushInt(0)
		}
	case "format.name$":
		f, n, names := m.popStr(), m.popInt(), m.popStr()
		m.pushStr(bstFormatName(names, n, f))
	case "if$":
		els, then, cond := m.pop(), m.pop(), m.popInt()
		if els.k != vSym || then.k != vSym {
			return
		}
		if cond > 0 {
			m.exec(then.sym)
		} else {
			m.exec(els.sym)
		}
	case "while$":
		body, cond := m.pop(), m.pop()
		if body.k != vSym || cond.k != vSym {
			return
		}
		for {
			m.exec(cond.sym)
			if m.popInt() <= 0 {
				return
			}
			m.exec(body.sym)
		}
	case "int.to.chr$":
		i := m.popInt()
		if i < 0 || i > 127 {
			m.pushStr("")
		} else {
			m.pushStr(string(rune(i)))
		}
	case "int.to.str$":
		m.pushStr(bstItoa(m.popInt()))
	case "missing$":
		m.pushInt(b2i(m.pop().k == vMissing))
	case "num.names$":
		m.pushInt(len(bstSplitNames(m.popStr())))
	case "pop$":
		m.pop()
	case "preamble$":
		m.pushStr("")
	case "purify$":
		m.pushStr(bstPurify(m.popStr()))
	case "quote$":
		m.pushStr(`"`)
	case "skip$", "newline$", "top$", "stack$", "warning$":
		if name == "top$" || name == "warning$" {
			m.pop()
		}
	case "write$":
		m.pop()
	case "substring$":
		l, st, s := m.popInt(), m.popInt(), m.popStr()
		m.pushStr(bstSubstring(s, st, l))
	case "swap$":
		a, b := m.pop(), m.pop()
		m.push(a)
		m.push(b)
	case "text.length$", "width$":
		m.pushInt(bstTextLength(m.popStr()))
	case "text.prefix$":
		n, s := m.popInt(), m.popStr()
		m.pushStr(bstTextPrefix(s, n))
	case "type$":
		m.pushStr(m.ent().be.typ)
	case "entry.max$":
		m.pushInt(bstEntStrCap)
	case "global.max$":
		m.pushInt(bstGlobStr)
	default:
		bstFailNow()
	}
}

func bstItoa(i int) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	var b [24]byte
	p := len(b)
	u := uint64(i)
	if neg {
		u = -u
	}
	for u > 0 {
		p--
		b[p] = byte('0' + u%10)
		u /= 10
	}
	if neg {
		p--
		b[p] = '-'
	}
	return string(b[p:])
}

// sortEntries is the SORT command: sort.key$ compared bytewise, a proper prefix
// being smaller, ties broken by cite index (less_than, bibtex.web 7020-7053;
// quick_sort 7092 is stable by that tie-break, so a stable sort is equivalent).
func (m *bstMachine) sortEntries() {
	sort.SliceStable(m.ents, func(i, j int) bool {
		a, b := m.ents[i].strs[0], m.ents[j].strs[0]
		if a != b {
			return a < b
		}
		return m.ents[i].idx < m.ents[j].idx
	})
	// BibTeX renumbers cite indices after a sort: later ties follow the new order.
	for i := range m.ents {
		m.ents[i].idx = i
	}
}

// --- string builtins ------------------------------------------------------

// bstAddPeriod is x_add_period (8761): after the last non-"}" character, add "."
// unless it is already ".", "?" or "!".
func bstAddPeriod(s string) string {
	k := len(s)
	for k > 0 && s[k-1] == '}' {
		k--
	}
	if k == 0 {
		return s
	}
	switch s[k-1] {
	case '.', '?', '!':
		return s
	}
	return s[:k] + "." + s[k:]
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
func isWhite(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }

// bstChangeCase is x_change_case (8876), simplified: text in braces is left
// alone, "t" keeps the first letter and the first one after a colon.
func bstChangeCase(s, spec string) string {
	if len(spec) != 1 {
		return s
	}
	mode := spec[0] | 0x20
	if mode != 't' && mode != 'l' && mode != 'u' {
		return s
	}
	b := []byte(s)
	level := 0
	afterColon := false
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch {
		case c == '{':
			level++
			continue
		case c == '}':
			if level > 0 {
				level--
			}
			continue
		case level > 0:
			continue
		}
		keep := mode == 't' && (i == 0 || afterColon)
		switch {
		case mode == 'u':
			if c >= 'a' && c <= 'z' {
				b[i] = c - 32
			}
		case !keep:
			if c >= 'A' && c <= 'Z' {
				b[i] = c + 32
			}
		}
		if c == ':' {
			afterColon = true
		} else if !isWhite(c) {
			afterColon = false
		}
	}
	return string(b)
}

var bstForeign = map[string]string{
	"oe": "oe", "OE": "OE", "ae": "ae", "AE": "AE", "aa": "a", "AA": "A",
	"o": "o", "O": "O", "l": "l", "L": "L", "ss": "ss", "i": "i", "j": "j",
}

// bstPurify is x_purify (10577): keep letters and digits, turn white space and
// the "-" and "~" separators into spaces, drop braces and, inside a special
// character, its control sequences (restoring the foreign letters).
func bstPurify(s string) string {
	var out []byte
	level := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case isWhite(c) || c == '-' || c == '~':
			out = append(out, ' ')
		case bstLetter(c) || isDigit(c):
			out = append(out, c)
		case c == '{':
			level++
			if level == 1 && i+1 < len(s) && s[i+1] == '\\' {
				i++ // skip the left brace; now inside a special character
				for i < len(s) && level > 0 {
					i++ // skip the backslash
					q := i
					for i < len(s) && bstLetter(s[i]) {
						i++
					}
					if r, ok := bstForeign[s[q:i]]; ok {
						out = append(out, r...)
					}
					for i < len(s) && level > 0 && s[i] != '\\' {
						switch {
						case bstLetter(s[i]) || isDigit(s[i]):
							out = append(out, s[i])
						case s[i] == '}':
							level--
						case s[i] == '{':
							level++
						}
						i++
					}
				}
				i--
			}
		case c == '}':
			if level > 0 {
				level--
			}
		}
	}
	return string(out)
}

// bstSubstring is x_substring (10757); start is 1-based, negative counts from
// the end.
func bstSubstring(s string, start, n int) string {
	if n <= 0 || start == 0 {
		return ""
	}
	l := len(s)
	if start > 0 {
		if start > l {
			return ""
		}
		end := start - 1 + n
		if end > l || end < 0 {
			end = l
		}
		return s[start-1 : end]
	}
	end := l + start + 1
	if end <= 0 {
		return ""
	}
	if end > l {
		end = l
	}
	b := end - n
	if b < 0 || n < 0 {
		b = 0
	}
	return s[b:end]
}

// bstCharUnits splits s into the units text.length$ and text.prefix$ count: a
// special character {\...} is one unit, other braces are not units.
func bstCharUnits(s string) (units []string) {
	level := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case '{':
			level++
			if level == 1 && i+1 < len(s) && s[i+1] == '\\' {
				q := i
				i++
				for i < len(s) && level > 0 {
					if s[i] == '}' {
						level--
					} else if s[i] == '{' {
						level++
					}
					i++
				}
				i--
				units = append(units, s[q:min(i+1, len(s))])
			}
		case '}':
			if level > 0 {
				level--
			}
		default:
			units = append(units, s[i:i+1])
		}
	}
	return units
}

func bstTextLength(s string) int { return len(bstCharUnits(s)) }

// bstTextPrefix is x_text_prefix (10974): the first n units, braces closed.
func bstTextPrefix(s string, n int) string {
	if n <= 0 {
		return ""
	}
	u := bstCharUnits(s)
	if n >= len(u) {
		return s
	}
	var b strings.Builder
	for _, x := range u[:n] {
		b.WriteString(x)
	}
	return b.String()
}

// --- names ---------------------------------------------------------------

// bstSplitNames splits an author list at "and" surrounded by white space at brace
// level 0, as num.names$ counts them (10494).
func bstSplitNames(s string) []string {
	var out []string
	level, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '{':
			level++
		case '}':
			if level > 0 {
				level--
			}
		}
		if level == 0 && i+4 < len(s) && isWhite(s[i]) && strings.EqualFold(s[i+1:i+4], "and") && isWhite(s[i+4]) {
			out = append(out, s[start:i])
			i += 4
			start = i
		}
	}
	return append(out, s[start:])
}

type bstTok struct {
	text string
	sep  byte // the separator after it: ' ', '-' or '~'
}

// bstNameTokens splits one name into comma-separated sections of tokens
// (bibtex.web x_format_name, 9338-9700): tokens end at white space and at the
// separators "-" and "~", at brace level 0; commas at level 0 end a section.
func bstNameTokens(name string) [][]bstTok {
	secs := [][]bstTok{nil}
	level, start := 0, -1
	flush := func(end int, sep byte) {
		if start >= 0 && end > start {
			secs[len(secs)-1] = append(secs[len(secs)-1], bstTok{name[start:end], sep})
		}
		start = -1
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if level == 0 {
			switch {
			case isWhite(c):
				flush(i, ' ')
				continue
			case c == '-' || c == '~':
				flush(i, c)
				continue
			case c == ',':
				flush(i, ' ')
				secs = append(secs, nil)
				continue
			}
		}
		if start < 0 {
			start = i
		}
		switch c {
		case '{':
			level++
		case '}':
			if level > 0 {
				level--
			}
		}
	}
	flush(len(name), ' ')
	return secs
}

// bstLowerStart reports whether a token starts with a lower-case letter at
// brace level 0 (the "von" test, von_token_found).
func bstLowerStart(t string) bool {
	for i := 0; i < len(t); i++ {
		c := t[i]
		if c == '{' {
			return false
		}
		if bstLetter(c) {
			return c >= 'a' && c <= 'z'
		}
	}
	return false
}

// bstFormatName is x_format_name (9338): the n-th name of names, formatted by f.
func bstFormatName(names string, n int, f string) string {
	all := bstSplitNames(names)
	if n < 1 || n > len(all) {
		return ""
	}
	secs := bstNameTokens(all[n-1])
	var first, von, last, jr []bstTok
	splitVonLast := func(toks []bstTok) (v, l []bstTok) {
		// von: from the first lower-case token up to the last one before the
		// final token; the final token is always part of the last name.
		vs, ve := -1, -1
		for i := 0; i < len(toks)-1; i++ {
			if bstLowerStart(toks[i].text) {
				if vs < 0 {
					vs = i
				}
				ve = i + 1
			}
		}
		if vs < 0 {
			return nil, toks
		}
		return toks[vs:ve], toks[ve:]
	}
	switch len(secs) {
	case 1:
		toks := secs[0]
		vs := -1
		for i := 0; i < len(toks)-1; i++ {
			if bstLowerStart(toks[i].text) {
				vs = i
				break
			}
		}
		if vs < 0 {
			if len(toks) > 0 {
				first, last = toks[:len(toks)-1], toks[len(toks)-1:]
			}
		} else {
			first = toks[:vs]
			von, last = splitVonLast(toks[vs:])
		}
	case 2:
		von, last = splitVonLast(secs[0])
		first = secs[1]
	default:
		von, last = splitVonLast(secs[0])
		jr = secs[1]
		first = secs[2]
	}
	var out []byte
	for i := 0; i < len(f); {
		if f[i] != '{' {
			out = append(out, f[i])
			i++
			continue
		}
		// a group: find its end, then output it
		depth, j := 1, i+1
		for j < len(f) && depth > 0 {
			switch f[j] {
			case '{':
				depth++
			case '}':
				depth--
			}
			j++
		}
		if depth > 0 {
			bstFailNow()
		}
		out = bstFormatGroup(out, f[i+1:j-1], first, von, last, jr)
		i = j
	}
	return string(out)
}

// bstFormatGroup emits one {...} group of a format string (bibtex.web 10070-10295).
func bstFormatGroup(out []byte, g string, first, von, last, jr []bstTok) []byte {
	// the part letter is the first letter at group brace level 1
	level, k := 1, -1
	for i := 0; i < len(g); i++ {
		switch {
		case g[i] == '{':
			level++
		case g[i] == '}':
			level--
		case level == 1 && bstLetter(g[i]):
			k = i
		}
		if k >= 0 {
			break
		}
	}
	if k < 0 {
		return out
	}
	var toks []bstTok
	switch g[k] | 0x20 {
	case 'f':
		toks = first
	case 'v':
		toks = von
	case 'l':
		toks = last
	case 'j':
		toks = jr
	default:
		return out
	}
	if len(toks) == 0 {
		return out
	}
	double := k+1 < len(g) && g[k+1]|0x20 == g[k]|0x20
	rest := k + 1
	if double {
		rest++
	}
	sep, useDefault := "", true
	if rest < len(g) && g[rest] == '{' {
		d, j := 1, rest+1
		for j < len(g) && d > 0 {
			switch g[j] {
			case '{':
				d++
			case '}':
				d--
			}
			j++
		}
		if d > 0 {
			bstFailNow()
		}
		sep, useDefault = g[rest+1:j-1], false
		rest = j
	}
	start := len(out)
	out = append(out, g[:k]...)
	for ti, t := range toks {
		if double {
			out = append(out, t.text...)
		} else {
			out = append(out, bstInitial(t.text)...)
		}
		if ti == len(toks)-1 {
			break
		}
		switch {
		case !useDefault:
			out = append(out, sep...)
		default:
			if !double {
				out = append(out, '.')
			}
			switch {
			case t.sep == '-' || t.sep == '~':
				out = append(out, t.sep)
			case ti == len(toks)-2 || bstTextLength(string(out[start:])) < 3:
				out = append(out, '~') // 10278: second-to-last, or a short name so far
			default:
				out = append(out, ' ')
			}
		}
	}
	out = append(out, g[rest:]...)
	// discretionary tie (10351): a trailing tie after a non-tie is a space when
	// the group's text is long enough.
	if n := len(out); n > start && out[n-1] == '~' {
		if n-2 >= start && out[n-2] == '~' {
			out = out[:n-1]
		} else if bstTextLength(string(out[start:n-1])) >= 3 {
			out[n-1] = ' '
		}
	}
	return out
}

// bstInitial is the first letter of a token, or its special character.
func bstInitial(t string) string {
	for i := 0; i < len(t); i++ {
		if bstLetter(t[i]) {
			return t[i : i+1]
		}
		if t[i] == '{' && i+1 < len(t) && t[i+1] == '\\' {
			d, j := 1, i+2
			for j < len(t) && d > 0 {
				switch t[j] {
				case '{':
					d++
				case '}':
					d--
				}
				j++
			}
			return t[i:j]
		}
	}
	return ""
}
