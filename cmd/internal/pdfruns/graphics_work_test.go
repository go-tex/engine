// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package pdfruns

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/go-pdfkit/reader"
)

// objectsPDF assembles a PDF from object bodies numbered 1, 2, ... in order
// (object 1 is the catalog).
func objectsPDF(objs []string) []byte {
	var sb strings.Builder
	sb.WriteString("%PDF-1.4\n")
	offs := make([]int, len(objs))
	for i, o := range objs {
		offs[i] = sb.Len()
		fmt.Fprintf(&sb, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := sb.Len()
	fmt.Fprintf(&sb, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offs {
		fmt.Fprintf(&sb, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&sb, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return []byte(sb.String())
}

// flateFormObj is a form whose decoded stream is n spaces.
func flateFormObj(t *testing.T, n int) string {
	t.Helper()
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	if _, err := w.Write(bytes.Repeat([]byte{' '}, n)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("<< /Type /XObject /Subtype /Form /BBox [0 0 10 10] /Filter /FlateDecode /Length %d >>\nstream\n%s\nendstream", z.Len(), z.String())
}

func streamObj(dict, body string) string {
	return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(body), body)
}

func readAll(t *testing.T, objs []string, pages int) (*GraphicsReader, [][]Graphic) {
	t.Helper()
	doc, err := Open(objectsPDF(objs))
	if err != nil {
		t.Fatal(err)
	}
	gr := NewGraphicsReader(doc)
	var out [][]Graphic
	for p := 1; p <= pages; p++ {
		var gs []Graphic
		noPanic(t, "Page", func() { gs, err = gr.Page(p) })
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, gs)
	}
	return gr, out
}

// noPanic runs f and fails the test by assertion, not by a crash, when f panics:
// a guard that is gone must read as a wrong answer, never as a PANIC that ends
// the whole test binary.
func noPanic(t *testing.T, what string, f func()) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("%s panicked: %v", what, r)
		}
	}()
	f()
}

// One form over the size limit, drawn through 300 wrappers: the form is read
// once, not once per wrapper, and the refusal is charged what it may have
// inflated (the limit), not one byte. This is the review's 52 KB probe: it took
// 600 decodes before.
func TestRefusedFormBehindManyWrappersIsReadOnce(t *testing.T) {
	const wrappers = 300
	var res strings.Builder
	var paints strings.Builder
	for i := 0; i < wrappers; i++ {
		fmt.Fprintf(&res, " /W%d %d 0 R", i, 6+i)
		fmt.Fprintf(&paints, "/W%d Do ", i)
	}
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Resources << /XObject <<%s >> >> /Contents 4 0 R >>", res.String()),
		streamObj("", paints.String()),
		flateFormObj(t, maxFormBytes+1),
	}
	for i := 0; i < wrappers; i++ {
		objs = append(objs, streamObj("/Type /XObject /Subtype /Form /BBox [0 0 10 10] /Resources << /XObject << /X 5 0 R >> >>", "q 1 0 0 1 0 0 cm /X Do Q"))
	}
	wrapperHops.Store(0)
	gr, pages := readAll(t, objs, 1)
	if len(pages[0]) != wrappers {
		t.Fatalf("%d graphics, want %d", len(pages[0]), wrappers)
	}
	for i, g := range pages[0] {
		if g.Digest != "" || g.DigestWhy != WhyLimit {
			t.Fatalf("graphic %d: digest %q why %q, want none and %q", i, g.Digest, g.DigestWhy, WhyLimit)
		}
	}
	if want := wrappers + 1; gr.decodes != want || wrapperHops.Load() != int64(want) {
		t.Errorf("%d decodes (%d hops), want %d: every wrapper once and the shared form once", gr.decodes, wrapperHops.Load(), want)
	}
	if gr.charged < maxFormBytes {
		t.Errorf("charged %d bytes, want the refused form charged its limit (%d)", gr.charged, maxFormBytes)
	}
}

