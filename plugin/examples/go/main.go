// Command flowfield steers a crowd toward a goal. It keeps the level and one
// distance field per goal between calls, so a tick costs one request and one
// table lookup per agent. The C++ and Rust examples implement the same
// contract, described in the plugin README.
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"

	"github.com/trogonengine/trogon/plugin"
)

const (
	opLoad  = plugin.FirstOperation + iota // width, height, one byte per cell
	opSteps                                // goal cell, then agent cells
	opStats                                // fields built, fields reused
)

const (
	unreachable = 255
	far         = ^uint32(0)
	maxFields   = 64
)

var le = binary.LittleEndian

type service struct {
	width, height int
	solid         []byte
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
	s.width, s.height, s.solid = int(w), int(h), bytes.Clone(p[8:])
	s.fields = map[uint32][]uint32{}
	return nil
}

// steps answers one byte per agent: 0 arrived, 1 +x, 2 -x, 3 +z, 4 -z or
// 255 when the goal cannot be reached from there.
func (s *service) steps(p []byte) ([]byte, error) {
	cells := uint32(len(s.solid))
	if cells == 0 {
		return nil, errors.New("no level loaded")
	}
	if len(p) < 4 || len(p)%4 != 0 {
		return nil, errors.New("bad batch")
	}
	goal := le.Uint32(p)
	if goal >= cells || s.solid[goal] != 0 {
		return nil, errors.New("bad goal")
	}
	field := s.field(goal)
	out := make([]byte, 0, len(p)/4-1)
	for p = p[4:]; len(p) > 0; p = p[4:] {
		at := le.Uint32(p)
		if at >= cells {
			return nil, errors.New("agent outside level")
		}
		out = append(out, s.step(field, int(at)))
	}
	return out, nil
}

func (s *service) step(field []uint32, at int) byte {
	if field[at] == far {
		return unreachable
	}
	for dir := 1; dir <= 4; dir++ {
		if next := s.neighbour(at, dir); next >= 0 && field[next] < field[at] {
			return byte(dir)
		}
	}
	return 0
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
	dist := make([]uint32, len(s.solid))
	for i := range dist {
		dist[i] = far
	}
	dist[goal] = 0
	for queue := []int{int(goal)}; len(queue) > 0; queue = queue[1:] {
		at := queue[0]
		for dir := 1; dir <= 4; dir++ {
			if next := s.neighbour(at, dir); next >= 0 && s.solid[next] == 0 && dist[next] == far {
				dist[next] = dist[at] + 1
				queue = append(queue, next)
			}
		}
	}
	s.fields[goal] = dist
	s.built++
	return dist
}

func (s *service) neighbour(at, dir int) int {
	x, z := at%s.width, at/s.width
	switch dir {
	case 1:
		x++
	case 2:
		x--
	case 3:
		z++
	case 4:
		z--
	}
	if x < 0 || x >= s.width || z < 0 || z >= s.height {
		return -1
	}
	return z*s.width + x
}
