package engine

import "testing"

// TestBackSlabListsAreIsolated pins the invariant back's shared chunk relies on:
// each pushed-back list holds exactly one token with capacity one, so growing
// one copies it instead of overwriting the token back handed out next, and a
// chunk running out starts a new one without disturbing the lists already out.
func TestBackSlabListsAreIsolated(t *testing.T) {
	e := New()
	n := backSlabSize + 3 // crosses a chunk boundary
	for i := 0; i < n; i++ {
		e.back(chTok(rune('a'+i%26), catLetter))
	}
	if len(e.lists) < n {
		t.Fatalf("lists = %d, want at least %d", len(e.lists), n)
	}
	out := e.lists[len(e.lists)-n:]
	for i, l := range out {
		if len(l) != 1 || cap(l) != 1 {
			t.Fatalf("list %d: len %d cap %d, want 1 and 1", i, len(l), cap(l))
		}
	}
	grown := append(out[0], chTok('!', catOther))
	if grown[0].ch != 'a' || out[1][0].ch != 'b' {
		t.Fatalf("append to list 0 reached list 1: %q %q", grown[0].ch, out[1][0].ch)
	}
	for i, l := range out {
		if want := rune('a' + i%26); l[0].ch != want {
			t.Fatalf("list %d holds %q, want %q", i, l[0].ch, want)
		}
	}
}
