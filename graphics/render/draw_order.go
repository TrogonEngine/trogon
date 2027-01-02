//go:build !trogonorder

package render

import "slices"

type groupOrder struct {
	rank   []int32    // group number -> count, then start, then exclusive end
	keys   []groupKey // the groups, then in sorted order
	sorted []int32    // scratch for the placed instances
}

// sort reorders order, which holds the instances added in increasing
// packet index, by group and then packet index: a stable counting sort
// on the groups' sorted ranks.
func (d *drawGroups) sort(order []int32) {
	ng := len(d.groups)
	if ng < 2 {
		return
	}
	d.keys = slices.Grow(d.keys[:0], ng)
	for g, k := range d.groups {
		k.tail |= uint64(g)
		d.keys = append(d.keys, k)
	}
	slices.SortFunc(d.keys, compareGroupKeys)
	// rank[g] becomes the first place of group g in the sorted order.
	d.rank = slices.Grow(d.rank[:0], ng)[:ng]
	clear(d.rank)
	for _, g := range d.of {
		d.rank[g]++
	}
	at := int32(0)
	for _, k := range d.keys {
		g := uint32(k.tail)
		n := d.rank[g]
		d.rank[g] = at
		at += n
	}
	d.sorted = slices.Grow(d.sorted[:0], len(order))[:len(order)]
	for j, i := range order {
		g := d.of[j]
		d.sorted[d.rank[g]] = i
		d.rank[g]++
	}
	copy(order, d.sorted)
}

func (d *drawGroups) groupEnd(batch int) int {
	return int(d.rank[uint32(d.keys[batch].tail)])
}
