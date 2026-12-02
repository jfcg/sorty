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
	"testing/synctest"
	"unsafe"
)

// These assignments also protect callers that pass sort functions as values.
var (
	_ func(int, Lesswap)      = Sort
	_ func(any)               = SortSlice
	_ func(any)               = SortLen
	_ func(int, Lesswap, int) = SortMG
	_ func(any, int)          = SortSliceMG
	_ func(any, int)          = SortLenMG
)

func restoreMaxGor(t *testing.T) {
	t.Helper()
	saved := atomic.LoadUint32(&_maxGor)
	t.Cleanup(func() { SetMaxGor(int(saved)) })
}

func TestSetMaxGorLimits(t *testing.T) {
	restoreMaxGor(t)
	if GorLow != 1 || GorHigh != 1024 {
		t.Fatalf("goroutine limits = [%d, %d], want [1, 1024]", GorLow, GorHigh)
	}
	cases := []struct{ input, want int }{
		{math.MinInt, 1}, {-1, 1}, {0, 1}, {1, 1}, {2, 2}, {3, 3},
		{1023, 1023}, {1024, 1024}, {1025, 1024}, {math.MaxInt, 1024},
	}
	// On 64-bit systems, converting this before clamping would turn it into 1.
	wraparound := uint64(math.MaxUint32) + 2
	if wraparound <= uint64(math.MaxInt) {
		cases = append(cases, struct{ input, want int }{int(wraparound), 1024})
	}
	for _, tc := range cases {
		SetMaxGor(tc.input)
		if got := atomic.LoadUint32(&_maxGor); got != uint32(tc.want) {
			t.Errorf("SetMaxGor(%d): default = %d, want %d", tc.input, got, tc.want)
		}
	}
}

func checkMaxGorSort[T any](t *testing.T, ar []T, compare func(T, T) int,
	sortFn func(any, int), maxGor int) {
	t.Helper()
	want := slices.Clone(ar)
	slices.SortFunc(want, compare)
	sortFn(ar, maxGor)
	if !slices.EqualFunc(ar, want, func(a, b T) bool { return compare(a, b) == 0 }) {
		t.Fatalf("%T: result differs from standard sort", ar)
	}
}

func TestSortMaxGor(t *testing.T) {
	restoreMaxGor(t)
	SetMaxGor(3)
	for _, limit := range []int{math.MinInt, -1, 0, 1, 2, 4, GorHigh, math.MaxInt} {
		for _, n := range []int{0, 1, MaxLenInsFC + 1, MaxLenIns + 1,
			MaxLenRecFC + 1, MaxLenRec + 1, 2 * (MaxLenRec + 1), 8192} {
			t.Run(fmt.Sprintf("limit=%d/n=%d", limit, n), func(t *testing.T) {
				t.Parallel()
				ints, uints, ptrs := make([]int, n), make([]uint, n), make([]uintptr, n)
				i32, i64 := make([]int32, n), make([]int64, n)
				u32, u64 := make([]uint32, n), make([]uint64, n)
				f32, f64 := make([]float32, n), make([]float64, n)
				str, buf := make([]string, n), make([][]byte, n)
				lenStr, lenBuf := make([]string, n), make([][]int, n)
				for i := range n {
					v := (i*37 + 17) % n
					ints[i], uints[i], ptrs[i] = v-n/2, uint(v), uintptr(v)
					i32[i], i64[i] = int32(v-n/2), int64(v-n/2)
					u32[i], u64[i] = uint32(v), uint64(v)
					f32[i], f64[i] = float32(v-n/2)/2, float64(v-n/2)/2
					str[i] = fmt.Sprintf("%08d", v)
					buf[i] = []byte(str[i])
					lenStr[i] = strings.Repeat("x", v%64)
					lenBuf[i] = make([]int, v%64)
				}
				checkMaxGorSort(t, ints, cmp.Compare[int], SortSliceMG, limit)
				checkMaxGorSort(t, uints, cmp.Compare[uint], SortSliceMG, limit)
				checkMaxGorSort(t, ptrs, cmp.Compare[uintptr], SortSliceMG, limit)
				checkMaxGorSort(t, i32, cmp.Compare[int32], SortSliceMG, limit)
				checkMaxGorSort(t, i64, cmp.Compare[int64], SortSliceMG, limit)
				checkMaxGorSort(t, u32, cmp.Compare[uint32], SortSliceMG, limit)
				checkMaxGorSort(t, u64, cmp.Compare[uint64], SortSliceMG, limit)
				checkMaxGorSort(t, f32, cmp.Compare[float32], SortSliceMG, limit)
				checkMaxGorSort(t, f64, cmp.Compare[float64], SortSliceMG, limit)
				checkMaxGorSort(t, str, strings.Compare, SortSliceMG, limit)
				checkMaxGorSort(t, buf, bytes.Compare, SortSliceMG, limit)
				checkMaxGorSort(t, lenStr, func(a, b string) int {
					return cmp.Compare(len(a), len(b))
				}, SortLenMG, limit)
				checkMaxGorSort(t, lenBuf, func(a, b []int) int {
					return cmp.Compare(len(a), len(b))
				}, SortLenMG, limit)
				if got := atomic.LoadUint32(&_maxGor); got != 3 {
					t.Fatalf("sort changed global limit to %d", got)
				}
			})
		}
	}
}

