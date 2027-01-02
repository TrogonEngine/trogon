// Command flowfield steers a crowd toward a goal. It keeps the level and one
// distance field per goal between calls, so a tick costs one request and one
// table lookup per agent. The C++ and Rust examples implement the same
// contract, described in the plugin README.
package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"

	"github.com/trogonengine/trogon/content/plugin"
)

const (
	opLoad  = plugin.FirstOperation + iota // width, height, one byte per cell
	opSteps                                // goal cell, then agent cells
	opStats                                // fields built, fields reused
)

const (
	unreachable = 255
	wall        = 1 << 4
	maxFields   = 64
)

var le = binary.LittleEndian

type service struct {
	width         uint32
	exits         []byte // four bits of walkable neighbours, or wall
	queue         []uint32
	fields        map[uint32][]uint32 // distance to each goal, by cell
	built, reused uint32
}

func main() {
	s := &service{}
	if err := plugin.Serve(os.Stdin, os.Stdout, s.handle); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func (s *service) handle(op uint32, p []byte) ([]byte, error) {
	switch op {
	case opLoad:
		return nil, s.load(p)
	case opSteps:
		return s.steps(p)
	case opStats:
		return le.AppendUint32(le.AppendUint32(nil, s.built), s.reused), nil
	}
	return nil, errors.New("unknown operation")
}

// load replaces the level and drops the fields computed for the old one.
func (s *service) load(p []byte) error {
	if len(p) < 8 {
		return errors.New("bad level")
	}
	w, h := le.Uint32(p), le.Uint32(p[4:])
	if w == 0 || h == 0 || uint64(w)*uint64(h) != uint64(len(p)-8) {
		return errors.New("bad level")
	}
	// The level stays fixed across queries. Resolve row edges and walls once.
	solid := p[8:]
	s.width = w
	s.exits = make([]byte, len(solid))
	s.queue = make([]uint32, len(solid))
	for i, b := range solid {
		if b != 0 {
			s.exits[i] = wall
			continue
		}
		x := i % int(w)
		if x+1 < int(w) && solid[i+1] == 0 {
			s.exits[i] |= 1
		}
		if x > 0 && solid[i-1] == 0 {
			s.exits[i] |= 2
		}
		if i+int(w) < len(solid) && solid[i+int(w)] == 0 {
			s.exits[i] |= 4
		}
		if i >= int(w) && solid[i-int(w)] == 0 {
			s.exits[i] |= 8
		}
	}
	s.fields = map[uint32][]uint32{}
	return nil
}

// steps answers one byte per agent: 0 arrived, 1 +x, 2 -x, 3 +z, 4 -z or
// 255 when the goal cannot be reached from there.
func (s *service) steps(p []byte) ([]byte, error) {
	cells := uint32(len(s.exits))
	if cells == 0 {
		return nil, errors.New("no level loaded")
	}
	if len(p) < 4 || len(p)%4 != 0 {
		return nil, errors.New("bad batch")
	}
	goal := le.Uint32(p)
	if goal >= cells || s.exits[goal] == wall {
		return nil, errors.New("bad goal")
	}
	field := s.field(goal)
	out := make([]byte, 0, len(p)/4-1)
	for p = p[4:]; len(p) > 0; p = p[4:] {
		at := le.Uint32(p)
		if at >= cells {
			return nil, errors.New("agent outside level")
		}
		out = append(out, s.step(field, at))
	}
	return out, nil
}

// Zero means unreachable, one is the goal. The order breaks ties.
func (s *service) step(field []uint32, at uint32) byte {
	d := field[at]
	if d == 0 {
		return unreachable
	}
	if d == 1 {
		return 0
	}
	m := s.exits[at]
	if m&1 != 0 && field[at+1] == d-1 {
		return 1
	}
	if m&2 != 0 && field[at-1] == d-1 {
		return 2
	}
	if m&4 != 0 && field[at+s.width] == d-1 {
		return 3
	}
	if m&8 != 0 && field[at-s.width] == d-1 {
		return 4
	}
	return unreachable
}

// field floods outward from the goal once, then serves every later batch.
func (s *service) field(goal uint32) []uint32 {
	if field, ok := s.fields[goal]; ok {
		s.reused++
		return field
	}
	if len(s.fields) >= maxFields {
		clear(s.fields)
	}
	dist := make([]uint32, len(s.exits))
	flood(s.width, s.exits, s.queue, dist, goal)
	s.fields[goal] = dist
	s.built++
	return dist
}

// Each cell enters the queue at most once. The caller supplies a zeroed
// distance field and a reusable queue with room for every cell.
func flood(width uint32, exits []byte, queue, dist []uint32, goal uint32) {
	dist[goal], queue[0] = 1, goal
	tail := 1
	for head := 0; head < tail; head++ {
		i := queue[head]
		m, d := exits[i], dist[i]+1
		if j := i + 1; m&1 != 0 && dist[j] == 0 {
			dist[j], queue[tail] = d, j
			tail++
		}
		if j := i - 1; m&2 != 0 && dist[j] == 0 {
			dist[j], queue[tail] = d, j
			tail++
		}
		if j := i + width; m&4 != 0 && dist[j] == 0 {
			dist[j], queue[tail] = d, j
			tail++
		}
		if j := i - width; m&8 != 0 && dist[j] == 0 {
			dist[j], queue[tail] = d, j
			tail++
		}
	}
}
