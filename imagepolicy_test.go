// Copyright (c) the go-tex/engine authors.
// SPDX-License-Identifier: BSD-3-Clause

package engine

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// imageTree makes a document directory, which becomes the working directory,
// and an "outside" directory beside it that no search root covers. Each holds a
// PNG, an EPS and a PDF.
func imageTree(t *testing.T) (doc, outside string) {
	t.Helper()
	t.Setenv("TEXINPUTS", "")
	t.Setenv("GOTEX_TEXMF", "")
	t.Setenv("GOTEX_READ_ANY", "")
	base := t.TempDir()
	doc, outside = filepath.Join(base, "doc"), filepath.Join(base, "outside")
	pdf, err := os.ReadFile("testdata/stub.pdf")
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{doc, outside, filepath.Join(doc, "figs")} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeTestPNG(t, filepath.Join(dir, "pic.png"))
		for name, data := range map[string][]byte{
			"box.eps":  []byte("%!PS-Adobe-3.0 EPSF-3.0\n%%BoundingBox: 0 0 400 40\n"),
			"page.pdf": pdf,
		} {
			if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Chdir(doc)
	// PDF figures need a renderer to reach the PDF at all.
	figure := func() image.Image { return image.NewRGBA(image.Rect(0, 0, 4, 3)) }
	oldFig, oldPage, oldCount := RasterizePDF, RasterizePDFPage, PDFPageCount
	t.Cleanup(func() { RasterizePDF, RasterizePDFPage, PDFPageCount = oldFig, oldPage, oldCount })
	PDFPageCount = func([]byte) int { return 1 }
	RasterizePDF = func([]byte, float64) (image.Image, error) { return figure(), nil }
	RasterizePDFPage = func([]byte, int, float64) (image.Image, error) { return figure(), nil }
	return doc, outside
}

func imagePDF(t *testing.T, body string, lenient bool) ([]byte, error) {
	t.Helper()
	var buf bytes.Buffer
	_, err := CompileToPDF([]byte(body), Options{Lenient: lenient}, &buf)
	return buf.Bytes(), err
}

func embedsImage(pdf []byte) bool { return bytes.Contains(pdf, []byte("/Subtype /Image")) }

func TestImageOutsideRootsIsNotRead(t *testing.T) {
	_, outside := imageTree(t)
	abs := filepath.ToSlash(outside)
	for name, body := range map[string]string{
		"absolute":                  `\includegraphics{` + abs + `/pic.png}`,
		"absolute, no extension":    `\includegraphics{` + abs + `/pic}`,
		"dot dot":                   `\includegraphics{../outside/pic.png}`,
		"dot dot, no extension":     `\includegraphics{../outside/pic}`,
		"graphicspath absolute":     `\graphicspath{{` + abs + `/}}\includegraphics{box.eps}\includegraphics{pic.png}`,
		"graphicspath dot dot":      `\graphicspath{{../outside/}}\includegraphics{pic.png}`,
		"through a macro":           `\def\f#1{\includegraphics{#1}}\f{../outside/pic.png}`,
		"includepdf dot dot":        `text \includepdf{../outside/page.pdf}`,
		"includepdf from a root":    `text \includepdf{` + abs + `/page.pdf}`,
		"includegraphics of a PDF":  `\includegraphics{../outside/page.pdf}`,
		"graphicspath, then a root": `\graphicspath{{../outside/}{figs/}}\includegraphics{../outside/pic}`,
	} {
		t.Run(name, func(t *testing.T) {
			// graphicspath absolute also names pic.png, which exists in the
			// document directory: take it away so only the outside one is left.
			if strings.HasPrefix(name, "graphicspath ") {
				if err := os.Rename("pic.png", "kept"); err != nil {
					t.Fatal(err)
				}
				defer os.Rename("kept", "pic.png")
			}
			pdf, _ := imagePDF(t, body, true)
			if len(pdf) == 0 {
				t.Fatal("no PDF")
			}
			if embedsImage(pdf) {
				t.Error("an image outside the search roots is in the PDF")
			}
		})
	}
}

// A refusal is the answer a strict run gets, and it names the path as the
// document wrote it, not a path the extension search found there.
func TestImageOutsideRootsStrictRefusal(t *testing.T) {
	imageTree(t)
	_, err := imagePDF(t, `\includegraphics{../outside/pic}`, false)
	if err == nil || !strings.Contains(err.Error(), "../outside/pic: permission denied") {
		t.Errorf("strict run: %v, want a permission error on the name as written", err)
	}
}

// The placeholder of a lenient run must not differ with what is outside: not
// with the size a file there states, nor with whether it is there at all.
func TestImagePlaceholderDoesNotLookOutside(t *testing.T) {
	_, outside := imageTree(t)
	// Without a renderer a PDF figure's box is read off the file.
	RasterizePDF = nil
	wide := []byte("%PDF-1.4\n1 0 obj << /Type /Page /MediaBox [0 0 400 40] >> endobj\n")
	if err := os.WriteFile(outside+"/wide.pdf", wide, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../outside/box.eps", "../outside/wide.pdf", "../outside/pic"} {
		body := `before\par\includegraphics[width=100pt]{` + name + `}\par after`
		with, err := imagePDF(t, body, true)
		if err != nil {
			t.Fatal(err)
		}
		hidden := outside + ".gone"
		if err := os.Rename(outside, hidden); err != nil {
			t.Fatal(err)
		}
		without, err := imagePDF(t, body, true)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(hidden, outside); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(with, without) {
			t.Errorf("%s: the PDF depends on a file outside the search roots", name)
		}
	}
}

// The extension search does not probe a sibling of a root: root itself is
// allowed, root+".png" lies outside it.
func TestExtensionSearchStaysInsideRoot(t *testing.T) {
	doc, _ := imageTree(t)
	writeTestPNG(t, doc+".png")
	if got, ok := resolveGraphicsPath(doc); !ok || got != doc {
		t.Fatalf("the root itself: (%q,%v)", got, ok)
	}
	if err := os.Mkdir(doc+"/empty", 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(doc + "/empty")
	writeTestPNG(t, doc+"/empty.png")
	if fileExists(doc + "/empty.png") {
		t.Error("a file beside the only root was found")
	}
}

func TestImageInsideRootsIsStillEmbedded(t *testing.T) {
	_, outside := imageTree(t)
	abs := filepath.ToSlash(outside)
	writeTestPNG(t, "figs/both.png")
	writeTestPNG(t, outside+"/both.png")
	cases := []struct{ name, texinputs, readAny, body string }{
		// A directory the document may not read does not hide the same name in a
		// later one that it may.
		{"graphicspath passes over an outside directory", "", "", `\graphicspath{{../outside/}{figs/}}\includegraphics{both.png}`},
		{"relative", "", "", `\includegraphics{pic.png}`},
		{"includegraphics of a PDF", "", "", `\includegraphics{page.pdf}`},
		{"includepdf", "", "", `text \includepdf{page.pdf}`},
		{"includepdf, opt-out", "", "1", `text \includepdf{../outside/page.pdf}`},
		{"graphicspath inside", "", "", `\graphicspath{{figs/}}\includegraphics{pic}`},
		{"dot dot that stays inside", "", "", `\includegraphics{figs/../pic.png}`},
		{"absolute under a declared root", abs, "", `\includegraphics{` + abs + `/pic.png}`},
		{"graphicspath to a declared root", abs, "", `\graphicspath{{` + abs + `/}}\includegraphics{pic}`},
		{"opt-out, absolute", "", "1", `\includegraphics{` + abs + `/pic.png}`},
		{"opt-out, dot dot", "", "1", `\includegraphics{../outside/pic}`},
		{"opt-out, graphicspath", "", "1", `\graphicspath{{../outside/}}\includegraphics{pic}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("TEXINPUTS", c.texinputs)
			t.Setenv("GOTEX_READ_ANY", c.readAny)
			pdf, err := imagePDF(t, c.body, false)
			if err != nil {
				t.Fatal(err)
			}
			if !embedsImage(pdf) {
				t.Error("the image is not in the PDF")
			}
		})
	}
}