func TestSortMaxGorPointerAndNamedSlices(t *testing.T) {
	type number int
	type numbers []number
	for _, limit := range []int{math.MinInt, 2, math.MaxInt} {
		ar := numbers{3, 1, 2}
		SortSliceMG(ar, limit)
		if !slices.Equal(ar, numbers{1, 2, 3}) {
			t.Errorf("limit=%d: named slice = %v", limit, ar)
		}
		backing := make([]int, 4096)
		ptrs, unsafePtrs := make([]*int, len(backing)), make([]unsafe.Pointer, len(backing))
		for i := range ptrs {
			ptrs[i] = &backing[(i*37+17)%len(backing)]
			unsafePtrs[i] = unsafe.Pointer(ptrs[i])
		}
		checkMaxGorSort(t, ptrs, func(a, b *int) int {
			return cmp.Compare(uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(b)))
		}, SortSliceMG, limit)
		checkMaxGorSort(t, unsafePtrs, func(a, b unsafe.Pointer) int {
			return cmp.Compare(uintptr(a), uintptr(b))
		}, SortSliceMG, limit)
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
func measureMaxGorConcurrency(t *testing.T, sortFn func(int, Lesswap), onFirst func()) int32 {
	t.Helper()
	ar := make([]int, 8192)
	for i := range ar {
		ar[i] = (i*37 + 17) % len(ar)
	}
	var active, peak atomic.Int32
	var first sync.Once
	lsw := maxGorLesswap(ar)
	sortFn(len(ar), func(i, k, r, s int) bool {
		if onFirst != nil {
			first.Do(onFirst)
		}
		n := active.Add(1)
		for prev := peak.Load(); prev < n && !peak.CompareAndSwap(prev, n); prev = peak.Load() {
		}
		runtime.Gosched()
		less := lsw(i, k, r, s)
		active.Add(-1)
		return less
	})
	if !slices.IsSorted(ar) {
		t.Error("Sort result is not sorted")
	}
	return peak.Load()
}

func TestSortMaxGorConcurrent(t *testing.T) {
	restoreMaxGor(t)
	limits := []int{math.MinInt, -1, 0, 1, 2, 4, math.MaxInt}
	wraparound := uint64(math.MaxUint32) + 2
	if wraparound <= uint64(math.MaxInt) {
		limits = append(limits, int(wraparound))
	}
	for _, global := range []int{1, 4} {
		SetMaxGor(global)
		var wg sync.WaitGroup
		for _, limit := range limits {
			wg.Go(func() {
				got := measureMaxGorConcurrency(t, func(n int, lsw Lesswap) { SortMG(n, lsw, limit) }, nil)
				if (got > 1) != (limit > 1) {
					t.Errorf("global=%d, explicit=%d: peak callbacks = %d", global, limit, got)
				}
			})
		}
		wg.Go(func() {
			if got := measureMaxGorConcurrency(t, Sort, nil); (got > 1) != (global > 1) {
				t.Errorf("global=%d: default peak callbacks = %d", global, got)
			}
		})
		wg.Wait()
	}
}

func TestSortMaxGorQuota(t *testing.T) {
	restoreMaxGor(t)
	for _, procs := range []int{1, 4} {
		t.Run(fmt.Sprintf("GOMAXPROCS=%d", procs), func(t *testing.T) {
			previous := runtime.GOMAXPROCS(procs)
			t.Cleanup(func() { runtime.GOMAXPROCS(previous) })
			for _, limit := range []int{1, 2, 3, 4, 8} {
				SetMaxGor(limit)
				for name, sortFn := range map[string]func(int, Lesswap){
					"default":  Sort,
					"explicit": func(n int, lsw Lesswap) { SortMG(n, lsw, limit) },
				} {
					if got := measureMaxGorConcurrency(t, sortFn, nil); got > int32(limit) {
						t.Errorf("%s limit=%d: peak callbacks = %d", name, limit, got)
					}
				}
			}
		})
	}
}

func maxGorLongWorker[T any](n int, value func(int) T, compare func(T, T) int,
	sortFn func([]T, *syncVar)) func(*syncVar) bool {
	return func(sv *syncVar) bool {
		ar := make([]T, n)
		for i := range ar {
			ar[i] = value(n - i)
		}
		sortFn(ar, sv)
		return slices.IsSortedFunc(ar, compare)
	}
}

func TestSortMaxGorWaitingCaller(t *testing.T) {
	intValue := func(v int) int { return v }
	stringValue := func(v int) string { return fmt.Sprintf("%08d", v) }
	workers := []struct {
		name string
		run  func(*syncVar) bool
	}{
		{"integer", maxGorLongWorker(MaxLenRec+1, intValue, cmp.Compare[int], gLongI[[]int, int])},
		{"float", maxGorLongWorker(MaxLenRec+1, func(v int) float64 { return float64(v) },
			cmp.Compare[float64], gLongF[[]float64, float64])},
		{"string", maxGorLongWorker(MaxLenRecFC+1, stringValue, strings.Compare, gLongS)},
		{"bytes", maxGorLongWorker(MaxLenRecFC+1, func(v int) []byte { return []byte(stringValue(v)) },
			bytes.Compare, gLongB)},
		{"length", maxGorLongWorker(MaxLenRec+1, func(v int) string { return strings.Repeat("x", v) },
			func(a, b string) int { return cmp.Compare(len(a), len(b)) }, gLongHL[[]string, string])},
		{"lesswap", maxGorLongWorker(MaxLenRecFC+1, intValue, cmp.Compare[int], func(ar []int, sv *syncVar) {
			gLong(maxGorLesswap(ar), 0, len(ar)-1, sv)
		})},
	}
	for _, worker := range workers {
		for _, callerFirst := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/callerFirst=%t", worker.name, callerFirst), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					sv := syncVar{nGor: 2, maxGor: 2, done: make(chan int)}
					returned := make(chan struct{})
					run := func() {
						if !worker.run(&sv) {
							t.Error("worker did not finish sorting")
						}
					}
					wait := func() {
						waitGor(&sv)
						close(returned)
					}
					checkWaiting := func() {
						t.Helper()
						synctest.Wait()
						select {
						case <-returned:
							t.Error("sort returned before its worker")
						default:
						}
						if got := atomic.LoadUint32(&sv.nGor); got != 1 {
							t.Errorf("active sorting goroutines = %d, want 1", got)
						}
					}
					if callerFirst {
						go wait()
						checkWaiting()
						if reserveGor(&sv) {
							start, finished := make(chan struct{}), make(chan struct{})
							go func() {
								<-start
								run()
								close(finished)
							}()
							run() // finish the original worker while its replacement is held
							checkWaiting()
							close(start)
							<-finished
						} else {
							t.Error("finished caller's slot was unavailable to another worker")
							run()
						}
					} else {
						run()
						wait()
					}
					<-returned
					if got := atomic.LoadUint32(&sv.nGor); got != 0 {
						t.Errorf("active sorting goroutines after completion = %d, want 0", got)
					}
				})
			})
		}
	}
}

