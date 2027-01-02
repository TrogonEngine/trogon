package graphedit

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/trogonengine/trogon/environment/procedural"
)

// Seeds are the fixed seeds a Bench compares on unless told otherwise.
var Seeds = []uint64{1, 2, 3, 5, 8, 13, 21, 34}

// MaxSeeds bounds Bench.Seeds.
const MaxSeeds = 64

// Bench compares proposals against the current graph. It keeps the
// current graph's runs between comparisons, so trying several proposals
// evaluates the current graph once per seed. A Bench is not safe for
// concurrent use.
type Bench struct {
	// Seeds to compare on, in order; nil means the fixed Seeds.
	Seeds []uint64
	// Workers per cell update, or one per CPU when below 1. The result
	// does not depend on it.
	Workers int
	// Progress, when set, is called after each seed completes.
	Progress func(done, total int)

	cache *baseline
}

// baseline holds the runs of one graph, by seed. It is replaced whole and
// only after a comparison completes.
type baseline struct {
	graph string
	runs  map[uint64]*run
}

// run is one seed's evaluation of a graph.
type run struct {
	cells   []procedural.Cell
	sums    [][32]byte // per cell, over its outputs
	outputs []outputRun
}

type outputRun struct {
	count  int
	digest string
	items  []string // sorted keys of the points or instances
}

// Comparison reports how a proposal changes each seed's outputs. A
// cancelled comparison has no seed rows: nothing partial is reported.
type Comparison struct {
	Proposal  string // the proposal's digest
	Base      string // the current graph's digest
	Seeds     []SeedDiff
	Cancelled bool
	// Digest identifies the seed rows.
	Digest string
}

// SeedDiff summarises one seed.
type SeedDiff struct {
	Seed         uint64
	Cells        int // cells in the region
	CellsChanged int // cells where any output differs
	Outputs      []OutputDiff
}

// OutputDiff compares one output: how many points or instances it gives
// before and after, how many were added and removed, matching on asset,
// position and yaw, and the digest of each.
type OutputDiff struct {
	Output         string
	Before, After  int
	Added, Removed int
	BeforeDigest   string
	AfterDigest    string
}

// Complete reports whether every seed was compared.
func (c *Comparison) Complete() bool { return c != nil && !c.Cancelled && len(c.Seeds) > 0 }

