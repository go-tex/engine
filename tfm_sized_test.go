package engine

import "testing"

// sizedTFM holds both refusals of tfmSized; each is asserted on its own, by the
// error it returns.

func TestSizedTFMRefusesAnUnknownName(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("sizedTFM panicked on a name with no embedded TFM: %v", r)
		}
	}()
	s, err := sizedTFM("ec-nonesuch10", 10)
	if s != nil || err == nil {
		t.Fatalf("sizedTFM(unknown) = (%v, %v), want (nil, error)", s, err)
	}
	if want := `tfm ec-nonesuch10: engine: no embedded TFM "ec-nonesuch10"`; err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
}

// 1e-9pt is positive, so boundFontPt keeps it, and rounds to 0sp, which Scale
// refuses (tex.web §1259 would take the `at' size to 0sp too).
func TestSizedTFMRefusesASizeScaleCannotTake(t *testing.T) {
	s, err := sizedTFM("ec-lmr10", 1e-9)
	if s != nil || err == nil {
		t.Fatalf("sizedTFM(1e-9pt) = (%v, %v), want (nil, error)", s, err)
	}
	if got := err.Error(); len(got) < len("tfm ec-lmr10 at 1e-09pt: ") || got[:len("tfm ec-lmr10 at 1e-09pt: ")] != "tfm ec-lmr10 at 1e-09pt: " {
		t.Errorf("error = %q, want the prefix %q", got, "tfm ec-lmr10 at 1e-09pt: ")
	}
}

func TestSizedTFMScalesToTheExactSp(t *testing.T) {
	for _, c := range []struct {
		pt   float64
		want int64
	}{{10, 655360}, {12.5, 819200}, {0.5, 32768}} {
		s, err := sizedTFM("ec-lmr10", c.pt)
		if err != nil || s == nil {
			t.Fatalf("sizedTFM(%gpt) = (%v, %v)", c.pt, s, err)
		}
		if int64(s.Size) != c.want {
			t.Errorf("sizedTFM(%gpt).Size = %d sp, want %d", c.pt, s.Size, c.want)
		}
	}
}
