// Run with the experimental Go toolchain only.
package main

import (
	"encoding/json"
	"os"
	"reflect"
	"runtime"
	"runtime/debug"
)

const count = 256

var live [count][]byte
var small [count]*byte
var static [64]byte

type result struct {
	Requested  int     `json:"requested_per_buffer"`
	Blocks     int     `json:"distinct_blocks"`
	BlockSize  uintptr `json:"bytes_per_block"`
	Sum        uint64  `json:"block_bytes"`
	TotalAlloc uint64  `json:"go_total_alloc_delta"`
}

func measure(n int) result {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for i := range live {
		live[i] = make([]byte, n)
		live[i][0] = byte(i)
	}
	runtime.ReadMemStats(&after)
	seen := map[runtime.TrogonBlock]bool{}
	r := result{Requested: n, TotalAlloc: after.TotalAlloc - before.TotalAlloc}
	for _, buf := range live {
		b, ok := runtime.TrogonBlockFor(reflect.ValueOf(buf).UnsafePointer())
		sub, yes := runtime.TrogonBlockFor(reflect.ValueOf(buf[n-1:]).UnsafePointer())
		if !ok || !yes || b != sub || seen[b] || int(b.Bytes) < n || b.MayPack {
			panic("block identity")
		}
		seen[b] = true
		r.BlockSize = b.Bytes
		r.Sum += uint64(b.Bytes)
	}
	r.Blocks = len(seen)
	if r.Sum != r.TotalAlloc {
		panic("counter mismatch")
	}
	return r
}
func main() {
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(-1)
	if _, ok := runtime.TrogonBlockFor(reflect.ValueOf(&static).UnsafePointer()); ok {
		panic("static reported as heap")
	}
	if _, ok := runtime.TrogonBlockFor(nil); ok {
		panic("nil")
	}
	runtime.GC()
	var results []result
	for _, size := range []int{17, 103, 1025, 32769, 65536} {
		results = append(results, measure(size))
	}
	for i := range small {
		small[i] = new(byte)
	}
	seen := map[runtime.TrogonBlock]bool{}
	for _, p := range small {
		b, ok := runtime.TrogonBlockFor(reflect.ValueOf(p).UnsafePointer())
		if !ok || !b.MayPack {
			panic("tiny")
		}
		seen[b] = true
	}
	if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"version": runtime.Version(), "buffers_per_case": count, "measurements": results, "one_byte_pointers": len(small), "tiny_blocks": len(seen)}); err != nil {
		panic(err)
	}
}
