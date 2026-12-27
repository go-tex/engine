package engine

import (
	"regexp"
	"strconv"
	"testing"
)

// \vspace in horizontal mode is \vadjust (ltspace.dtx, \@vspace and \@vspacer):
// the line it is written on goes on, and the space lands under that line.
// tectonic sets "AAA\vspace{10pt} BBB" as one line, the next one 10pt lower.
func TestVspaceInAParagraphDoesNotEndIt(t *testing.T) {
	tspan := regexp.MustCompile(`<tspan x="([0-9.]+)" y="([0-9.]+)"[^>]*>([^<]*)`)
	words := func(body string) (map[string]float64, map[string]float64) {
		pages, err := CompileToSVGPages([]byte(body), Options{})
		if err != nil {
			t.Fatal(err)
		}
		xs, ys := map[string]float64{}, map[string]float64{}
		for _, m := range tspan.FindAllStringSubmatch(pages[0], -1) {
			xs[m[3]], _ = strconv.ParseFloat(m[1], 64)
			ys[m[3]], _ = strconv.ParseFloat(m[2], 64)
		}
		for _, w := range []string{"AAA", "BBB", "CCC"} {
			if _, ok := ys[w]; !ok {
				t.Fatalf("%q: no %s on the page: %v", body, w, ys)
			}
		}
		return xs, ys
	}
	bx, by := words(`AAA BBB\par CCC\par`)
	for _, src := range []string{
		`AAA\vspace{10pt} BBB\par CCC\par`,
		`AAA \vspace{10pt} BBB\par CCC\par`, // \@esphack: still one space
		`AAA \vspace*{10pt} BBB\par CCC\par`,
	} {
		x, y := words(src)
		if y["AAA"] != y["BBB"] {
			t.Errorf("%q: AAA at y=%.2f and BBB at y=%.2f, want one line", src, y["AAA"], y["BBB"])
		}
		if d := x["BBB"] - bx["BBB"]; d < -0.1 || d > 0.1 {
			t.Errorf("%q: BBB is %.2fpt off the position one space gives", src, d)
		}
		added := (y["CCC"] - y["BBB"]) - (by["CCC"] - by["BBB"])
		if added < 9.9 || added > 10.1 {
			t.Errorf("%q: %.2fpt more above the next line, want 10", src, added)
		}
	}
}
