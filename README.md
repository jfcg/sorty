## sorty [![go.dev ref](https://pkg.go.dev/static/frontend/badge/badge.svg)](https://pkg.go.dev/github.com/jfcg/sorty/v2#pkg-overview) [![report card](https://goreportcard.com/badge/github.com/jfcg/sorty/v2)](https://goreportcard.com/report/github.com/jfcg/sorty/v2) [![coverage](./.github/cover.svg)](https://github.com/jfcg/sorty/actions/workflows/QA.yml)

sorty is a type-specific, fast, efficient, concurrent / parallel sorting
library. It is an innovative [QuickSort](https://en.wikipedia.org/wiki/Quicksort)
implementation, hence in-place and does not require extra memory. You can call:
```go
import "github.com/jfcg/sorty/v2"

sorty.SortSlice(native_slice) // []int, []float64, []string etc. in ascending order
sorty.SortLen(len_slice)      // []string or [][]T 'by length' in ascending order
sorty.Sort(n, lesswap)        // lesswap() based
```
Use the `MG` variants to choose an `int` goroutine limit for a single sort:
```go
sorty.SortSliceMG(native_slice, 2)
sorty.SortLenMG(len_slice, 1)
sorty.SortMG(n, lesswap, 4)
```
The limit includes the caller and is clamped to the public bounds `GorLow` (1)
and `GorHigh` (1024), without panicking. A limit of 1 or less disables concurrency.
Each call retains its own limit, so concurrent sorts can use different settings.
The limit counts active sorting goroutines, including partition workers and the
caller while it sorts. Once the caller finishes its own work, its slot can be
reused while it waits for the remaining workers; that waiting caller can be one
additional goroutine.

Set the default for subsequent `Sort`, `SortSlice`, and `SortLen` calls with:
```go
sorty.SetMaxGor(4) // default is 3; uses the same bounds as the MG variants
```
`SetMaxGor` is safe to call concurrently with sorting. Each default sort snapshots
the setting when it starts; changing it does not affect an ongoing sort. The
original sort functions retain their non-variadic signatures, including when
assigned to function variables.

The exported `MaxGor` variable has been removed. Replace assignments such as
`sorty.MaxGor = 4` with `sorty.SetMaxGor(4)`. Code that still refers to the old
variable will fail to compile until it is migrated.

If you have a pair of `Less()` and `Swap()`, then you can trivially write your
[`lesswap()`](https://pkg.go.dev/github.com/jfcg/sorty/v2#Sort) and sort your generic
collections using multiple CPU cores quickly.

sorty natively [sorts](https://pkg.go.dev/github.com/jfcg/sorty/v2#SortSlice) any type equivalent to
```go
[]int, []int32, []int64, []uint, []uint32, []uint64,
[]uintptr, []float32, []float64, []string, [][]byte,
[]unsafe.Pointer, []*T // for any type T
```
sorty also natively sorts any type equivalent to `[]string` or `[][]T` (for any type `T`)
[by length](https://pkg.go.dev/github.com/jfcg/sorty/v2#SortLen).

sorty is stable (as in version), well-tested and pretty careful with resources & performance:
- `lesswap()` operates [**faster**](https://github.com/lynxkite/lynxkite/pull/141#issuecomment-779673635)
than [`sort.Interface`](https://pkg.go.dev/sort#Interface) on generic collections.
- For each `Sort*()` call, sorty uses the supplied goroutine limit or the default
set by [`SetMaxGor`](https://pkg.go.dev/github.com/jfcg/sorty/v2#SetMaxGor)
(3 initially, including caller) and up to one channel.
- Goroutines and channel are created/used **only when necessary**.
- A goroutine limit of 1 (or a short input) yields single-goroutine sorting: no goroutines or channel will be created.
- [`MaxLen*`](https://pkg.go.dev/github.com/jfcg/sorty/v2#pkg-constants) parameters are
tuned to get the best performance, see below.
- sorty can handle [NaNs](https://en.wikipedia.org/wiki/NaN) with [`NaNoption`](https://pkg.go.dev/github.com/jfcg/sorty/v2#pkg-variables).
- sorty API adheres to [semantic](https://semver.org) versioning.

sorty does not yet recognize partially sorted (sub-)slices to sort them faster (like pdqsort).

### Benchmarks
See `Green tick > QA / Tests > Details`. Testing and benchmarks are done with random inputs
via [jfcg/rng](https://github.com/jfcg/rng) library.

### Testing & Parameter Tuning
Run tests with:
```
go test -timeout 1h -v
```
You can tune `MaxLen*` for your platform/CPU with:
```
go test -timeout 3h -tags tuneparam
```
Now you can update `MaxLen*` in `maxc.go` and run tests again to see the improvements.
The parameters are already set to give good performance over different CPUs.
Also see `Green tick > QA / Tuning > Details`.

### Support
See [Contributing](./.github/CONTRIBUTING.md), [Security](./.github/SECURITY.md) and [Support](./.github/SUPPORT.md) guides. Also if you use sorty and like it, please support via [Github Sponsors](https://github.com/sponsors/jfcg) or:
- BTC:`bc1qr8m7n0w3xes6ckmau02s47a23e84umujej822e`
- ETH:`0x3a844321042D8f7c5BB2f7AB17e20273CA6277f6`
