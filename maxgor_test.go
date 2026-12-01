package sorty

import (
	"bytes"
	"cmp"
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func checkMaxGorSort[T any](t *testing.T, ar []T, compare func(T, T) int,
	sortFn func(any, ...uint64), maxGor []uint64) {
	t.Helper()
	want := slices.Clone(ar)
	slices.SortFunc(want, compare)
	sortFn(ar, maxGor...)
	if !slices.EqualFunc(ar, want, func(a, b T) bool { return compare(a, b) == 0 }) {
		t.Fatalf("%T: result differs from standard sort", ar)
	}
}

func TestSortMaxGor(t *testing.T) {
	saved := MaxGor
	t.Cleanup(func() { MaxGor = saved })
	MaxGor = 3
	for _, option := range [][]uint64{nil, {}, {0}, {1}, {2}, {4}, {math.MaxUint64}} {
		for _, n := range []int{0, 1, MaxLenInsFC + 1, MaxLenIns + 1,
			MaxLenRecFC + 1, MaxLenRec + 1, 2 * (MaxLenRec + 1), 8192} {
			t.Run(fmt.Sprintf("limit=%v/n=%d", option, n), func(t *testing.T) {
				t.Parallel()
				i32, i64 := make([]int32, n), make([]int64, n)
				u32, u64 := make([]uint32, n), make([]uint64, n)
				f32, f64 := make([]float32, n), make([]float64, n)
				str, buf := make([]string, n), make([][]byte, n)
				lenStr, lenBuf := make([]string, n), make([][]int, n)
				for i := range n {
					v := (i*37 + 17) % n
					i32[i], i64[i] = int32(v-n/2), int64(v-n/2)
					u32[i], u64[i] = uint32(v), uint64(v)
					f32[i], f64[i] = float32(v-n/2)/2, float64(v-n/2)/2
					str[i] = fmt.Sprintf("%08d", v)
					buf[i] = []byte(str[i])
					lenStr[i] = strings.Repeat("x", v%64)
					lenBuf[i] = make([]int, v%64)
				}
				checkMaxGorSort(t, i32, cmp.Compare[int32], SortSlice, option)
				checkMaxGorSort(t, i64, cmp.Compare[int64], SortSlice, option)
				checkMaxGorSort(t, u32, cmp.Compare[uint32], SortSlice, option)
				checkMaxGorSort(t, u64, cmp.Compare[uint64], SortSlice, option)
				checkMaxGorSort(t, f32, cmp.Compare[float32], SortSlice, option)
				checkMaxGorSort(t, f64, cmp.Compare[float64], SortSlice, option)
				checkMaxGorSort(t, str, strings.Compare, SortSlice, option)
				checkMaxGorSort(t, buf, bytes.Compare, SortSlice, option)
				checkMaxGorSort(t, lenStr, func(a, b string) int {
					return cmp.Compare(len(a), len(b))
				}, SortLen, option)
				checkMaxGorSort(t, lenBuf, func(a, b []int) int {
					return cmp.Compare(len(a), len(b))
				}, SortLen, option)
				if MaxGor != 3 {
					t.Fatalf("sort changed global MaxGor to %d", MaxGor)
				}
			})
		}
	}
}

func maxGorLesswap(ar []int) Lesswap {
	return func(i, k, r, s int) bool {
		if ar[i] < ar[k] {
			if r != s {
				ar[r], ar[s] = ar[s], ar[r]
			}
			return true
		}
		return false
	}
}

// Yield inside callbacks so concurrent workers overlap even with GOMAXPROCS=1.
func checkMaxGorConcurrency(t *testing.T, option []uint64, parallel bool) {
	t.Helper()
	ar := make([]int, 4096)
	for i := range ar {
		ar[i] = (i*37 + 17) % len(ar)
	}
	var active, peak atomic.Int32
	lsw := maxGorLesswap(ar)
	Sort(len(ar), func(i, k, r, s int) bool {
		n := active.Add(1)
		for prev := peak.Load(); prev < n && !peak.CompareAndSwap(prev, n); prev = peak.Load() {
		}
		runtime.Gosched()
		less := lsw(i, k, r, s)
		active.Add(-1)
		return less
	}, option...)
	if !slices.IsSorted(ar) {
		t.Error("Sort result is not sorted")
	}
	if got := peak.Load(); (got > 1) != parallel {
		t.Errorf("peak concurrent callbacks = %d, want parallel = %v", got, parallel)
	}
}

func TestSortMaxGorConcurrent(t *testing.T) {
	saved := MaxGor
	t.Cleanup(func() { MaxGor = saved })
	for _, global := range []uint64{1, 4} {
		MaxGor = global
		var wg sync.WaitGroup
		for _, limit := range []uint64{0, 1, 2, 4} {
			wg.Go(func() { checkMaxGorConcurrency(t, []uint64{limit}, limit > 1) })
		}
		wg.Go(func() { checkMaxGorConcurrency(t, nil, global > 1) })
		wg.Wait()
		if MaxGor != global {
			t.Fatalf("sort changed global MaxGor to %d, want %d", MaxGor, global)
		}
	}
}

func TestSortMaxGorShort(t *testing.T) {
	for _, limit := range []uint64{0, 1, 2, 4} {
		for n := -3; n < 2; n++ {
			Sort(n, func(_, _, _, _ int) bool {
				t.Fatal("callback invoked for fewer than two elements")
				return false
			}, limit)
		}
		ar := []int{2, 1}
		Sort(len(ar), maxGorLesswap(ar), limit)
		if !slices.Equal(ar, []int{1, 2}) {
			t.Fatalf("limit=%d: got %v", limit, ar)
		}
	}
}

func TestSortMaxGorRejectsMultiple(t *testing.T) {
	for name, fn := range map[string]func(){
		"Sort":      func() { Sort(0, nil, 1, 2) },
		"SortSlice": func() { SortSlice([]int{}, 1, 2) },
		"SortLen":   func() { SortLen([]string{}, 1, 2) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if got := recover(); got != "sorty: expected at most one MaxGor argument" {
					t.Fatalf("panic = %v, want multiple-MaxGor error", got)
				}
			}()
			fn()
		})
	}
}

