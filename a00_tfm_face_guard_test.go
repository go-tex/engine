package engine

import (
	"math"
	"testing"
)

// Each case pins one guard of tfm_face.go on both sides: the face that has a
// TFM answers, the face that has none (or a size TeX cannot scale) gets nil.

func tfmFaceOf(file string, pt float64) *OpenTypeFont {
	return &OpenTypeFont{fileName: file, pt: pt}
}

// recoverAsError turns a panic into a failed assertion, so a removed check
// fails the test that asserts it instead of killing the test binary.
func recoverAsError(t *testing.T) {
	t.Helper()
	if r := recover(); r != nil {
		t.Errorf("panicked: %v", r)
	}
}

func TestTFMSizedAnswersForAnEmbeddedDesign(t *testing.T) {
	f := tfmFaceOf("lmroman10-regular", 10)
	a := f.tfmSized()
	if a == nil {
		t.Fatal("lmroman10-regular has a TFM and tfmSized answered nil")
	}
	// The answer is memoised: asking again gives the same scaled font, not a
	// second parse and scale.
	if b := f.tfmSized(); b != a {
		t.Error("tfmSized scaled the TFM again on the second call")
	}
	if n := testing.AllocsPerRun(20, func() { f.tfmSized() }); n != 0 {
		t.Errorf("a memoised tfmSized allocates %v times", n)
	}
}

func TestTFMSizedNilMemoisedWithoutTFM(t *testing.T) {
	defer recoverAsError(t)
	for _, file := range []string{
		"",                   // no file name
		"nodash",             // no style part
		"lmroman10",          // no style part, digits
		"lmroman-regular",    // no size digits
		"nonesuch10-regular", // a design without a TFM
		"lmroman99-regular",  // a known design at a size no TFM is embedded for
	} {
		f := tfmFaceOf(file, 10)
		if s := f.tfmSized(); s != nil {
			t.Errorf("%q: tfmSized = %v, want nil", file, s)
		}
		if !f.tfmDone {
			t.Errorf("%q: the miss is not memoised", file)
		}
	}
}

// A name with no "-" is refused before the key is built. The concatenation of
// a key longer than the compiler's 32-byte scratch buffer allocates, so the
// early answer is the one that costs nothing.
func TestLMTFMNameRefusesANameWithoutAStyleAtNoCost(t *testing.T) {
	const long = "lmromanslantboldextendedunicaseverylongstem10"
	if got := lmTFMName(long); got != "" {
		t.Fatalf("lmTFMName(%q) = %q, want \"\"", long, got)
	}
	if n := testing.AllocsPerRun(50, func() { lmTFMName(long) }); n != 0 {
		t.Errorf("a name with no style allocates %v times, want 0", n)
	}
}

func TestTFMSizedRefusesSizesTeXCannotScale(t *testing.T) {
	defer recoverAsError(t)
	for _, pt := range []float64{0, -1, math.NaN(), math.Inf(1), math.Inf(-1), 1e-9} {
		f := tfmFaceOf("lmroman10-regular", pt)
		if s := f.tfmSized(); s != nil {
			t.Errorf("size %v: tfmSized = %v, want nil", pt, s)
		}
		if s := f.tfmSized(); s != nil {
			t.Errorf("size %v: the cached tfmSized = %v, want nil", pt, s)
		}
	}
}

// A face with no TFM, or a size TeX cannot scale, answers (0, false) and does
// not crash: the nil check in tfmItalic is what stands between them.
func TestTFMItalicNeverPanicsWithoutATFM(t *testing.T) {
	for _, f := range []*OpenTypeFont{
		tfmFaceOf("nonesuch10-regular", 10), // no TFM for the design
		tfmFaceOf("lmroman99-regular", 10),  // no TFM at the size
		tfmFaceOf("lmroman10-regular", 0),   // a size TeX cannot scale
		tfmFaceOf("", 10),
	} {
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("tfmItalic panicked on a font with no TFM (%q, %v): %v", f.fileName, f.pt, r)
				}
			}()
			if ic, ok := f.tfmItalic('f'); ic != 0 || ok {
				t.Errorf("%q: tfmItalic('f') = (%d, %v), want (0, false)", f.fileName, ic, ok)
			}
		}()
	}
}

func TestTFMItalicOnlyForASCIILettersAndDigits(t *testing.T) {
	f := tfmFaceOf("lmroman10-italic", 10)
	if _, ok := f.tfmItalic('f'); !ok {
		t.Fatal("tfmItalic refused a letter of an embedded italic face")
	}
	for _, r := range []rune{'.', ' ', '-', '/', '[', '`', '{', '\u00e9', 0, 0x10FFFF} {
		if ic, ok := f.tfmItalic(r); ok || ic != 0 {
			t.Errorf("tfmItalic(%q) = %d, %v; only ASCII letters and digits answer", r, ic, ok)
		}
	}
	for _, r := range []rune{'a', 'z', 'A', 'Z', '0', '9'} {
		if _, ok := f.tfmItalic(r); !ok {
			t.Errorf("tfmItalic(%q) refused", r)
		}
	}
}