// Ten distinct forms over the limit, spread over five pages and each painted
// from several: the document pays for 32 MiB of refusals and no more (8 forms),
// the ninth and tenth are refused for the budget without a decode, and a second
// page painting the same forms decodes none. This is the review's 100-page probe
// in miniature: it took 800 decodes before.
func TestDocumentBudgetBoundsRefusedForms(t *testing.T) {
	const forms, pages = 10, 5
	var res strings.Builder
	for j := 0; j < forms; j++ {
		fmt.Fprintf(&res, " /F%d %d 0 R", j, 3+2*pages+j)
	}
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"",
	}
	var kids strings.Builder
	for i := 0; i < pages; i++ {
		fmt.Fprintf(&kids, " %d 0 R", 3+i)
	}
	objs[1] = fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", kids.String(), pages)
	for i := 0; i < pages; i++ {
		objs = append(objs, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Resources << /XObject <<%s >> >> /Contents %d 0 R >>", res.String(), 3+pages+i))
	}
	for i := 0; i < pages; i++ {
		// Every page paints every form.
		var paints strings.Builder
		for j := 0; j < forms; j++ {
			fmt.Fprintf(&paints, "/F%d Do ", j)
		}
		objs = append(objs, streamObj("", paints.String()))
	}
	for j := 0; j < forms; j++ {
		objs = append(objs, flateFormObj(t, maxFormBytes+1))
	}
	wrapperHops.Store(0)
	gr, got := readAll(t, objs, pages)
	if want := docDecodeBudget / maxFormBytes; gr.decodes != want {
		t.Errorf("%d decodes over %d pages x %d forms, want %d (the budget buys that many refusals)", gr.decodes, pages, forms, want)
	}
	if gr.charged != docDecodeBudget {
		t.Errorf("charged %d bytes, want exactly the budget %d", gr.charged, docDecodeBudget)
	}
	for p, gs := range got {
		for j, g := range gs {
			want := WhyLimit
			if j >= docDecodeBudget/maxFormBytes {
				want = WhyBudget
			}
			if g.Digest != "" || g.DigestWhy != want {
				t.Fatalf("page %d form %d: digest %q why %q, want none and %q", p+1, j, g.Digest, g.DigestWhy, want)
			}
		}
	}
}

// The budget runs out in the middle of a refusal: a form refused at a limit
// smaller than maxFormBytes is refused for the BUDGET (the same form would have
// been read at 4 MiB with a fresh one), and it is charged that smaller limit.
func TestPartialBudgetRefusalIsNamedBudget(t *testing.T) {
	const big = 8
	var res, paints strings.Builder
	for j := 0; j <= big; j++ {
		fmt.Fprintf(&res, " /F%d %d 0 R", j, 5+j)
		fmt.Fprintf(&paints, "/F%d Do ", j)
	}
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Resources << /XObject <<%s >> >> /Contents 4 0 R >>", res.String()),
		streamObj("", paints.String()),
		flateFormObj(t, 1<<20), // a 1 MiB form with a digest
	}
	for j := 0; j < big; j++ {
		objs = append(objs, flateFormObj(t, maxFormBytes+1))
	}
	gr, pages := readAll(t, objs, 1)
	gs := pages[0]
	if len(gs) != big+1 || gs[0].Digest == "" {
		t.Fatalf("graphics %+v, want %d with a digest for the first", gs, big+1)
	}
	for j := 1; j < big; j++ {
		if gs[j].DigestWhy != WhyLimit {
			t.Errorf("form %d: why %q, want %q", j, gs[j].DigestWhy, WhyLimit)
		}
	}
	if gs[big].DigestWhy != WhyBudget {
		t.Errorf("last form: why %q, want %q (refused at a limit cut by the budget)", gs[big].DigestWhy, WhyBudget)
	}
	if gr.charged != docDecodeBudget || gr.decodes != big+1 {
		t.Errorf("charged %d in %d decodes, want exactly the budget %d in %d", gr.charged, gr.decodes, docDecodeBudget, big+1)
	}
}

// Two wrappers drawing each other end at the first repeat (3 steps), not at the
// depth bound: the cached steps would otherwise be walked again and again.
func TestWrapperCycleEndsAtTheFirstRepeat(t *testing.T) {
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Resources << /XObject << /F0 5 0 R >> >> /Contents 4 0 R >>",
		streamObj("", "/F0 Do"),
		streamObj("/Type /XObject /Subtype /Form /BBox [0 0 10 10] /Resources << /XObject << /X 6 0 R >> >>", "/X Do"),
		streamObj("/Type /XObject /Subtype /Form /BBox [0 0 10 10] /Resources << /XObject << /X 5 0 R >> >>", "/X Do"),
	}
	gr, pages := readAll(t, objs, 1)
	if g := pages[0][0]; g.Digest != "" || g.DigestWhy != WhyChain {
		t.Errorf("graphic %+v, want no digest, why %q", g, WhyChain)
	}
	if gr.walks != 3 || gr.decodes != 2 {
		t.Errorf("%d walk steps, %d decodes, want 3 and 2", gr.walks, gr.decodes)
	}
}

