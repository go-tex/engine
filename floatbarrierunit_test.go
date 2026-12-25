package engine

import (
	"reflect"
	"testing"
)

// A landscape range takes the marks that sit after its first node, up to and including its
// end, moved to its own coordinates; a mark at the head of the document is the first range's.
func TestRebaseBarriersSplitsAtRangeBounds(t *testing.T) {
	bars := []barrierAt{{at: 0}, {at: 2}, {at: 3}, {at: 5}}
	ats := func(bs []barrierAt) (out []int) {
		for _, b := range bs {
			out = append(out, b.at)
		}
		return out
	}
	for _, c := range []struct {
		from, to int
		want     []int
	}{{0, 2, []int{0, 2}}, {2, 5, []int{1, 3}}, {5, 7, nil}} {
		if got := ats(rebaseBarriers(bars, c.from, c.to)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("[%d, %d): marks at %v, want %v", c.from, c.to, got, c.want)
		}
	}
}

// A \FloatBarrier in a footnote sits on the footnote's own list, not the page's: it leaves
// no mark indexing the main list.
func TestBarrierInFootnoteLeavesNoMark(t *testing.T) {
	e := &Engine{buildingFootnote: true}
	e.markBarrier(barrierAt{})
	if len(e.barriers) != 0 {
		t.Errorf("marks = %v", e.barriers)
	}
}

// flushes follows placeins.sty:34: deferred floats always count, bottom floats unless
// [below], and a topOnly barrier (the [section] \suppressfloats[t]) never flushes.
func TestBarrierFlushesFollowsPlaceins(t *testing.T) {
	for _, c := range []struct {
		name           string
		b              barrierAt
		bottom, defers int
		want           bool
	}{
		{"nothing held", barrierAt{}, 0, 0, false},
		{"bottom float", barrierAt{}, 1, 0, true},
		{"deferred float", barrierAt{}, 0, 1, true},
		{"bottom float with [below]", barrierAt{below: true}, 1, 0, false},
		{"deferred float with [below]", barrierAt{below: true}, 0, 1, true},
		{"topOnly with bottom float", barrierAt{topOnly: true}, 1, 0, false},
		{"topOnly with deferred float", barrierAt{topOnly: true}, 0, 1, false},
	} {
		if got := c.b.flushes(c.bottom, c.defers); got != c.want {
			t.Errorf("%s: flushes = %v, want %v", c.name, got, c.want)
		}
	}
}
