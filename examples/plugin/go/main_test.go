package main

import (
	"bytes"
	"testing"
)

// Expected steps from an independent, coordinate-based search. The first
// direction taken breaks ties, even on the two sides of an obstacle.
func referenceStep(w int, solid []byte, from, goal int) byte {
	if solid[from] != 0 {
		return 255
	}
	type entry struct {
		at    int
		first byte
	}
	seen := make([]bool, len(solid))
	seen[from] = true
	q := []entry{{from, 0}}
	for i := 0; i < len(q); i++ {
		e := q[i]
		if e.at == goal {
			return e.first
		}
		for d, offset := range []int{1, -1, w, -w} {
			x := e.at % w
			if (d == 0 && x+1 == w) || (d == 1 && x == 0) {
				continue
			}
			n := e.at + offset
			if n < 0 || n >= len(solid) || solid[n] != 0 || seen[n] {
				continue
			}
			seen[n] = true
			first := e.first
			if first == 0 {
				first = byte(d + 1)
			}
			q = append(q, entry{n, first})
		}
	}
	return 255
}

func level(w, h int, walls []byte) []byte {
	return append(le.AppendUint32(le.AppendUint32(nil, uint32(w)), uint32(h)), walls...)
}

func TestAllSteps(t *testing.T) {
	s := new(service)
	for _, w := range []int{1, 3, 9} {
		for mask := range 1 << 9 {
			walls := make([]byte, 9)
			for i := range walls {
				if mask&(1<<i) != 0 {
					walls[i] = 7
				}
			}
			if err := s.load(level(w, 9/w, walls)); err != nil {
				t.Fatal(err)
			}
			for goal := range walls {
				if walls[goal] != 0 {
					continue
				}
				p := le.AppendUint32(nil, uint32(goal))
				var want []byte
				for at := range walls {
					p = le.AppendUint32(p, uint32(at))
					want = append(want, referenceStep(w, walls, at, goal))
				}
				for range 2 {
					got, err := s.steps(p)
					if err != nil || !bytes.Equal(got, want) {
						t.Fatalf("width %d mask %x goal %d: got %v %v want %v", w, mask, goal, got, err, want)
					}
				}
			}
		}
	}
}

func TestFieldEviction(t *testing.T) {
	s := new(service)
	const n = maxFields + 1
	if err := s.load(level(n, 1, make([]byte, n))); err != nil {
		t.Fatal(err)
	}
	for goal := range n {
		p := le.AppendUint32(le.AppendUint32(nil, uint32(goal)), 0)
		got, err := s.steps(p)
		if err != nil || len(got) != 1 || (goal > 0 && got[0] != 1) {
			t.Fatal(goal, got, err)
		}
	}
	if len(s.fields) != 1 || s.built != n {
		t.Fatal(len(s.fields), s.built)
	}
	if err := s.load(level(1, n, make([]byte, n))); err != nil {
		t.Fatal(err)
	}
	got, err := s.steps(le.AppendUint32(le.AppendUint32(nil, n-1), 0))
	if err != nil || len(got) != 1 || got[0] != 3 {
		t.Fatal(got, err)
	}
}

func BenchmarkFlow(b *testing.B) {
	const w = 256
	walls := make([]byte, w*w)
	for i := range walls {
		x, y := i%w, i/w
		if x%16 == 8 && y%32 != x/16%2*16 {
			walls[i] = 1
		}
	}
	p := le.AppendUint32(nil, 0)
	for i := range 1000 {
		p = le.AppendUint32(p, uint32((i*167)%len(walls)))
	}
	for _, mode := range []string{"new", "cached"} {
		b.Run(mode, func(b *testing.B) {
			s := new(service)
			if err := s.load(level(w, w, walls)); err != nil {
				b.Fatal(err)
			}
			if _, err := s.steps(p); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			for i := 0; b.Loop(); i++ {
				if mode == "new" {
					le.PutUint32(p, uint32(((i+1)%w)*w))
				}
				got, err := s.steps(p)
				if err != nil || len(got) != 1000 {
					b.Fatal(err)
				}
			}
		})
	}
}
