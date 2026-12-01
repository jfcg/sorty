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
	"unsafe"

	"github.com/jfcg/sixb/v3"
)

// MaxGor is the default maximum number of goroutines (including caller) that can
// be concurrently used for sorting per Sort*() call. An optional trailing argument
// to [Sort], [SortSlice] or [SortLen] overrides it for that call. MaxGor can be
// changed live, even during ongoing calls without an override. MaxGor ≤ 1 (or a
// short input) yields single-goroutine sorting: sorty will not create any goroutines
// or channel.
var MaxGor uint64 = 3

// A zero gorLimit follows the live global MaxGor; explicit zero is normalized to
// one so that it still requests single-goroutine sorting.
type gorLimit uint64

func sortLimit(maxGor []uint64) gorLimit {
	if len(maxGor) == 0 {
		return 0
	}
	if len(maxGor) > 1 {
		panic("sorty: expected at most one MaxGor argument")
	}
	return gorLimit(max(maxGor[0], 1))
}

func (limit gorLimit) value() uint64 {
	if limit == 0 {
		return MaxGor
	}
	return uint64(limit)
}

func init() {
	if !(4097 > MaxGor && MaxGor > 0 && MaxLenRec > MaxLenRecFC && MaxLenRecFC >
		2*MaxLenIns && MaxLenIns > MaxLenInsFC && MaxLenInsFC > 2*nsShort) {
		panic("sorty: check your MaxGor/MaxLen* values")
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
	nGor  uint64   // number of sorting goroutines
	done  chan int // end signal
	limit gorLimit
}

// gorFull returns true if goroutine quota is full, inlined
//
//go:norace
func gorFull(sv *syncVar) bool {
	mg := sv.limit.value()
	return sv.nGor >= mg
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
