package gfx

import (
	"encoding/binary"
	"hash/fnv"
)

// TrackEntityMotion assigns a stable MotionID to a scene part unless the
// caller already supplied one. Call it once Entity and Submesh are set.
// Each tracked pair must occur at most once per packet. Generated IDs use
// the upper half of the range so applications can use small explicit IDs.
func (in *Instance) TrackEntityMotion() {
	if in.MotionID != 0 {
		return
	}
	h := fnv.New64a()
	h.Write(in.Entity[:])
	var part [4]byte
	binary.LittleEndian.PutUint32(part[:], in.Submesh)
	h.Write(part[:])
	in.MotionID = h.Sum64() | 1<<63
}
