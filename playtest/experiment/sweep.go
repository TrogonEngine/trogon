// Package experiment compares player behaviour from a fixed checkpoint.
// A game owns its checkpoint, the input policy and the goal. The runner
// bounds the work and verifies the same result in reverse parameter order.
package experiment

import (
	"context"
	"errors"
	"fmt"
	"reflect"
)

// Plan sweeps every integer from Min through Max in the caller's units.
// A run is limited to 512 values and one million total steps across both
// passes. Time spent inside an individual callback is the game's to bound.
type Plan struct {
	Min, Max, MaxSteps int
}

// Probe is an isolated simulation at a reusable checkpoint. Restore must
// recover the original tick and state, including after a failed Configure
// or Step. Step consumes one tick and returns done when a terminal
// observation is available. Include all state relevant to replay in Hash.
type Probe[T comparable] interface {
	Restore() error
	Configure(value int) error
	Step() (observed T, done bool, err error)
	Tick() uint64
	Hash() uint64
}

// Sample is emitted only after both runs agree at every step. Encode the
// 64-bit hash as hex so tools that use double-precision numbers retain it.
type Sample[T comparable] struct {
	Value    int    `json:"value"`
	Steps    int    `json:"steps"`
	Hash     string `json:"hash"`
	Observed T      `json:"observed"`
}

// Sweep tries each value twice and restores the initial state before
// returning. There are no partial results on cancellation or divergence.
func Sweep[T comparable](ctx context.Context, plan Plan, p Probe[T]) (samples []Sample[T], err error) {
	span := uint(plan.Max) - uint(plan.Min)
	if plan.Max < plan.Min || span >= 512 || plan.MaxSteps < 1 || plan.MaxSteps > 500_000/(int(span)+1) {
		return nil, fmt.Errorf("invalid or excessive experiment plan %+v", plan)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	tick, hash := p.Tick(), p.Hash()
	if tick+uint64(plan.MaxSteps) < tick {
		return nil, fmt.Errorf("step budget would wrap the clock at tick %d", tick)
	}
	restore := func() error {
		if err := p.Restore(); err != nil {
			return fmt.Errorf("restore checkpoint: %w", err)
		}
		if p.Tick() != tick || p.Hash() != hash {
			return fmt.Errorf("checkpoint mismatch at tick %d", tick)
		}
		return nil
	}
	defer func() {
		cleanup := restore()
		if err == nil {
			err = ctx.Err() // The final restore can also be cancelled.
		}
		if cleanup != nil {
			err = errors.Join(err, cleanup)
		}
		if err != nil {
			samples = nil
		}
	}()
	n := int(span) + 1
	samples = make([]Sample[T], n)
	traces := make([][]uint64, n)
	for pass := range 2 {
		for j := range n {
			i := j
			if pass == 1 {
				i = n - 1 - j
			}
			value := plan.Min + i
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if err := restore(); err != nil {
				return nil, fmt.Errorf("value %d: %w", value, err)
			}
			if err := trial(ctx, p, tick, value, plan.MaxSteps, &samples[i], &traces[i]); err != nil {
				return nil, fmt.Errorf("value %d: %w", value, err)
			}
		}
	}
	return samples, nil
}

// trial records the first pass, including the state just after Configure.
// On repeat, reject even a temporary divergence that later reconverges.
func trial[T comparable](ctx context.Context, p Probe[T], tick uint64, value, limit int, sample *Sample[T], trace *[]uint64) error {
	if err := p.Configure(value); err != nil {
		return fmt.Errorf("configure: %w", err)
	}
	if p.Tick() != tick {
		return fmt.Errorf("configure changed the clock")
	}
	repeat := *trace != nil
	if !repeat {
		*trace = make([]uint64, 0, limit+1)
	}
	for step := 0; step <= limit; step++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		var out T
		var done bool
		if step > 0 {
			var err error
			out, done, err = p.Step()
			if err != nil {
				return fmt.Errorf("step %d: %w", step, err)
			}
			if p.Tick() != tick+uint64(step) {
				return fmt.Errorf("step %d: unexpected tick %d", step, p.Tick())
			}
		}
		if done && !reflect.ValueOf(&out).Elem().Comparable() {
			return fmt.Errorf("step %d: observation %T is not comparable", step, out)
		}
		h := p.Hash()
		if !repeat {
			*trace = append(*trace, h)
		} else if h != (*trace)[step] || done != (step == sample.Steps) || (done && out != sample.Observed) {
			return fmt.Errorf("diverged on repeat at tick %d", p.Tick())
		}
		if done {
			if !repeat {
				*sample = Sample[T]{Value: value, Steps: step, Hash: fmt.Sprintf("%016x", h), Observed: out}
			}
			return nil
		}
	}
	return fmt.Errorf("exceeded %d steps", limit)
}
