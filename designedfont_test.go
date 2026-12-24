package engine

import (
	"testing"

	texmath "github.com/go-tex/math"
)

// A font without an optical table has one design: asking for another design must
// hand back the same program at the new size, not dereference the missing table.
func TestAtSizeDesignedForWithoutOpticalTable(t *testing.T) {
	o, err := NewOpenTypeFont(texmath.DefaultFont(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if o.optical != nil {
		t.Skip("the default font has an optical table")
	}
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("atSizeDesignedFor panicked on a font without an optical table: %v", r)
		}
	}()
	g := o.atSizeDesignedFor(17, 12)
	if g == nil {
		t.Fatal("no face")
	}
	if got := g.sizePt(); got != 12 {
		t.Errorf("size %v, want 12", got)
	}
	if of, ok := g.(*OpenTypeFont); ok && of.designFor != 0 {
		t.Errorf("designFor %v on a font with a single design", of.designFor)
	}
}
