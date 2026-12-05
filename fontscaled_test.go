package engine

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	texmath "github.com/go-tex/math"
)

// \font\x=<file> scaled n goes through doFont: n outside 1..32768 is tex.web
// §1258 "Illegal magnification", changed to 1000 (the 10pt design size). The
// rule is scaledFontPt, but only this test sees doFont call it: reverting
// io.go's `sizePt = scaledFontPt(e.scanInt())` to the bare 10*n/1000 gives a
// 400pt face for 40000 and fails here.
func TestFontScaledThroughDoFont(t *testing.T) {
	// Forward slashes: TeX would read the backslashes of a Windows path as
	// control sequences.
	fp := filepath.ToSlash(filepath.Join(t.TempDir(), "dflt.ttf"))
	if err := os.WriteFile(fp, texmath.DefaultFont(), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		n    string
		want float64
	}{
		{"1200", 12}, // control: in range, scaled from the 10pt design size
		{"40000", 10},
		{"32769", 10},
		{"0", 10},
		{"-5", 10},
	}
	for _, c := range cases {
		e := New()
		if _, err := e.Run(`\font\x={` + fp + `} scaled ` + c.n + ` \x`); err != nil {
			t.Fatalf("scaled %s: %v", c.n, err)
		}
		if got := e.curFont.sizePt(); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("\\font scaled %s: face is %gpt, want %g", c.n, got, c.want)
		}
	}
}