// A wrapper whose target is not a stream has no digest, why chain.
func TestWrapperToANonStreamIsAChain(t *testing.T) {
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Resources << /XObject << /F0 5 0 R >> >> /Contents 4 0 R >>",
		streamObj("", "/F0 Do"),
		streamObj("/Type /XObject /Subtype /Form /BBox [0 0 10 10] /Resources << /XObject << /X 6 0 R >> >>", "/X Do"),
		"<< /Not /AStream >>",
	}
	_, pages := readAll(t, objs, 1)
	if len(pages[0]) != 1 || pages[0][0].Digest != "" || pages[0][0].DigestWhy != WhyChain {
		t.Errorf("graphics %+v, want one form, no digest, why %q", pages[0], WhyChain)
	}
}

// A filter nobody implements has no digest because it is undecodable, and costs
// the budget the whole limit: the rule is closed by default, and a stage that did
// not run clean says nothing about the work it did.
func TestUndecodableFormIsNamedAndCheap(t *testing.T) {
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Resources << /XObject << /F0 5 0 R >> >> /Contents 4 0 R >>",
		streamObj("", "/F0 Do"),
		streamObj("/Type /XObject /Subtype /Form /BBox [0 0 10 10] /Filter /NoSuchDecode", "xxxx"),
	}
	gr, pages := readAll(t, objs, 1)
	if len(pages[0]) != 1 || pages[0][0].Digest != "" || pages[0][0].DigestWhy != WhyUndecodable {
		t.Fatalf("graphics %+v, want one form without digest, why %q", pages[0], WhyUndecodable)
	}
	if gr.decodes != 1 || gr.charged != maxFormBytes {
		t.Errorf("%d decodes charging %d bytes, want 1 decode and the limit", gr.decodes, gr.charged)
	}
}

// A form with a digest, an image and an inline image carry no reason.
func TestDigestWhyIsEmptyWithADigest(t *testing.T) {
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Resources << /XObject << /F0 5 0 R >> >> /Contents 4 0 R >>",
		streamObj("", "/F0 Do"),
		streamObj("/Type /XObject /Subtype /Form /BBox [0 0 10 10]", "0 0 5 5 re f"),
	}
	_, pages := readAll(t, objs, 1)
	if g := pages[0][0]; g.Digest == "" || g.DigestWhy != "" {
		t.Errorf("graphic %+v, want a digest and no reason", g)
	}
}

// zlibBytes deflates b.
func zlibBytes(t *testing.T, b []byte) []byte {
	t.Helper()
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	if _, err := w.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return z.Bytes()
}

// The review's alias probe, generated: one form compressed twice, painted
// through 1000 indirect objects that each only name it. The form is read once,
// and the budget is charged for BOTH filter stages (the inner stream and the
// final bytes), not for the last output alone.
func TestAliasesOfADoubleFlateFormAreReadOnceAndChargedPerStage(t *testing.T) {
	const aliases = 1000
	const n = 1 << 20
	inner := zlibBytes(t, bytes.Repeat([]byte{' '}, n))
	outer := zlibBytes(t, inner)
	var res, paints strings.Builder
	for i := 0; i < aliases; i++ {
		fmt.Fprintf(&res, " /A%d %d 0 R", i, 6+i)
		fmt.Fprintf(&paints, "/A%d Do ", i)
	}
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Resources << /XObject <<%s >> >> /Contents 4 0 R >>", res.String()),
		streamObj("", paints.String()),
		streamObj("/Type /XObject /Subtype /Form /BBox [0 0 10 10] /Filter [/FlateDecode /FlateDecode]", string(outer)),
	}
	for i := 0; i < aliases; i++ {
		objs = append(objs, "5 0 R")
	}
	wrapperHops.Store(0)
	gr, pages := readAll(t, objs, 1)
	if len(pages[0]) != aliases {
		t.Fatalf("%d graphics, want %d", len(pages[0]), aliases)
	}
	for i, g := range pages[0] {
		if g.Digest == "" || g.Digest != pages[0][0].Digest {
			t.Fatalf("graphic %d: digest %q, want the one digest of the form (%q)", i, g.Digest, pages[0][0].Digest)
		}
	}
	if gr.decodes != 1 || wrapperHops.Load() != 1 {
		t.Errorf("%d decodes (%d hops) for %d aliases of one form, want 1", gr.decodes, wrapperHops.Load(), aliases)
	}
	if want := len(inner) + n; gr.charged != want {
		t.Errorf("charged %d bytes, want %d: the inner stream (%d) and the final bytes (%d)", gr.charged, want, len(inner), n)
	}
}

