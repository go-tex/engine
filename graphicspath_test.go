package engine

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestParseGraphicsPath(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []string
	}{
		{"{Images/}", []string{"Images/"}},
		{"{{Images/}{figs/sub/}}", []string{"Images/", "figs/sub/"}},
		{"{ a/ }", []string{"a/"}},
		{"{}", nil},
		{"", nil},
	} {
		if got := parseGraphicsPath(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("parseGraphicsPath(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// \graphicspath{{Images/}} makes \includegraphics{fig} find Images/fig. It was
// "accepted, not modelled": the figure fell back to the 120x90pt placeholder.
// tectonic, 2201.04865 (\graphicspath{{Images/}}, elasticitySoftTissues.pdf):
// the figure is 202.176 x 173.9pt, the float 248.90027pt; with the 120x90
// placeholder the float was 150.06pt, every later float landed on another page
// and the paper had 21 pages against the reference's 22.
func TestGraphicsPathFindsTheFigure(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "Images"), 0o755); err != nil {
		t.Fatal(err)
	}
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="60" height="40">` +
		`<rect width="60" height="40" fill="#88bbdd"/></svg>`
	if err := os.WriteFile(filepath.Join(dir, "Images", "fig.svg"), []byte(svg), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	measure := func(pre, name string) string {
		e := New()
		if err := e.LoadLaTeX(); err != nil {
			t.Fatal(err)
		}
		e.lenient = true
		src := `\documentclass{article}\usepackage{graphicx}` + pre + `\begin{document}` +
			`\setbox0=\hbox{\includegraphics{` + name + `}}` +
			`\typeout{ZZ=\the\wd0,\the\ht0}x\end{document}`
		if _, err := e.Run(src); err != nil {
			t.Fatal(err)
		}
		msg := e.Diagnostics().Messages
		i := strings.Index(msg, "ZZ=")
		if i < 0 {
			t.Fatalf("no measurement in %q", msg)
		}
		return strings.Fields(msg[i:])[0]
	}
	want := measure("", "Images/fig.svg")
	if want == "ZZ=120.0pt,90.0pt" {
		t.Fatalf("the reference measurement is the placeholder: %s", want)
	}
	if got := measure(`\graphicspath{{Images/}}`, "fig.svg"); got != want {
		t.Errorf("with \\graphicspath{{Images/}}, \\includegraphics{fig.svg} measures %s, want %s", got, want)
	}
	if got := measure(`\graphicspath{{Images/}}`, "fig"); got != want {
		t.Errorf("extension-less name under \\graphicspath measures %s, want %s", got, want)
	}
}

// graphics.sty tries the name AS WRITTEN first; an absolute name or a data: URI is
// never looked up in the search directories.
func TestInGraphicsPathOrder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX absolute path and a colon in a file name")
	}
	dir := t.TempDir()
	for _, f := range []string{"sub/fig.svg", "fig.svg", "data:x"} {
		p := filepath.Join(dir, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(dir)
	e := New()
	e.graphicsPaths = []string{"sub/"}
	if got := e.inGraphicsPath("fig.svg"); got != "fig.svg" {
		t.Errorf("a name found as written must win over the path: got %q", got)
	}
	if got := e.inGraphicsPath("nothere.svg"); got != "nothere.svg" {
		t.Errorf("a name found nowhere is returned unchanged: got %q", got)
	}
	e.graphicsPaths = []string{filepath.ToSlash(dir) + "/sub"}
	if got := e.inGraphicsPath("/fig.svg"); got != "/fig.svg" {
		t.Errorf("an absolute name is never searched in the path: got %q", got)
	}
	e.graphicsPaths = []string{filepath.ToSlash(dir) + "/"}
	if got := e.inGraphicsPath("data:x"); got != "data:x" {
		t.Errorf("a data: URI is never searched in the path: got %q", got)
	}
}
