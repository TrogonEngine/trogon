//go:build trogonorder

package render

import "slices"

type groupOrder struct {
	cache *slices.TrogonGroupOrder[groupKey]
}

// Keep one order per renderer. The group number is implicit in the input
// position, so the cache can compare the original keys without packing it.
func (d *drawGroups) sort(order []int32) {
	if len(d.groups) < 2 {
		return
	}
	if d.cache == nil {
		d.cache = slices.NewTrogonGroupOrder(compareGroupKeys)
	}
	d.cache.Sort(order, d.groups, d.of)
}

func (d *drawGroups) groupEnd(batch int) int {
	return d.cache.GroupEnd(batch)
}