// The review's predictor probe, generated: distinct forms that each inflate to
// the size limit and then fail in the predictor, which leaves the decoder with
// empty Data. Each must be charged what it may have inflated, so the document
// budget buys a handful of decodes, not one per form.
func TestFailedPredictorAfterInflationIsChargedTheLimit(t *testing.T) {
	const forms = 60
	spaces := bytes.Repeat([]byte{' '}, maxFormBytes)
	inner := zlibBytes(t, spaces)
	outer := zlibBytes(t, inner)
	for _, c := range []struct {
		name, filter, parms string
		raw                 []byte
	}{
		{"second stage of a chain", "[/FlateDecode /FlateDecode]", "[null << /Predictor 5 >>]", outer},
		{"single filter", "/FlateDecode", "<< /Predictor 5 >>", inner},
	} {
		t.Run(c.name, func(t *testing.T) {
			var res, paints strings.Builder
			for i := 0; i < forms; i++ {
				fmt.Fprintf(&res, " /F%d %d 0 R", i, 5+i)
				fmt.Fprintf(&paints, "/F%d Do ", i)
			}
			objs := []string{
				"<< /Type /Catalog /Pages 2 0 R >>",
				"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
				fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Resources << /XObject <<%s >> >> /Contents 4 0 R >>", res.String()),
				streamObj("", paints.String()),
			}
			for i := 0; i < forms; i++ {
				objs = append(objs, streamObj("/Type /XObject /Subtype /Form /BBox [0 0 10 10] /Filter "+c.filter+" /DecodeParms "+c.parms, string(c.raw)))
			}
			gr, pages := readAll(t, objs, 1)
			if len(pages[0]) != forms {
				t.Fatalf("%d graphics, want %d", len(pages[0]), forms)
			}
			if want := docDecodeBudget / maxFormBytes; gr.decodes != want {
				t.Errorf("%d decodes of %d forms, want %d: each refusal is charged the limit it may have inflated", gr.decodes, forms, want)
			}
		})
	}
}

// TestZeroValuesAreNotForms holds the guards on a missing object and on the
// zero stream: resolve of nothing is nothing, and no zero stream is a form.
func TestZeroValuesAreNotForms(t *testing.T) {
	doc, err := Open(objectsPDF([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [] /Count 0 >>",
	}))
	if err != nil {
		t.Fatal(err)
	}
	noPanic(t, "resolve(nil)", func() {
		if got := resolve(doc, nil); got != nil {
			t.Errorf("resolve(nil) = %#v, want nil", got)
		}
	})
	noPanic(t, "isFormStream", func() {
		if isFormStream(doc, nil) {
			t.Error("a nil stream is a form")
		}
		if isFormStream(doc, &reader.Stream{}) {
			t.Error("a stream with no dictionary is a form")
		}
		form := &reader.Stream{Dict: reader.Dict{"Subtype": reader.Name("Form")}}
		if !isFormStream(doc, form) {
			t.Error("a form stream is not a form")
		}
		img := &reader.Stream{Dict: reader.Dict{"Subtype": reader.Name("Image")}}
		if isFormStream(doc, img) {
			t.Error("an image stream is a form")
		}
	})
}

