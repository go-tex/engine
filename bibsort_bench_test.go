package engine

import (
	"fmt"
	"testing"
)

func BenchmarkSortEntriesPlain(b *testing.B) {
	for _, n := range []int{50, 500, 5000} {
		src := make([]bibEntry, n)
		for i := range src {
			k := (i * 7919) % n
			src[i] = bibEntry{key: fmt.Sprintf("k%05d", i), fields: map[string]string{
				"author": fmt.Sprintf("Surname%05d, First and {Joint Research Centre} and Other, A.", k),
				"year":   fmt.Sprint(1990 + k%30),
			}}
		}
		work := make([]bibEntry, n)
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				copy(work, src)
				sortEntriesPlain(work)
			}
		})
	}
}
