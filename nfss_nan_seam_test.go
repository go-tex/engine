package engine

import (
	"math"
	"testing"
)

// int64(NaN) is MinInt64 on amd64 and 0 on arm64 (Go leaves it undefined). On
// arm64 a NaN size converts to 0 and would select a font at the improper size
// 0; the guard in nfssSelect must refuse it on both. This runs the arm64
// conversion on every host.
func TestNFSSRefusesNaNWhateverTheConversionAnswers(t *testing.T) {
	old := sizeToInt64
	defer func() { sizeToInt64 = old }()
	for name, conv := range map[string]func(float64) int64{
		"amd64": func(v float64) int64 {
			if v != v {
				return math.MinInt64
			}
			return int64(v)
		},
		"arm64": func(v float64) int64 {
			if v != v {
				return 0
			}
			return int64(v)
		},
	} {
		sizeToInt64 = conv
		for _, pt := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
			if f, ok := nfssSelect(nfssT1, "lmr", "m", "n", pt); ok {
				t.Errorf("%s conversion: size %v selected %+v, want a refusal", name, pt, f)
			}
		}
	}
}