func TestSortMaxGorNaN(t *testing.T) {
	saved := NaNoption
	t.Cleanup(func() { NaNoption = saved })
	for _, nanOption := range []FloatOption{NaNsmall, NaNlarge} {
		NaNoption = nanOption
		for _, limit := range []uint64{0, 1, 4} {
			ar := make([]float64, 4096)
			for i := range ar {
				ar[i] = float64((i*37+17)%len(ar)) - float64(len(ar))/2
				if i%7 == 0 {
					ar[i] = math.NaN()
				}
			}
			SortSlice(ar, limit)
			if i := IsSortedSlice(ar); i != 0 {
				t.Fatalf("NaNoption=%d, limit=%d: not sorted at %d", nanOption, limit, i)
			}
		}
	}
}

func TestSortMaxGorLiveDefault(t *testing.T) {
	saved := MaxGor
	t.Cleanup(func() { MaxGor = saved })
	option := []uint64{3}
	defaultRun := syncVar{nGor: 2, limit: sortLimit(nil)}
	explicitRun := syncVar{nGor: 2, limit: sortLimit(option)}
	option[0] = 1 // a running sort retains its own copy of the supplied limit
	for _, global := range []uint64{0, 1, 2, 3, 4} {
		MaxGor = global
		if got := gorFull(&defaultRun); got != (global <= 2) {
			t.Errorf("global=%d: default run quota full = %v", global, got)
		}
		if gorFull(&explicitRun) {
			t.Errorf("global=%d: explicit limit changed after the run started", global)
		}
	}
}
