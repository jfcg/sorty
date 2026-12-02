package sorty

import (
	"bytes"
	"cmp"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// BenchmarkSortMaxGor measures the parallel threshold and larger inputs using
// the same fixed-seed permutation for each limit. Input creation, copying, and
// result validation are excluded from the timing and allocation measurements.
func BenchmarkSortMaxGor(b *testing.B) {
	for _, family := range []struct {
		name      string
		threshold int
	}{
		{"int", 2 * (MaxLenRec + 1)},
		{"float", 2 * (MaxLenRec + 1)},
		{"string", 2 * (MaxLenRecFC + 1)},
		{"bytes", 2 * (MaxLenRecFC + 1)},
		{"len", 2 * (MaxLenRec + 1)},
		{"lesswap", 2 * (MaxLenRecFC + 1)},
	} {
		b.Run(family.name, func(b *testing.B) {
			for _, n := range []int{family.threshold, 8192, 262144} {
				b.Run(fmt.Sprintf("n=%d", n), func(b *testing.B) {
					input := rand.New(rand.NewPCG(1, 2)).Perm(n)
					var reset func()
					var sort func(int)
					var sorted func() bool
					switch family.name {
					case "int", "lesswap":
						ar := make([]int, n)
						reset = func() { copy(ar, input) }
						sorted = func() bool { return slices.IsSorted(ar) }
						if family.name == "int" {
							sort = func(limit int) { SortSliceMG(ar, limit) }
						} else {
							lsw := func(i, k, r, s int) bool {
								if ar[i] < ar[k] {
									if r != s {
										ar[r], ar[s] = ar[s], ar[r]
									}
									return true
								}
								return false
							}
							sort = func(limit int) { SortMG(n, lsw, limit) }
						}
					case "float":
						source, ar := make([]float64, n), make([]float64, n)
						for i, v := range input {
							source[i] = float64(v) / 2
						}
						reset = func() { copy(ar, source) }
						sort = func(limit int) { SortSliceMG(ar, limit) }
						sorted = func() bool { return slices.IsSorted(ar) }
					case "string", "len":
						source, ar := make([]string, n), make([]string, n)
						if family.name == "string" {
							for i, v := range input {
								source[i] = fmt.Sprintf("%08d", v)
							}
							sort = func(limit int) { SortSliceMG(ar, limit) }
							sorted = func() bool { return slices.IsSorted(ar) }
						} else {
							// Shared backing keeps distinct lengths O(n) in memory.
							backing := strings.Repeat("x", n)
							for i, v := range input {
								source[i] = backing[:v]
							}
							sort = func(limit int) { SortLenMG(ar, limit) }
							sorted = func() bool {
								return slices.IsSortedFunc(ar, func(a, b string) int {
									return cmp.Compare(len(a), len(b))
								})
							}
						}
						reset = func() { copy(ar, source) }
					case "bytes":
						source, ar := make([][]byte, n), make([][]byte, n)
						for i, v := range input {
							source[i] = []byte(fmt.Sprintf("%08d", v))
						}
						reset = func() { copy(ar, source) }
						sort = func(limit int) { SortSliceMG(ar, limit) }
						sorted = func() bool { return slices.IsSortedFunc(ar, bytes.Compare) }
					}
					for _, limit := range []int{1, 2, 4} {
						b.Run(fmt.Sprintf("limit=%d", limit), func(b *testing.B) {
							b.StopTimer()
							b.ReportAllocs()
							b.ResetTimer()
							for i := 0; i < b.N; i++ {
								reset()
								b.StartTimer()
								sort(limit)
								b.StopTimer()
							}
							if !sorted() {
								b.Fatal("result is not sorted")
							}
						})
					}
				})
			}
		})
	}
}
