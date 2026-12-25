package engine

import (
	"strings"
	"testing"
)

// \footnote numbers its notes, drops a raised marker inline, and attaches each
// note to the vertical list so the page builder can place it at the foot.
func TestFootnote(t *testing.T) {
	e := New()
	e.LoadLaTeX()
	e.SetFont(spMock{})
	if _, err := e.Run(`\noindent A\footnote{First}B\footnote{Second}.`); err != nil {
		t.Fatal(err)
	}
	if e.footnoteCounter != 2 {
		t.Errorf("footnote counter = %d, want 2", e.footnoteCounter)
	}
	// Two footnote nodes reached the main vertical list.
	var notes []*boxNode
	for _, n := range e.mvl {
		if fn, ok := n.(footnoteNode); ok {
			notes = append(notes, fn.body)
		}
	}
	if len(notes) != 2 {
		t.Fatalf("footnote nodes on mvl = %d, want 2", len(notes))
	}
	// Bodies are numbered "N text" (the space is glue, dropped by mvlText).
	//
	// ⛔⛔ CE TEST EXIGEAIT « 1.First », ET CE POINT EST UN DÉFAUT QU'IL FIGEAIT. La
	// référence ne l'écrit pas: \@makefntext pose la marque puis le texte,
	// \hb@xt@1.8em{\hss\@makefnmark}#1 (article.cls:609-612), et \@makefnmark ne porte
	// aucune ponctuation (latex.ltx:13168). Mesuré contre tectonic sur un papier avec
	// \thanks et une note de corps: « ∗ Affiliation » et « 1 Note ordinaire. » là-bas,
	// « 1. Affiliation » et « 2. Note ordinaire. » ici.
	//
	// Une attente mise à jour sans sa raison serait un test qui suit le code; celle-ci
	// suit la référence, et c'est la référence qui a changé d'avis sur nous.
	if got := mvlText([]node{notes[0]}); got != "1First" {
		t.Errorf("note 1 body = %q, want %q", got, "1First")
	}
	if got := mvlText([]node{notes[1]}); got != "2Second" {
		t.Errorf("note 2 body = %q, want %q", got, "2Second")
	}
	// The inline marker is a raised (negative-shift) box on the first line.
	line, _ := e.mvl[0].(*boxNode)
	if line == nil {
		t.Fatal("no first line box")
	}
	raised := false
	for _, n := range line.list {
		if b, ok := n.(*boxNode); ok && b.shift < 0 {
			raised = true
		}
	}
	if !raised {
		t.Error("no raised footnote marker on the first line")
	}
}

// A footnoteNode reserves its OWN height, and nothing more. What the foot area
// costs the page beyond that — \skip\footins — is charged once for the page, not
// once per note (tex.web:19638).
func TestFootnoteReservesItsOwnHeightOnly(t *testing.T) {
	body := &boxNode{kind: vbox, height: 20 * unity, depth: 3 * unity}
	if got, want := vContribution(footnoteNode{body: body}), 20*unity+3*unity; got != want {
		t.Errorf("footnote vContribution = %d, want %d (its body, with no per-note allowance)", got, want)
	}
}

// \skip\footins is charged ONCE for a page however many notes land on it. Charging
// it per note reserved room nobody used: measured against tectonic on a page of
// four footnotes, our foot area ended 45pt above the bottom of the text block where
// the reference's ends flush with it.
func TestFootinsSkipIsChargedOncePerPage(t *testing.T) {
	e := New()
	if err := e.LoadLaTeX(); err != nil {
		t.Fatal(err)
	}
	e.SetFont(spMock{})
	note := func() footnoteNode {
		return footnoteNode{body: &boxNode{kind: vbox, height: 10 * unity}}
	}
	line := func() node { return &boxNode{kind: hbox, height: 10 * unity} }
	skip := e.footinsSkip()
	if skip <= 0 {
		t.Fatal("\\skip\\footins reads zero; the test would prove nothing")
	}
	// vsize large enough that neither list breaks: the break index is the length.
	e.vsize = 1000 * unity
	one := []node{line(), note()}
	two := []node{line(), note(), note()}
	if e.findPageBreak(one, 0) != len(one) || e.findPageBreak(two, 0) != len(two) {
		t.Fatal("the probe lists broke; vsize is too small for the test")
	}
	// Now squeeze: a vsize that fits one note's worth of foot area plus the lines.
	// With the skip charged per note the second list would break early; with it
	// charged once it does not.
	e.vsize = 10*unity + 10*unity + 10*unity + skip
	if got := e.findPageBreak(two, 0); got != len(two) {
		t.Errorf("page broke at %d of %d: \\skip\\footins looks charged per note, not per page", got, len(two))
	}
}