func TestSortMaxGorSnapshot(t *testing.T) {
	restoreMaxGor(t)
	for name, sortFn := range map[string]func(int, Lesswap){
		"default":  Sort,
		"explicit": func(n int, lsw Lesswap) { SortMG(n, lsw, 4) },
	} {
		t.Run(name, func(t *testing.T) {
			SetMaxGor(4)
			// The first comparison happens after the call has taken its limit.
			// Lowering the default must not disable later workers in this run.
			if got := measureMaxGorConcurrency(t, sortFn, func() { SetMaxGor(1) }); got <= 2 {
				t.Errorf("peak callbacks = %d: running sort lost its original limit of 4", got)
			}
			if got := measureMaxGorConcurrency(t, Sort, nil); got != 1 {
				t.Errorf("next default call has peak callbacks = %d, want 1", got)
			}
		})
	}
}

func TestSortMaxGorConcurrentSetter(t *testing.T) {
	restoreMaxGor(t)
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		limits := []int{math.MinInt, 1, 2, 4, math.MaxInt}
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
				SetMaxGor(limits[i%len(limits)])
				runtime.Gosched()
			}
		}
	}()
	var wg sync.WaitGroup
	for worker := range 6 {
		wg.Go(func() {
			for iteration := range 12 {
				n := 2048
				ints, floats := make([]int, n), make([]float64, n)
				str, buf, byLen := make([]string, n), make([][]byte, n), make([][]int, n)
				for i := range n {
					v := (i*37 + worker + iteration) % n
					ints[i], floats[i] = v, float64(v)
					str[i] = fmt.Sprintf("%04d", v)
					buf[i], byLen[i] = []byte(str[i]), make([]int, v%32)
				}
				for _, ar := range []any{ints, floats, str, buf} {
					if iteration%2 == 0 {
						SortSlice(ar)
					} else {
						SortSliceMG(ar, worker+1)
					}
					if i := IsSortedSlice(ar); i != 0 {
						t.Errorf("%T: not sorted at %d", ar, i)
					}
				}
				if iteration%2 == 0 {
					SortLen(byLen)
				} else {
					SortLenMG(byLen, worker+1)
				}
				if i := IsSortedLen(byLen); i != 0 {
					t.Errorf("length sort: not sorted at %d", i)
				}
				slices.Reverse(ints)
				if iteration%2 == 0 {
					Sort(n, maxGorLesswap(ints))
				} else {
					SortMG(n, maxGorLesswap(ints), worker+1)
				}
				if !slices.IsSorted(ints) {
					t.Error("callback sort is not sorted")
				}
			}
		})
	}
	wg.Wait()
	close(stop)
	<-stopped
}

