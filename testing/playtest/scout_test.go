package playtest

import (
	"context"
	"fmt"
	"testing"
)

// field is an open plain, on which nearly every place is a new cell.
type field struct{ x, z int }

func (f *field) Reset()         { *f = field{} }
func (f *field) Position() Vec  { return Vec{float64(f.x), 0, float64(f.z)} }
func (f *field) OnGround() bool { return true }
func (f *field) Key() string    { return fmt.Sprint(f.x, ",", f.z) }
func (f *field) Hash() uint64   { return uint64(f.x)<<32 ^ uint64(uint32(f.z)) }
func (f *field) Snapshot() any  { return *f }
func (f *field) Restore(s any)  { *f = s.(field) }
func (f *field) Step(input string) error {
	switch input {
	case "left":
		f.x--
	case "right":
		f.x++
	case "up":
		f.z++
	case "down":
		f.z--
	}
	return nil
}

func plain(steps int) Explorer {
	return Explorer{New: func() Game { return &field{} }, Inputs: []string{"left", "right", "up", "down"},
		Steps: steps, Seeds: []uint64{1}, Bottom: -1}
}

// Looking for traps goes through every cell, so the scout plays in between.
func TestScoutPlaysBetweenLooksForTraps(t *testing.T) {
	s := &scout{atlas: atlas{index: map[string]int32{}}, left: 1000}
	for i := range 160 {
		c := s.cells[s.cell(fmt.Sprint(i))]
		c.kept, c.ground = true, true
	}
	looks := 0
	for range 100 {
		before := s.lookedAt
		s.left--
		if s.lookForTraps(); s.lookedAt != before {
			looks++
		}
	}
	if looks != 10 {
		t.Errorf("looked %d times at 160 cells in 100 ticks, want 10", looks)
	}
}

func BenchmarkExplorePlain(b *testing.B) {
	for _, steps := range []int{25_000, 100_000, 200_000} {
		b.Run(fmt.Sprint(steps), func(b *testing.B) {
			x := plain(steps)
			for b.Loop() {
				if _, err := x.Explore(context.Background()); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*steps), "ns/tick")
		})
	}
}
