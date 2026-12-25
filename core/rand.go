package core

import (
	"math"
	"math/bits"
	"math/rand/v2"

	"uuid"
)

// Rand is a deterministic random-number generator: a PCG (math/rand/v2's,
// whose output Go keeps stable) seeded from a key. Simulation code gets one
// per (world seed, tick, system, entity) from [World.Rand], so a number
// depends only on what it is for, never on how many numbers other systems
// or entities drew before it, the order systems were registered in, or the
// slot an entity happens to occupy (blueprint §15.2).
//
// A Rand is a value: getting one allocates nothing, and copying one copies
// its state. Its methods need a pointer.
type Rand struct{ pcg rand.PCG }

// NewRand returns the generator for a key: a world's seed, a tick, a
// system's [SystemKey] and an entity's stable ID (zero for none).
func NewRand(seed, tick, system uint64, entity uuid.UUID) Rand {
	var hi, lo uint64
	for i := range 8 {
		hi = hi<<8 | uint64(entity[i])
		lo = lo<<8 | uint64(entity[8+i])
	}
	a := mix64(seed ^ mix64(tick^0x9e3779b97f4a7c15))
	b := mix64(system ^ mix64(hi^0xbf58476d1ce4e5b9) ^ mix64(lo^0x94d049bb133111eb))
	var r Rand
	r.pcg.Seed(a, mix64(a^b))
	return r
}

// SystemKey returns the 64-bit FNV-1a hash of a system name: the system's
// part of a random-number key.
func SystemKey(name string) uint64 {
	h := uint64(14695981039346656037)
	for i := range len(name) {
		h ^= uint64(name[i])
		h *= 1099511628211
	}
	return h
}

// mix64 is SplitMix64's finalizer: it spreads every input bit over the
// output.
func mix64(x uint64) uint64 {
	x ^= x >> 30
	x *= 0xbf58476d1ce4e5b9
	x ^= x >> 27
	x *= 0x94d049bb133111eb
	return x ^ x>>31
}

// Uint64 returns a uniformly distributed 64-bit number. *Rand is a
// math/rand/v2 Source, so rand.New(&r) gives the whole rand API (at the
// cost of an allocation).
func (r *Rand) Uint64() uint64 { return r.pcg.Uint64() }

// IntN returns a uniformly distributed number in [0, n). It panics if n
// is not positive.
func (r *Rand) IntN(n int) int {
	if n <= 0 {
		panic("core: Rand.IntN: n must be positive")
	}
	return int(r.uint64n(uint64(n)))
}

// uint64n is Lemire's unbiased bounded number.
func (r *Rand) uint64n(n uint64) uint64 {
	hi, lo := bits.Mul64(r.Uint64(), n)
	if lo < n {
		for thresh := -n % n; lo < thresh; {
			hi, lo = bits.Mul64(r.Uint64(), n)
		}
	}
	return hi
}

// Float64 returns a uniformly distributed number in [0, 1).
func (r *Rand) Float64() float64 { return float64(r.Uint64()>>11) / (1 << 53) }

// Float32 returns a uniformly distributed number in [0, 1).
func (r *Rand) Float32() float32 { return float32(r.Uint64()>>40) / (1 << 24) }

// Range returns a uniformly distributed number in [lo, hi).
func (r *Rand) Range(lo, hi float64) float64 { return lo + float64((hi-lo)*r.Float64()) }

// Bool returns true or false with equal odds.
func (r *Rand) Bool() bool { return r.Uint64()>>63 == 1 }

// Angle returns a uniformly distributed angle in [0, 2π).
func (r *Rand) Angle() float64 { return 2 * math.Pi * r.Float64() }
