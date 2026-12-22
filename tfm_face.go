package engine

import (
	"fmt"
	"math"
	"strings"

	"github.com/go-tex/tfm"
)

// A Latin Modern face is drawn from an OpenType file, but TeX measures it from
// the TFM of the same design, which is what pdflatex reads. This file links the
// two: the metrics a TeX document can ask a face for (\fontdimen, the italic
// correction) come from the TFM, the drawing stays with the OpenType program.
// Stage 2 of go-tex/engine#1044's plan covers \fontdimen and the italic
// correction; heights, depths, widths and the lig/kern program follow.

// lmTFMStem maps a Latin Modern OpenType file name, less its design size, to the
// stem of its TFM name (lmroman10-italic is lmri10).
var lmTFMStem = map[string]string{
	"lmroman-regular":      "lmr",
	"lmroman-bold":         "lmbx",
	"lmroman-italic":       "lmri",
	"lmromanslant-regular": "lmro",
	"lmmono-regular":       "lmtt",
	"lmsans-regular":       "lmss",
	"lmsans-oblique":       "lmsso",
	"lmsans-bold":          "lmssbx",
	"lmsans-boldoblique":   "lmssbo",
}

// lmTFMName is the T1 TFM ("ec-lmr9") for an OpenType file name
// ("lmroman9-regular"), or "" when the file has no TFM here. The OT1 TFM of the
// same design ("rm-lmr9") has the same \fontdimen 1 to 7 (measured on the
// embedded files). The italic correction is NOT the same: the two encodings differ
// by up to 1000 sp for the ASCII letters and digits, the only characters tfmItalic
// answers for (tfm_fontdimen_test.go), so it is read from the T1 TFM, the
// encoding the golden was measured on.
func lmTFMName(file string) string {
	stem, style, ok := strings.Cut(file, "-")
	if !ok {
		return ""
	}
	i := len(stem)
	for i > 0 && stem[i-1] >= '0' && stem[i-1] <= '9' {
		i--
	}
	if i == len(stem) {
		return ""
	}
	key := stem[:i] + "-" + style
	tfmStem, ok := lmTFMStem[key]
	if !ok {
		return ""
	}
	return "ec-" + tfmStem + stem[i:]
}

// tfmSized is the TFM of this face scaled to its size, or nil when the face has
// no TFM (a host font, or a file with no TFM of the same design). The size is
// the face's own, rounded to sp as tex.web §1259 does for an `at' size.
func (o *OpenTypeFont) tfmSized() *tfm.Sized {
	if o.tfmDone {
		return o.tfmS
	}
	o.tfmDone = true
	name := lmTFMName(o.fileName)
	if name == "" || !(o.pt > 0) || math.IsInf(o.pt, 0) {
		return nil
	}
	// An error is the answer "no TFM here": the face keeps its OpenType metrics.
	o.tfmS, _ = sizedTFM(name, o.pt)
	return o.tfmS
}

// sizedTFM loads the embedded TFM name and scales it to pt points, rounded to
// sp. It refuses a name with no embedded TFM, and a size Scale cannot take (sp
// 0, or 2048pt and over).
func sizedTFM(name string, pt float64) (*tfm.Sized, error) {
	f, err := loadTFM(name)
	if err != nil {
		return nil, fmt.Errorf("tfm %s: %w", name, err)
	}
	s, err := f.Scale(tfm.Sp(nfssSp(boundFontPt(pt))))
	if err != nil {
		return nil, fmt.Errorf("tfm %s at %gpt: %w", name, pt, err)
	}
	return s, nil
}

// tfmItalic is the TFM italic correction of r in sp, and whether the TFM
// answers. Only ASCII letters and digits: those sit at the same code in OT1 and
// T1, so the answer does not depend on an encoding this engine does not track.
func (o *OpenTypeFont) tfmItalic(r rune) (int, bool) {
	if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9') {
		return 0, false
	}
	s := o.tfmSized()
	if s == nil {
		return 0, false
	}
	_, _, _, ic, ok := s.Char(int(r))
	return int(ic), ok
}