// final leaves an object that is not a reference as it is, and ends a chain of
// references at the last one (a missing object ends it too).
func TestFinalOfAReferenceChain(t *testing.T) {
	doc, err := Open(objectsPDF([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [] /Count 0 >>",
		"4 0 R",
		"5 0 R",
		"<< /A 1 >>",
	}))
	if err != nil {
		t.Fatal(err)
	}
	g := NewGraphicsReader(doc)
	if got := g.final(reader.Name("X")); got != reader.Name("X") {
		t.Errorf("final of a name = %v, want the name itself", got)
	}
	if got := g.final(reader.Ref{Num: 3}); got != (reader.Ref{Num: 5}) {
		t.Errorf("final of 3 0 R = %v, want 5 0 R", got)
	}
	if got := g.final(reader.Ref{Num: 77}); got != (reader.Ref{Num: 77}) {
		t.Errorf("final of a missing object = %v, want it unchanged", got)
	}
	// A lookup that fails (the document cannot be repaired) ends no chain: the
	// object is known by the reference it was reached by, not by the one before
	// the failure (3 -> 4 -> 5, and the lookup of 5 fails).
	g.get = func(r reader.Ref) (reader.Object, error) {
		if r.Num == 5 {
			return nil, errors.New("lookup failed")
		}
		return doc.Get(r)
	}
	if got := g.final(reader.Ref{Num: 3}); got != (reader.Ref{Num: 3}) {
		t.Errorf("final of a chain whose lookup fails = %v, want the reference it was reached by (3 0 R)", got)
	}
}

// read of no stream is undecodable and charges nothing.
func TestReadOfNoStreamIsUndecodableAndFree(t *testing.T) {
	doc, err := Open(objectsPDF([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [] /Count 0 >>",
	}))
	if err != nil {
		t.Fatal(err)
	}
	g := NewGraphicsReader(doc)
	var st step
	noPanic(t, "read(nil)", func() { st = g.read(nil) })
	if st.why != WhyUndecodable || st.digest != "" || st.next != nil {
		t.Errorf("read(nil) = %+v, want only why %q", st, WhyUndecodable)
	}
	if g.charged != 0 || g.decodes != 0 {
		t.Errorf("read(nil) charged %d in %d decodes, want none", g.charged, g.decodes)
	}
}

// A filter array holding something that is not a name is not run.
func TestFilterChainWithANonNameIsRefused(t *testing.T) {
	doc, err := Open(objectsPDF([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [] /Count 0 >>",
	}))
	if err != nil {
		t.Fatal(err)
	}
	g := NewGraphicsReader(doc)
	s := &reader.Stream{Dict: reader.Dict{"Filter": reader.Array{reader.Name("FlateDecode"), reader.Dict{}}}}
	if _, _, ok := g.filterChain(s); ok {
		t.Error("a filter array with a non-name was accepted")
	}
}

// A document budget spent by the FIRST stage of a chain refuses the next stage
// without running it: the form is named budget and nothing more is charged.
func TestBudgetSpentMidChainRefusesTheNextStage(t *testing.T) {
	const n = 1 << 16
	inner := zlibBytes(t, bytes.Repeat([]byte{' '}, n))
	outer := zlibBytes(t, inner)
	doc, err := Open(objectsPDF([]string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Resources << /XObject << /F 5 0 R >> >> /Contents 4 0 R >>",
		streamObj("", "/F Do"),
		streamObj("/Type /XObject /Subtype /Form /BBox [0 0 10 10] /Filter [/FlateDecode /FlateDecode]", string(outer)),
	}))
	if err != nil {
		t.Fatal(err)
	}
	gr := NewGraphicsReader(doc)
	gr.budget = len(inner)
	gs, err := gr.Page(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) != 1 || gs[0].Digest != "" || gs[0].DigestWhy != WhyBudget {
		t.Fatalf("graphics %+v, want one form, no digest, why %q", gs, WhyBudget)
	}
	if gr.charged != len(inner) {
		t.Errorf("charged %d, want %d: only the first stage ran", gr.charged, len(inner))
	}
}

// A chain of more filters than maxFilters is not run at all.
func TestFilterChainPastTheBoundIsUndecodableAndFree(t *testing.T) {
	var names strings.Builder
	for i := 0; i <= maxFilters; i++ {
		names.WriteString(" /FlateDecode")
	}
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 100] /Resources << /XObject << /F 5 0 R >> >> /Contents 4 0 R >>",
		streamObj("", "/F Do"),
		streamObj(fmt.Sprintf("/Type /XObject /Subtype /Form /BBox [0 0 10 10] /Filter [%s ]", names.String()), "x"),
	}
	gr, pages := readAll(t, objs, 1)
	if g := pages[0][0]; g.Digest != "" || g.DigestWhy != WhyUndecodable {
		t.Errorf("digest %q why %q, want none and %q", g.Digest, g.DigestWhy, WhyUndecodable)
	}
	if gr.charged != 0 {
		t.Errorf("charged %d bytes, want 0: no filter was run", gr.charged)
	}
}
