package engine

import "testing"

// With no barrier in the list stripBarriers hands the SAME list and regions back: a copy
// would cost an allocation per page-building call on every document without \FloatBarrier.
func TestStripBarriersWithoutBarrierReturnsTheInputs(t *testing.T) {
	list := []node{&floatNode{}, &floatNode{}}
	regs := []colRegion{{at: 1}}
	gl, gr := stripBarriers(list, regs)
	if len(gl) != 2 || &gl[0] != &list[0] {
		t.Error("the list was copied although it holds no barrier")
	}
	if len(gr) != 1 || &gr[0] != &regs[0] {
		t.Error("the regions were copied although the list holds no barrier")
	}
}

// And with one, it is removed and a region that sat after it moves back by one.
func TestStripBarriersRemovesTheBarrierAndMovesRegions(t *testing.T) {
	a, b := &floatNode{}, &floatNode{}
	list := []node{a, floatBarrierNode{}, b}
	gl, gr := stripBarriers(list, []colRegion{{at: 2}, {at: 0}})
	if len(gl) != 2 || gl[0] != node(a) || gl[1] != node(b) {
		t.Fatalf("stripped list = %v", gl)
	}
	if gr[0].at != 1 || gr[1].at != 0 {
		t.Errorf("regions at %d, %d; want 1, 0", gr[0].at, gr[1].at)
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