func TestSortMaxGorShort(t *testing.T) {
	for _, limit := range []int{math.MinInt, 0, 1, 2, math.MaxInt} {
		for n := -3; n < 2; n++ {
			SortMG(n, func(_, _, _, _ int) bool {
				t.Fatal("callback invoked for fewer than two elements")
				return false
			}, limit)
		}
		ar := []int{2, 1}
		SortMG(len(ar), maxGorLesswap(ar), limit)
		if !slices.Equal(ar, []int{1, 2}) {
			t.Fatalf("limit=%d: got %v", limit, ar)
		}
	}
}

func TestSortMaxGorInvalidType(t *testing.T) {
	for name, fn := range map[string]func(any){
		"SortSlice":   SortSlice,
		"SortSliceMG": func(ar any) { SortSliceMG(ar, math.MinInt) },
		"SortLen":     SortLen,
		"SortLenMG":   func(ar any) { SortLenMG(ar, math.MaxInt) },
	} {
		for _, ar := range []any{nil, 1, []bool{}, []int8{}, map[string]int{}} {
			t.Run(fmt.Sprintf("%s/%T", name, ar), func(t *testing.T) {
				defer func() {
					if recover() == nil {
						t.Error("invalid input type did not panic")
					}
				}()
				fn(ar)
			})
		}
	}
}

func TestSortMaxGorNaN(t *testing.T) {
	saved := NaNoption
	t.Cleanup(func() { NaNoption = saved })
	for _, nanOption := range []FloatOption{NaNsmall, NaNlarge} {
		NaNoption = nanOption
		for _, limit := range []int{math.MinInt, 1, 4, math.MaxInt} {
			for _, allNaN := range []bool{false, true} {
				f32, f64 := make([]float32, 4096), make([]float64, 4096)
				for i := range f64 {
					v := float64((i*37+17)%len(f64)) - float64(len(f64))/2
					if allNaN || i%7 == 0 {
						v = math.NaN()
					}
					f32[i], f64[i] = float32(v), v
				}
				for _, ar := range []any{f32, f64} {
					SortSliceMG(ar, limit)
					if i := IsSortedSlice(ar); i != 0 {
						t.Fatalf("%T: NaNoption=%d, limit=%d: not sorted at %d", ar, nanOption, limit, i)
					}
				}
			}
		}
	}
}
