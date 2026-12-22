package engine

import (
	"reflect"
	"strings"
	"testing"
)

// goldenLines splits a golden file into its lines whatever the line ends are. A
// Windows checkout converts a golden to CRLF unless .gitattributes pins it, and a
// last column then reads "0.00000\r" and does not parse (windows-latest, run
// 51147380895). The trailing newline does not make an empty last line.
func goldenLines(data []byte) []string {
	lines := strings.Split(strings.TrimSuffix(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n"), "\n")
	return lines
}

func TestGoldenLinesIgnoreLineEnds(t *testing.T) {
	want := []string{"it-textit-f\t0.00000", "b\t1.5"}
	for _, in := range []string{
		"it-textit-f\t0.00000\nb\t1.5\n",
		"it-textit-f\t0.00000\r\nb\t1.5\r\n",
		"it-textit-f\t0.00000\r\nb\t1.5",
	} {
		if got := goldenLines([]byte(in)); !reflect.DeepEqual(got, want) {
			t.Errorf("goldenLines(%q) = %q, want %q", in, got, want)
		}
	}
}

// The italic-correction golden read through a CRLF checkout must still parse.
func TestItalcorrGoldenParsesWithCRLF(t *testing.T) {
	want, err := parseItalcorrGolden([]byte("a\t0.00000\r\nb\t1.50000\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if want["a"] != 0 || want["b"] != 1.5 {
		t.Errorf("parsed %v", want)
	}
}