// The assembled page lifts footnote bodies out of the content flow and stacks
// them below a separator rule.
func TestFootnotePageAssembly(t *testing.T) {
	e := New()
	e.hsize = 300 * unity
	content := &boxNode{kind: hbox, width: 100 * unity, height: 8 * unity}
	note := &boxNode{kind: vbox, width: 120 * unity, height: 10 * unity}
	page := e.assemblePage([]node{content, footnoteNode{body: note}}, 1)
	// The content box and the note box both appear, with a separator rule between.
	var boxes, rules int
	for _, n := range page.list {
		switch n.(type) {
		case *boxNode:
			boxes++
		case ruleNode:
			rules++
		}
	}
	if boxes != 2 {
		t.Errorf("assembled page has %d boxes, want 2 (content + note)", boxes)
	}
	if rules != 1 {
		t.Errorf("assembled page has %d rules, want 1 (footnote separator)", rules)
	}
}

// \thanks a DEUX moitiés, et n'en réparer qu'une déplace la perte.
//
// Il était défini pour jeter son argument (latex.go, classprims.go), et le
// recensement des avaleurs le donnait sur 29 papiers. La sonde de contenu —
// chercher les mots de l'argument dans le PDF de la référence ET dans le nôtre —
// en comptait 5 vraies pertes.
//
// ⛔ Le rendre \footnote{#1} ne suffit pas: \thanks vit dans \author, que
// \maketitle compose dans un \centerline, et une note dans une boîte n'atteint
// pas la page. Mesuré: le mot restait absent. Il faut ACCUMULER à l'appel et
// ÉMETTRE après le bloc de titre, ce que fait \maketitle.
func TestThanksReachesThePage(t *testing.T) {
	e, err := compile([]byte(`\documentclass{article}
\title{Un titre}
\author{Une autrice\thanks{A fine university.}}
\begin{document}
\maketitle
Corps.
\end{document}`), Options{})
	if err != nil {
		t.Fatal(err)
	}
	// ⛔ Sur e.mvl on ne voit que la MARQUE: le texte d'une note vit dans la zone
	// de pied que le constructeur de pages assemble. Chercher sur les PAGES.
	if got := pageText(e); !strings.Contains(got, "university") {
		t.Errorf("le texte du \\thanks n'atteint pas la page: %.200q", got)
	}
}

