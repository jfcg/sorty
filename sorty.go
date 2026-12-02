/*	Copyright (c) 2019, Serhat Şevki Dinçer.
	This Source Code Form is subject to the terms of the Mozilla Public
	License, v. 2.0. If a copy of the MPL was not distributed with this
	file, You can obtain one at http://mozilla.org/MPL/2.0/.
*/

// Package sorty is a type-specific, fast, efficient, concurrent / parallel sorting
// library. It is an innovative [QuickSort] implementation, hence in-place and does not
// require extra memory. You can call:
//
//	import "github.com/jfcg/sorty/v2"
//
//	sorty.SortSlice(native_slice) // []int, []float64, []string, []*T etc. in ascending order
//	sorty.SortLen(len_slice)      // []string or [][]T 'by length' in ascending order
//	sorty.Sort(n, lesswap)        // lesswap() based
//
// [QuickSort]: https://en.wikipedia.org/wiki/Quicksort
package sorty

import (
	"reflect"
	"sync/atomic"
	"unsafe"

	"github.com/jfcg/sixb/v3"
)

const (
	// GorLow is the minimum active sorting goroutine limit, including the caller.
	GorLow = 1
	// GorHigh is the maximum active sorting goroutine limit, including the caller.
	GorHigh = 1024
)

var _maxGor uint32 = 3

func clampMaxGor(maxGor int) uint32 {
	return uint32(min(max(maxGor, GorLow), GorHigh))
}

// SetMaxGor sets the default active sorting goroutine limit for [Sort],
// [SortSlice] and [SortLen]. The initial default is 3. Values are clamped to the
// range from [GorLow] to [GorHigh]. A limit of 1 (or a short input) sorts without
// creating any goroutines or channel.
//
// The limit includes partition workers and the caller while it is sorting.
// Once the caller finishes sorting, its slot can be reused while it waits for
// the remaining workers, so there may be one additional waiting goroutine.
//
// SetMaxGor is safe to call concurrently with sorting. Each sorting call keeps
// the default in effect when it starts; changes apply to subsequent calls.
// Use [SortMG], [SortSliceMG] or [SortLenMG] to set a limit for an individual call.
func SetMaxGor(maxGor int) {
	atomic.StoreUint32(&_maxGor, clampMaxGor(maxGor))
}

func init() {
	if !(MaxLenRec > MaxLenRecFC && MaxLenRecFC >
		2*MaxLenIns && MaxLenIns > MaxLenInsFC && MaxLenInsFC > 2*nsShort) {
		panic("sorty: check your MaxLen* values")
	}
}

type FloatOption int32

const (
	NaNsmall FloatOption = iota - 1
	NaNignore
	NaNlarge
)

// NaNoption determines how sorty handles [NaNs] in [SortSlice]() and [IsSortedSlice]().
// NaNs can be treated as smaller than, ignored or larger than other float values.
// By default NaNs will end up at the end of your ascending-sorted slice. If your slice
// contains NaNs and you choose to ignore them, the result is undefined behavior, and
// almost always not sorted properly. sorty is only tested with small/large options.
//
// [NaNs]: https://en.wikipedia.org/wiki/NaN
var NaNoption = NaNlarge

// Search returns lowest integer k in [0,n) where fn(k) is true, assuming:
//
//	fn(k) implies fn(k+1)
//
// If there is no such k, it returns n. It can be used to locate an element
// in a sorted collection.
//
//go:nosplit
func Search(n int, fn func(int) bool) int {
	l, h := 0, n

	for l < h {
		m := sixb.Mean(l, h)

		if fn(m) {
			h = m
		} else {
			l = m + 1
		}
	}
	return l
}

// synchronization variables for [g]long*()
type syncVar struct {
	nGor   uint32   // number of active sorting goroutines, including the caller
	maxGor uint32   // maximum number of active sorting goroutines per call
	done   chan int // partition result or final completion signal
}

// reserveGor atomically reserves a worker slot within this call's limit.
func reserveGor(sv *syncVar) bool {
	for n := atomic.LoadUint32(&sv.nGor); n < sv.maxGor; n = atomic.LoadUint32(&sv.nGor) {
		if atomic.CompareAndSwapUint32(&sv.nGor, n, n+1) {
			return true
		}
	}
	return false
}

// waitGor releases the caller's slot once it stops sorting. The last active
// sorting goroutine brings the count to zero; if it is a worker, it signals done.
func waitGor(sv *syncVar) {
	if atomic.AddUint32(&sv.nGor, ^uint32(0)) != 0 {
		<-sv.done
	}
}

const (
	// #samples in pivot selection for
	nsShort = 4 // short range
	nsLong  = 6 // long range
	nsConc  = 8 // dual range
)

// Given n ≥ 2 and slice length ≥ 2n, select n equidistant samples
// from slice that minimizes max distance to non-selected members, inlined
func minMaxSample(slen, n uint) (first, step, last uint) {
	step = slen / n // ≥ 2
	n--
	span := n * step
	tail := slen - span // 1 + #members in both tails
	if tail > n && tail>>1 > (step+1)>>1 {
		step++
		span += n
		tail -= n
	}
	first = tail >> 1 // larger tail
	last = first + span
	return
}

var firstFour = [8]uint32{0, 0, ^uint32(0), 0, 0, 1, 1, 0}
var stepFour = [8]uint32{0, 0, 1, 1, 0, 0, 0, 1}

// optimized version of minMaxSample for n=4, inlined
func minMaxFour(slen uint32) (first, step uint32) {
	mod := slen & 7
	first = slen>>3 + firstFour[mod]
	step = slen>>2 + stepFour[mod]
	return
}

const sliceBias reflect.Kind = 100

// extracts slice and element kind from ar
//
//go:nosplit
func extractSK(ar any) (ptr unsafe.Pointer, len int, kind reflect.Kind) {
	tipe := reflect.TypeOf(ar)
	if tipe.Kind() != reflect.Slice {
		return
	}
	tipe = tipe.Elem()
	kind = tipe.Kind()

	switch kind {
	// map int/uint/pointer types to hardware type
	case reflect.Uintptr, reflect.Pointer, reflect.UnsafePointer:
		kind = reflect.Uint32 + reflect.Kind(unsafe.Sizeof(uintptr(0))>>3)
	case reflect.Uint:
		kind = reflect.Uint32 + reflect.Kind(unsafe.Sizeof(uint(0))>>3)
	case reflect.Int:
		kind = reflect.Int32 + reflect.Kind(unsafe.Sizeof(int(0))>>3)
	// map []T to sliceBias + Kind(T)
	case reflect.Slice:
		kind = sliceBias + tipe.Elem().Kind()
	// other recognized types
	case reflect.Int32, reflect.Int64, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64, reflect.String:
	default:
		kind = reflect.Invalid
		return
	}

	v := reflect.ValueOf(ar)
	ptr, len = unsafe.Pointer(v.Pointer()), v.Len()
	return
}

func toSlc[T any](ptr unsafe.Pointer, len int) []T {
	return unsafe.Slice((*T)(ptr), len)
}

func toStr[T any](ptr *T, len int) string {
	p := (unsafe.Pointer)(ptr)
	return unsafe.String((*byte)(p), len)
}
