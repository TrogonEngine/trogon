package render

import "math"

// The live map wraps every side cells. An incoming block and the outgoing
// block at the same ring address exchange data in a single invocation per
// cell, before any new stamps. No GPU readback or CPU copies of maps.
type storedTrail struct {
	key               [2]int64
	depth, fill, keep float32
	busy              bool
}

type trailCache struct {
	slots []storedTrail
	next  int
	moves []uint32
}

func (c *trailCache) age(forget bool, fill, keep float32) {
	if forget {
		clear(c.slots)
		c.next = 0
		return
	}
	if fill == 0 && keep == 1 {
		return
	}
	for i := range c.slots {
		b := &c.slots[i]
		b.depth = max(0, b.depth*keep-fill)
		b.fill = b.fill*keep + fill
		b.keep *= keep
	}
}

const (
	trailLoad = uint32(1 << 31)
	trailSave = uint32(1 << 30)
)

// Slot zero is valid. A zero command means the new block is empty.
func (c *trailCache) plan(t *trailField, first [2]int64, fill, keep float32) {
	count := int64(t.side / trailBlock)
	start := [2]int64{first[0] / trailBlock, first[1] / trailBlock}
	before := [2]int64{t.first[0] / trailBlock, t.first[1] / trailBlock}
	c.moves = make([]uint32, 3*len(t.depth))
	// Reserve every incoming slot before overwriting any older slot.
	for i := range c.slots {
		b := &c.slots[i]
		x, z := b.key[0]-start[0], b.key[1]-start[1]
		b.busy = b.depth >= .0003 && x >= 0 && x < count && z >= 0 && z < count
		if b.busy {
			c.moves[3*(z*count+x)] = trailLoad | uint32(i)
		}
	}
	left := len(c.slots)
	for z := range count {
		for x := range count {
			key := [2]int64{start[0] + x, start[1] + z}
			old := [2]int64{before[0] + ((key[0] - before[0]) & (count - 1)), before[1] + ((key[1] - before[1]) & (count - 1))}
			d := &t.depth[(key[1]&(count-1))*count+(key[0]&(count-1))]
			out := max(0, *d*keep-fill)
			if old == key {
				*d = out
				continue
			}
			*d = 0
			cmd := c.moves[3*(z*count+x):]
			slot := -1
			if cmd[0]&trailLoad != 0 {
				slot = int(cmd[0] &^ trailLoad)
				b := &c.slots[slot]
				cmd[1], cmd[2] = math.Float32bits(b.fill), math.Float32bits(b.keep)
				*d = b.depth
				b.depth = 0
			}
			if out < .0003 {
				continue
			}
			// Never let two workgroups access the same archive slot.
			for slot < 0 && left > 0 {
				candidate := c.next
				c.next = (c.next + 1) % len(c.slots)
				left--
				if !c.slots[candidate].busy {
					slot = candidate
				}
			}
			if slot >= 0 {
				cmd[0] |= trailSave | uint32(slot)
				c.slots[slot] = storedTrail{key: old, depth: out, fill: fill, keep: keep, busy: true}
			}
		}
	}
}
