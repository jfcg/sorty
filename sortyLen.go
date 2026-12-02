/*	Copyright (c) 2021, Serhat Şevki Dinçer.
	This Source Code Form is subject to the terms of the Mozilla Public
	License, v. 2.0. If a copy of the MPL was not distributed with this
	file, You can obtain one at http://mozilla.org/MPL/2.0/.
*/

package sorty

import (
	"reflect"
	"sync/atomic"
)

// IsSortedLen returns 0 if ar is sorted 'by length' in ascending order, otherwise
// it returns i > 0 with len(ar[i]) < len(ar[i-1]). ar's (underlying) type can be
//
//	[]string, [][]T // for any type T
//
// otherwise it panics.
//
//go:nosplit
func IsSortedLen(ar any) int {
	ptr, len, kind := extractSK(ar)
	switch {
	case kind == reflect.String:
		return isSortedHL(toSlc[string](ptr, len))
	case kind >= sliceBias:
		return isSortedHL(toSlc[[]struct{}](ptr, len))
	}
	panic("sorty: IsSortedLen: invalid input type")
}

// SortLen concurrently sorts ar 'by length' in ascending order. ar's (underlying)
// type can be
//
//	[]string, [][]T // for any type T
//
// otherwise it panics.
//
// The goroutine limit is the default set by [SetMaxGor] when the call starts.
//
//go:nosplit
func SortLen(ar any) {
	SortLenMG(ar, int(atomic.LoadUint32(&_maxGor)))
}

// SortLenMG sorts ar like [SortLen], using maxGor as this call's active sorting
// goroutine limit, including the caller while it sorts. Values are clamped to
// the range from [GorLow] to [GorHigh]. A limit of 1 disables concurrency. The
// default set by [SetMaxGor] does not affect this call.
//
//go:nosplit
func SortLenMG(ar any, maxGor int) {
	limit := clampMaxGor(maxGor)
	ptr, len, kind := extractSK(ar)
	switch {
	case kind == reflect.String:
		sortHLMG(toSlc[string](ptr, len), limit)
	case kind >= sliceBias:
		sortHLMG(toSlc[[]struct{}](ptr, len), limit)
	default:
		panic("sorty: SortLen: invalid input type")
	}
}
