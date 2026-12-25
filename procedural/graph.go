// Package procedural evaluates seeded procedural graphs. Graph computes
// integer fields on an X/Z grid; Plan computes typed spatial data such as
// points and instances from reusable ops and subgraphs. Each node is a pure
// function of a seed, its node ID and its inputs.
package procedural

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
)

// Sample is scoped to a node. Use distinct channels for independent choices.
type Sample struct {
	X, Z int32
	Seed uint64
	node string
}

// RandomAt uses absolute coordinates so partitioning the grid cannot reseed it.
func (s Sample) RandomAt(x, z int32, channel uint32) uint64 {
	return random(s.Seed, s.node, x, z, channel)
}

// random is the first eight bytes, little-endian, of the SHA-256 of the
// seed, x, z and channel, little-endian, and then the node ID. Saved worlds
// and fixtures depend on these exact values.
func random(seed uint64, node string, x, z int32, channel uint32) uint64 {
	const head = 20
	var b [head + 108]byte
	binary.LittleEndian.PutUint64(b[:], seed)
	binary.LittleEndian.PutUint32(b[8:], uint32(x))
	binary.LittleEndian.PutUint32(b[12:], uint32(z))
	binary.LittleEndian.PutUint32(b[16:], channel)
	if n := copy(b[head:], node); n == len(node) {
		digest := sha256.Sum256(b[:head+n])
		return binary.LittleEndian.Uint64(digest[:])
	}
	h := sha256.New()
	h.Write(b[:head])
	// Converting a long ID to bytes in one go would allocate.
	for len(node) > 0 {
		n := copy(b[:], node)
		h.Write(b[:n])
		node = node[n:]
	}
	var digest [sha256.Size]byte
	return binary.LittleEndian.Uint64(h.Sum(digest[:0]))
}

// Node IDs also identify random streams. Eval receives values in Inputs order.
// It must not retain the input slice or depend on evaluation order.
type Node struct {
	ID     string
	Inputs []string
	Eval   func(Sample, []int64) (int64, error)
}

type operation struct {
	id     string
	inputs []int
	eval   func(Sample, []int64) (int64, error)
}

type Graph struct {
	ops     []operation
	outputs []int
	arity   int
}

// Compile validates the entire graph and schedules just the requested outputs.
func Compile(nodes []Node, outputs ...string) (*Graph, error) {
	if len(nodes) == 0 || len(nodes) > 256 || len(outputs) == 0 || len(outputs) > len(nodes) {
		return nil, fmt.Errorf("expected 1..256 nodes and at least one distinct output")
	}
	index := make(map[string]Node, len(nodes))
	for _, n := range nodes {
		if n.ID == "" || n.Eval == nil || len(n.Inputs) > 256 {
			return nil, fmt.Errorf("invalid node %q", n.ID)
		}
		if _, ok := index[n.ID]; ok {
			return nil, fmt.Errorf("duplicate node %q", n.ID)
		}
		index[n.ID] = n
	}
	g := &Graph{}
	slots := map[string]int{}
	var visit func(string) error
	visit = func(id string) error {
		if slot, ok := slots[id]; ok {
			if slot < 0 {
				return fmt.Errorf("cycle at %q", id)
			}
			return nil
		}
		n, ok := index[id]
		if !ok {
			return fmt.Errorf("missing node %q", id)
		}
		slots[id] = -1
		op := operation{id: id, eval: n.Eval}
		for _, dep := range n.Inputs {
			if err := visit(dep); err != nil {
				return err
			}
			op.inputs = append(op.inputs, slots[dep])
		}
		g.arity = max(g.arity, len(op.inputs))
		slots[id] = len(g.ops)
		g.ops = append(g.ops, op)
		return nil
	}
	seen := map[string]bool{}
	for _, id := range outputs {
		if seen[id] {
			return nil, fmt.Errorf("duplicate output %q", id)
		}
		seen[id] = true
		if err := visit(id); err != nil {
			return nil, err
		}
		g.outputs = append(g.outputs, slots[id])
	}
	// Unused branches must be valid too, but need no runtime storage.
	active := len(g.ops)
	for _, n := range nodes {
		if err := visit(n.ID); err != nil {
			return nil, err
		}
	}
	g.ops = g.ops[:active]
	return g, nil
}

// Region includes the minimum coordinates and excludes the maximum.
type Region struct{ MinX, MinZ, MaxX, MaxZ int32 }

// Walk streams rows in increasing Z, then X. Output values follow Compile's
// output order and are reused on the next call. Cancelling ctx stops the walk
// before the next row. Discard partial results on error.
func (g *Graph) Walk(ctx context.Context, seed uint64, r Region, emit func(x, z int32, values []int64) error) error {
	if len(g.ops) == 0 || emit == nil {
		return fmt.Errorf("missing graph or output callback")
	}
	w, h := int64(r.MaxX)-int64(r.MinX), int64(r.MaxZ)-int64(r.MinZ)
	const maxEvals = 1 << 24
	if w <= 0 || h <= 0 || w > maxEvals/int64(len(g.ops))/h {
		return fmt.Errorf("empty or oversized region")
	}
	slots := make([]int64, len(g.ops))
	args := make([]int64, g.arity)
	out := make([]int64, len(g.outputs))
	for z := r.MinZ; z < r.MaxZ; z++ {
		// Once a row: a cancelled walk stops at the end of the row.
		if err := ctx.Err(); err != nil {
			return err
		}
		for x := r.MinX; x < r.MaxX; x++ {
			for i, op := range g.ops {
				for j, slot := range op.inputs {
					args[j] = slots[slot]
				}
				n := len(op.inputs)
				v, err := op.eval(Sample{X: x, Z: z, Seed: seed, node: op.id}, args[:n:n])
				if err != nil {
					return fmt.Errorf("node %q at (%d,%d): %w", op.id, x, z, err)
				}
				slots[i] = v
			}
			for j, slot := range g.outputs {
				out[j] = slots[slot]
			}
			if err := emit(x, z, out[:len(out):len(out)]); err != nil {
				return err
			}
		}
	}
	return nil
}