// …et il ne doit pas rester collé d'un \maketitle au suivant: \@thanks est vidé
// après émission, sinon le second titre réimprime la note du premier.
func TestThanksIsEmittedOnce(t *testing.T) {
	e, err := compile([]byte(`\documentclass{article}
\title{Un}
\author{A\thanks{Mot unique ici}}
\begin{document}
\maketitle
\title{Deux}
\author{B}
\maketitle
Corps.
\end{document}`), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(pageText(e), "unique"); n != 1 {
		t.Errorf("le \\thanks est composé %d fois, une seule attendue", n)
	}
}

// pageText rend le texte des PAGES assemblées, zone de pied comprise.
func pageText(e *Engine) string {
	var b strings.Builder
	for _, p := range e.Pages() {
		collectChars([]node{p}, &b)
	}
	return b.String()
}

// Et la voie SANS classe, que les deux tests ci-dessus ne touchent pas: avec un
// \documentclass, c'est article.cls qui émet \@thanks et le vide (article.cls:187
// et :193), et classprims.go qui définit \thanks. Les définitions de latex.go ne
// servent qu'au document qui ne charge aucune classe — et trois mutations les ont
// SURVÉCUES avant que ce test existe, parce que rien n'empruntait cette voie.
func TestThanksWithoutAClass(t *testing.T) {
	e := New()
	e.LoadLaTeX()
	e.SetFont(spMock{})
	src := `\hsize=300pt
\title{Un titre}
\author{Une autrice\thanks{A fine university.}}
\maketitle
Corps.`
	if _, err := e.Run(src); err != nil {
		t.Fatal(err)
	}
	if got := pageText(e); !strings.Contains(got, "university") {
		t.Errorf("sans classe, le \\thanks n'atteint pas la page: %.200q", got)
	}
	// Et il n'est pas réémis par un second \maketitle.
	e2 := New()
	e2.LoadLaTeX()
	e2.SetFont(spMock{})
	if _, err := e2.Run(`\hsize=300pt
\title{Un}\author{A\thanks{Mot unique ici}}\maketitle
\title{Deux}\author{B}\maketitle
Corps.`); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(pageText(e2), "unique"); n != 1 {
		t.Errorf("sans classe, le \\thanks est composé %d fois, une seule attendue", n)
	}
}

// Un \thanks VIDE ne produit rien. eptcs.cls écrit \thanks\relax, et en faire une
// note donne une marque et une ligne de pied que la référence n'a pas.
//
// ⛔ L'observable est la DIFFÉRENCE avec le même document sans \thanks, pas la
// présence d'un chiffre: le premier jet cherchait « 1 » et trouvait le FOLIO.
func TestEmptyThanksProducesNothing(t *testing.T) {
	page := func(author string) string {
		t.Helper()
		e, err := compile([]byte(`\documentclass{article}
\title{T}
\author{`+author+`}
\begin{document}
\maketitle
Corps.
\end{document}`), Options{})
		if err != nil {
			t.Fatal(err)
		}
		return pageText(e)
	}
	plain := page("A")
	for _, arg := range []string{"{}", `\relax`} {
		if got := page("A\\thanks" + arg); got != plain {
			t.Errorf("\\thanks%s a changé la page: %.120q contre %.120q", arg, got, plain)
		}
	}
	// Contrôle positif, sans quoi le test passerait aussi si \thanks était
	// redevenu un avaleur.
	if got := page("A\\thanks{Mot temoin ici}"); !strings.Contains(got, "temoin") {
		t.Errorf("le contrôle positif ne passe pas: %.120q", got)
	}
}

// A note lowers page_goal and leaves page_total and page_depth alone (tex.web:19638,
// 19652-19655). pdfTeX prints "%% goal height=531.45999" on a 550pt page holding one
// note where the engine used to print 550.0, charging the note to the total instead.
func TestFootnoteLowersTheGoalNotTheTotal(t *testing.T) {
	note := func(h, d int) footnoteNode {
		return footnoteNode{body: &boxNode{kind: vbox, height: h * unity, depth: d * unity}}
	}
	var p pageSoFar
	p.total, p.depth = 100*unity, 3*unity
	skip := glueSpec{width: 7 * unity, stretch: 4 * unity, shrink: 2 * unity}
	p.stretch[0], p.shrink = 8*unity, unity
	p.addNote(note(10, 2), true, skip)
	if p.total != 100*unity || p.depth != 3*unity {
		t.Errorf("total/depth = %d/%d, want unchanged 100/3 pt", p.total, p.depth)
	}
	// tex.web §1009: the first note adds the skip's stretch and shrink too.
	if p.stretch[0] != 12*unity || p.shrink != 3*unity {
		t.Errorf("stretch/shrink = %d/%d, want 12/3 pt", p.stretch[0], p.shrink)
	}
	if got, want := p.goalFor(550*unity), (550-7-12)*unity; got != want {
		t.Errorf("goal after one note = %d, want %d (vsize - skip - height - depth)", got, want)
	}
	p.addNote(note(10, 0), false, skip)
	if p.stretch[0] != 12*unity || p.shrink != 3*unity {
		t.Errorf("a later note changed the glue: %d/%d", p.stretch[0], p.shrink)
	}
	if got, want := p.goalFor(550*unity), (550-7-12-10)*unity; got != want {
		t.Errorf("goal after two notes = %d, want %d (the skip is paid once)", got, want)
	}
	// The badness reads the lowered goal: 531 pt of goal against 531 pt of total is
	// perfect, 550 would be a page 19 pt short.
	q := pageSoFar{total: 531 * unity, cut: 19 * unity, stretch: [4]int{unity}}
	if b := q.badnessOf(550 * unity); b != 0 {
		t.Errorf("badness = %v, want 0 at the lowered goal", b)
	}
}

// A note that fits lowers the goal by its height and depth (tex.web §1008). Once the page
// is split_up, every later note adds its float_cost and lowers nothing (§1008,
// tex.web:19610). The overflowing note here has two lines, so vert_break (§1010) finds a
// split the engine cannot perform: the stand-in marks split_up and adds footSplitStandIn
// (see insertNote), an approximation and not a tex.web value.
func TestInsertNoteSplitsUpAndCountsPenalties(t *testing.T) {
	note := func(h int) footnoteNode {
		return footnoteNode{body: &boxNode{kind: vbox, height: h * unity}}
	}
	skip := glueSpec{width: 10 * unity}
	vsize := 100 * unity
	p := pageSoFar{total: 50 * unity}
	p.insertNote(note(20), true, skip, vsize) // room: 100-10-50 = 40
	if p.splitUp || p.insertPenalties != 0 || p.cut != 30*unity {
		t.Fatalf("fitting note: splitUp=%v penalties=%d cut=%d", p.splitUp, p.insertPenalties, p.cut)
	}
	two := note(30) // room: 100-30-50 = 20 < 30
	two.body.list = []node{&boxNode{height: 15 * unity}, glueNode{}, &boxNode{height: 15 * unity}}
	// w = 70-50 = 20: the first line would fit, so §1010 splits. The split is not ported:
	// footSplitStandIn and the unchanged goal are this engine's stand-in, NOT TeX's
	// values. TeX adds 0 to insert_penalties here and lowers the goal by the 15pt line.
	p.insertNote(two, false, skip, vsize)
	if !p.splitUp || p.insertPenalties != footSplitStandIn || p.cut != 30*unity {
		t.Fatalf("overflowing note: splitUp=%v penalties=%d cut=%d", p.splitUp, p.insertPenalties, p.cut)
	}
	p.insertNote(note(1), false, skip, vsize)
	if p.insertPenalties != footSplitStandIn+20000 || p.cut != 30*unity {
		t.Fatalf("note after a split: penalties=%d cut=%d", p.insertPenalties, p.cut)
	}
}

// §1010 with vert_break answering null: a one-line note that does not fit cannot be split,
// so it stays WHOLE (page_goal takes all of it) and insert_penalties takes eject_penalty
// (tex.web:19677). A later note of the split_up page then costs \@MM = 20000.
func TestInsertNoteKeepsAnUnsplittableNoteWhole(t *testing.T) {
	note := func(h int) footnoteNode {
		return footnoteNode{body: &boxNode{kind: vbox, height: h * unity,
			list: []node{&boxNode{height: h * unity}}}}
	}
	p := pageSoFar{total: 50 * unity}
	p.insertNote(note(60), true, glueSpec{width: 10 * unity}, 100*unity)
	if !p.splitUp || p.insertPenalties != -10000 || p.cut != 70*unity {
		t.Fatalf("unsplittable note: splitUp=%v penalties=%d cut=%d", p.splitUp, p.insertPenalties, p.cut)
	}
	p.insertNote(note(1), false, glueSpec{}, 100*unity)
	if p.insertPenalties != 10000 || p.cut != 70*unity {
		t.Fatalf("note after it: penalties=%d cut=%d", p.insertPenalties, p.cut)
	}
}

// vert_break answers null when the end of the note is its least-cost break (§970-976).
func TestVertBreakAtEnd(t *testing.T) {
	line := func(h int) node { return &boxNode{height: h * unity} }
	two := []node{line(10), glueNode{}, line(10)}
	for _, c := range []struct {
		name string
		list []node
		h    int
		want bool
	}{
		{"one line, overfull: the only candidate", []node{line(10)}, 1, true},
		{"two lines, the first already too tall", two, 5, false},
		{"two lines, room for one", two, 15, false},
		{"two lines, room for both", two, 20, true},
		{"a forced break inside", []node{line(10), penaltyNode{penalty: -10000}, line(10)}, 40, false},
	} {
		if got := vertBreakAtEnd(c.list, c.h*unity); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// The page of go-tex/engine#1076's skipfil-5212: \skip\footins has 1fil, so once a note
// is on the page every breakpoint has b = 0 (§1007) and a \penalty-300 is the champion.
// The last one-line note overshoots what is left by less than the page's depth; TeX keeps
// it whole with insert_penalties -10000 (§1010), and the page ends after its line, not at
// the -300 before it.
func TestAnUnsplittableNoteEndsThePageAfterItsLine(t *testing.T) {
	e := New()
	if err := e.LoadLaTeX(); err != nil {
		t.Fatal(err)
	}
	e.storeSkip(e.getCount(e.eq["footins"].code), glueSpec{stretch: unity, stretchOrder: 1})
	e.setNamedSkip("topskip", glueSpec{})
	e.setNamedDimen("maxdepth", 10*unity)
	e.vsize = 100 * unity
	note := func(h int) footnoteNode {
		return footnoteNode{body: &boxNode{kind: vbox, height: h * unity,
			list: []node{&boxNode{height: h * unity}}}}
	}
	list := []node{
		&boxNode{height: 30 * unity},
		note(5),
		penaltyNode{penalty: -300},
		&boxNode{height: 30 * unity, depth: 5 * unity},
		note(33), // delta = 95-60-5 = 30 < 33 <= 35
		glueNode{},
		&boxNode{height: 1000 * unity},
	}
	if got := e.findPageBreak(list, 0); got != 5 {
		t.Errorf("break at %d, want 5 (after the line that carries the note)", got)
	}

	// §1005: a forced break fires the page but is its champion only if c <= least; a
	// -300 that insert_penalties brought to -10300 stays cheaper than -10000.
	// No glue between the two penalties: it would add the 5pt depth to page_total,
	// overfill the 62pt goal (60pt so far) and return before the forced break is judged.
	forced := append(list[:5:5], penaltyNode{penalty: -300},
		penaltyNode{penalty: -10000}, &boxNode{height: unity})
	if got := e.findPageBreak(forced, 0); got != 5 {
		t.Errorf("forced break: page ends at %d, want 5 (the cheaper champion)", got)
	}
}

// A note follows the line that cites it (tex.web §655, the ins_node moved out of the
// line), so the page builder charges the two together. Attached after the whole
// paragraph, the notes of go-tex/engine#1076's skipfil-5212 overfilled the page and
// ended it at the previous \section. A note with no line to follow (cited in a box,
// in another note, or in vertical mode) still reaches the list.
func TestANoteFollowsTheLineThatCitesIt(t *testing.T) {
	long := strings.Repeat(" mot", 60)
	for _, c := range []struct {
		name, src string
		notes     int
		first     bool // the notes follow line 1; otherwise the last line
	}{
		{"footnote", `mot\footnote{n}` + long, 1, true},
		{"footnotetext", `mot\footnotemark\footnotetext{n}` + long, 1, true},
		{"footnotetext in vertical mode", `\footnotetext{n}mot` + long, 1, false},
		{"in a box", `\hbox{mot\footnote{n}}` + long, 1, false},
		{"in another note", `mot\footnote{n\footnote{m}}` + long, 2, true},
	} {
		e := New()
		if err := e.LoadLaTeX(); err != nil {
			t.Fatal(err)
		}
		e.SetFont(spMock{})
		if _, err := e.Run(`\hsize=200pt ` + c.src + `\par`); err != nil {
			t.Fatal(c.name, ": ", err)
		}
		var lines, notes int
		var after []int
		for _, n := range e.mvl {
			switch n.(type) {
			case *boxNode:
				lines++
			case footnoteNode:
				notes++
				after = append(after, lines)
			}
		}
		if lines < 2 || notes != c.notes {
			t.Fatalf("%s: %d lines, %d notes, want several lines and %d", c.name, lines, notes, c.notes)
		}
		want := lines
		if c.first {
			want = 1
		}
		for _, got := range after {
			if got != want {
				t.Errorf("%s: note after line %d of %d, want %d", c.name, got, lines, want)
			}
		}
	}
}

// footinsGlue returns the register's own glue when anything set it, and the class
// default (size10.clo:203, 9pt plus 4pt minus 2pt) when nobody did.
func TestFootinsGlueReadsTheRegisterOrTheDefault(t *testing.T) {
	e := New()
	if err := e.LoadLaTeX(); err != nil {
		t.Fatal(err)
	}
	e.SetFont(spMock{})
	m := e.eq["footins"]
	if m == nil || m.kind != mCountRef {
		t.Fatal("no \\footins register")
	}
	def := glueSpec{width: 9 * unity, stretch: 4 * unity, shrink: 2 * unity}
	own := glueSpec{width: 7 * unity, stretch: 3 * unity, shrink: unity}
	e.storeSkip(e.getCount(m.code), own)
	if g := e.footinsGlue(); g != own {
		t.Errorf("a set register: got %+v, want %+v", g, own)
	}
	// Width zero with a stretch is a register something wrote: honoured.
	fil := glueSpec{stretch: unity, stretchOrder: 1}
	e.storeSkip(e.getCount(m.code), fil)
	if g := e.footinsGlue(); g != fil {
		t.Errorf("0pt plus 1fil: got %+v, want it verbatim", g)
	}
	// Wholly zero and never installed by a class: nobody set it, the default stands.
	e.storeSkip(e.getCount(m.code), glueSpec{})
	if g := e.footinsGlue(); g != def {
		t.Errorf("an empty register: got %+v, want the default %+v", g, def)
	}
	// Once the class kernel has installed a value, zero is the document's choice.
	e.setFootinsSkip(7 * unity)
	e.storeSkip(e.getCount(m.code), glueSpec{})
	if g := e.footinsGlue(); g != (glueSpec{}) || e.footinsSkip() != 0 {
		t.Errorf("an explicit 0pt after the kernel: got %+v, want zero", g)
	}
}

// tex.web §1005: insert_penalties >= 10000 makes every later breakpoint awful_bad even
// though page_total is far below the goal. The note below does not fit in what is left
// of the page, so the page ends at the champion recorded before the note; the same
// list with a note that fits goes on to a later break.
func TestAnOverflowingNoteEndsThePageBeforeIt(t *testing.T) {
	list := func(noteHeight int) []node {
		return []node{
			&boxNode{height: ptToSP(30)},
			glueNode{},
			&boxNode{height: ptToSP(30)},
			footnoteNode{body: &boxNode{kind: vbox, height: noteHeight * unity}},
			glueNode{},
			&boxNode{height: ptToSP(10)},
			glueNode{},
			&boxNode{height: ptToSP(1000)},
		}
	}
	e := New()
	e.setNamedSkip("topskip", glueSpec{})
	e.setNamedDimen("maxdepth", 0)
	e.vsize = ptToSP(100)
	fit := e.findPageBreak(list(10), 0)
	over := e.findPageBreak(list(80), 0)
	if over != 1 {
		t.Errorf("overflowing note: break at %d, want 1 (the champion before the note)", over)
	}
	if fit <= over {
		t.Errorf("note that fits: break at %d, want later than %d", fit, over)
	}
}