func (c *Comparison) String() string {
	if c.Cancelled {
		return fmt.Sprintf("comparison of %s cancelled; no result\n", short(c.Proposal))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "proposal %s on graph %s\n", short(c.Proposal), short(c.Base))
	for _, s := range c.Seeds {
		fmt.Fprintf(&b, "seed %d: %d/%d cells changed", s.Seed, s.CellsChanged, s.Cells)
		for _, o := range s.Outputs {
			fmt.Fprintf(&b, "; %s %d -> %d (+%d -%d) %s -> %s", o.Output, o.Before, o.After, o.Added, o.Removed, short(o.BeforeDigest), short(o.AfterDigest))
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "digest %s\n", c.Digest)
	return b.String()
}

func short(d string) string { return d[:min(len(d), 12)] }

func (b *Bench) seeds() ([]uint64, error) {
	s := b.Seeds
	if s == nil {
		s = Seeds
	}
	if len(s) == 0 || len(s) > MaxSeeds {
		return nil, fmt.Errorf("compare on 1 to %d seeds", MaxSeeds)
	}
	for i, v := range s {
		if slices.Contains(s[:i], v) {
			return nil, fmt.Errorf("seed %d listed twice", v)
		}
	}
	return slices.Clone(s), nil
}

// Compare runs the current graph and the proposal's edited graph on each
// seed and reports the difference. It reads current and p and changes
// neither. If ctx is cancelled first, it returns a cancelled Comparison
// with no rows and the context's error, and the bench keeps the runs it
// had. It rejects a proposal made against another graph.
func (b *Bench) Compare(ctx context.Context, current *Graph, p *Proposal) (*Comparison, error) {
	if p == nil || p.graph == nil || current == nil {
		return nil, errors.New("nothing to compare")
	}
	base := current.Digest()
	if base != p.preview.Base {
		return nil, reject(Stale, "the graph changed since the proposal was made; compare against the current graph")
	}
	seeds, err := b.seeds()
	if err != nil {
		return nil, err
	}
	before, err := procedural.CompileLayout(current.layout())
	if err != nil {
		return nil, err
	}
	after, err := procedural.CompileLayout(p.graph.layout())
	if err != nil {
		return nil, err
	}
	runs := map[uint64]*run{}
	if b.cache != nil && b.cache.graph == base {
		for _, s := range seeds {
			if r := b.cache.runs[s]; r != nil {
				runs[s] = r
			}
		}
	}
	cancelled := func(err error) (*Comparison, error) {
		return &Comparison{Proposal: p.preview.Digest, Base: base, Cancelled: true}, err
	}
	c := &Comparison{Proposal: p.preview.Digest, Base: base}
	for i, seed := range seeds {
		old := runs[seed]
		if old == nil {
			if old, err = b.evaluate(ctx, before, current, seed); err != nil {
				if ctx.Err() != nil {
					return cancelled(ctx.Err())
				}
				return nil, fmt.Errorf("current graph, seed %d: %w", seed, err)
			}
			runs[seed] = old
		}
		now, err := b.evaluate(ctx, after, p.graph, seed)
		if err != nil {
			if ctx.Err() != nil {
				return cancelled(ctx.Err())
			}
			return nil, fmt.Errorf("proposed graph, seed %d: %w", seed, err)
		}
		c.Seeds = append(c.Seeds, diff(seed, current.Outputs, old, now))
		if b.Progress != nil {
			b.Progress(i+1, len(seeds))
		}
	}
	if err := ctx.Err(); err != nil {
		return cancelled(err)
	}
	raw, err := json.Marshal(c.Seeds, json.Deterministic(true))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	c.Digest = hex.EncodeToString(sum[:])
	if b.cache != nil && b.cache.graph == base {
		for s, r := range b.cache.runs {
			if runs[s] == nil {
				runs[s] = r
			}
		}
	}
	b.cache = &baseline{graph: base, runs: runs}
	return c, nil
}

// evaluate runs every cell of g's region for one seed on fresh cells.
func (b *Bench) evaluate(ctx context.Context, plan *procedural.Plan, g *Graph, seed uint64) (*run, error) {
	cells, err := plan.Cells(seed, g.Cell, g.Region.Bounds())
	if err != nil {
		return nil, err
	}
	done, err := cells.Update(ctx, b.Workers)
	if err != nil {
		return nil, err
	}
	r := &run{cells: done}
	var buf bytes.Buffer
	for _, cell := range done {
		buf.Reset()
		encodeValues(&buf, cells.At(cell))
		r.sums = append(r.sums, sha256.Sum256(buf.Bytes()))
	}
	for _, v := range cells.Result() {
		buf.Reset()
		encodeValues(&buf, []procedural.Value{v})
		sum := sha256.Sum256(buf.Bytes())
		o := outputRun{digest: hex.EncodeToString(sum[:])}
		switch v.Type {
		case procedural.Points:
			for _, p := range v.Points {
				o.items = append(o.items, fmt.Sprintf("%d,%d,%d@%d", p.X, p.Y, p.Z, p.Yaw))
			}
		case procedural.Instances:
			for _, p := range v.Instances {
				o.items = append(o.items, fmt.Sprintf("%s %d,%d,%d@%d", p.Asset, p.X, p.Y, p.Z, p.Yaw))
			}
		}
		o.count = len(o.items)
		slices.Sort(o.items)
		r.outputs = append(r.outputs, o)
	}
	return r, nil
}

func diff(seed uint64, outputs []string, old, now *run) SeedDiff {
	d := SeedDiff{Seed: seed, Cells: len(old.cells)}
	for i := range old.cells {
		if i >= len(now.sums) || old.cells[i] != now.cells[i] || old.sums[i] != now.sums[i] {
			d.CellsChanged++
		}
	}
	for i, name := range outputs {
		a, b := old.outputs[i], now.outputs[i]
		added, removed := multisetDiff(a.items, b.items)
		d.Outputs = append(d.Outputs, OutputDiff{
			Output: name, Before: a.count, After: b.count, Added: added, Removed: removed,
			BeforeDigest: a.digest, AfterDigest: b.digest,
		})
	}
	return d
}

// multisetDiff counts the items only in b (added) and only in a (removed),
// with repeats. Both are sorted.
func multisetDiff(a, b []string) (added, removed int) {
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch cmp.Compare(a[i], b[j]) {
		case 0:
			i, j = i+1, j+1
		case -1:
			removed, i = removed+1, i+1
		default:
			added, j = added+1, j+1
		}
	}
	return added + len(b) - j, removed + len(a) - i
}
