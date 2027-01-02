package render

import (
	"errors"
	"fmt"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// packetPoses are the palettes that keep the packet's joints during playback:
// those of tracks with Packet set, and all palettes after the last track.
// Their matrices follow the clip in the sample buffer, one palette after
// another, so that the pose pass can write every palette of the frame. A
// direct write to the joint buffer would lose the previous pose for motion.
type packetPoses struct {
	on       bool // once a clip has some, its buffers keep room for them
	first    []int
	version  []uint64 // the change that a palette is from
	joints   []mgl32.Mat4
	from, to int // matrices that changed in this frame
	serial   uint64
	capacity int // matrices with room in the sample buffer
}

// at returns where the matrices of a zero-based palette start, or -1 if a
// clip plays it.
func (k *packetPoses) at(palette int) int {
	if palette < 0 || palette >= len(k.first) {
		return -1
	}
	return k.first[palette]
}

func (k *packetPoses) changed() bool { return k.to > k.from }

func (k *packetPoses) count() (n uint32) {
	for _, at := range k.first {
		if at >= 0 {
			n++
		}
	}
	return n
}

// packetPalette reports whether a one-based palette has the packet's joints.
func (a *posePlayback) packetPalette(palette uint32) bool { return a.packets.at(int(palette)-1) >= 0 }

// checkLayout returns the number of joints. Tracks take the first palettes,
// and only a sampled clip leaves room for others.
func (a *posePlayback) checkLayout(p *gfx.FramePacket) (int, error) {
	if p == nil || len(p.Palettes) < len(a.tracks) || !(p.Alpha >= 0 && p.Alpha <= 1) {
		return 0, errors.New("render: pose playback requires matching packet palettes and valid alpha")
	}
	if len(p.Palettes) > len(a.tracks) && !a.clip.sampled() {
		return 0, errors.New("render: only a clip from NewPoseClip can play next to other palettes")
	}
	n := 0
	for i, pal := range p.Palettes {
		if uint64(pal.First) != uint64(n) || pal.Count == 0 || pal.Count > gfx.MaxPaletteJoints || i < len(a.tracks) && pal.Count != uint32(a.clip.joints) {
			return 0, fmt.Errorf("render: pose playback palette %d does not match clip", i)
		}
		n += int(pal.Count)
	}
	if n != len(p.Joints) {
		return 0, errors.New("render: pose playback requires contiguous packet joints")
	}
	return n, nil
}

func (c *PoseClip) sampled() bool { return !c.program && !c.procedural }

// takePacket copies the joints of the packet's palettes and notes which differ
// from the last frame.
func (a *posePlayback) takePacket(p *gfx.FramePacket) {
	k := &a.packets
	k.from, k.to = 0, 0
	if !k.on && len(p.Palettes) == len(a.tracks) && !slices.ContainsFunc(a.tracks, func(t PoseTrack) bool { return t.Packet }) {
		return
	}
	k.on = true
	if len(k.first) != len(p.Palettes) {
		k.first = slices.Repeat([]int{-1}, len(p.Palettes))
		k.version = make([]uint64, len(p.Palettes))
	}
	known, n := len(k.joints), 0
	for i, pal := range p.Palettes {
		if i < len(a.tracks) && !a.tracks[i].Packet {
			k.first[i] = -1
			continue
		}
		joints := p.Joints[pal.First:][:pal.Count]
		end := n + len(joints)
		if k.first[i] != n || end > known || !slices.Equal(k.joints[n:end], joints) {
			if !k.changed() {
				k.serial++
				k.from = n
			}
			k.to = end
			k.first[i], k.version[i] = n, k.serial
			if end > len(k.joints) {
				k.joints = slices.Grow(k.joints, end-len(k.joints))[:end]
			}
			copy(k.joints[n:end], joints)
		}
		n = end
	}
	k.joints = k.joints[:n]
}

// samplePalette writes the pose of a zero-based palette.
func (a *posePlayback) samplePalette(p *gfx.FramePacket, palette int, out []mgl32.Mat4) {
	if at := a.packets.at(palette); at >= 0 {
		copy(out, a.packets.joints[at:][:p.Palettes[palette].Count])
		return
	}
	a.clip.sampleActor(p, a.tracks[palette], out)
}

// makeRoom sizes the sample buffer for the packet's joints. A buffer that is
// too small is made again, with some to spare.
func (a *posePlayback) makeRoom(r *Renderer) {
	k := &a.packets
	if !k.on || k.capacity > 0 && len(k.joints) <= k.capacity {
		return
	}
	a.releaseCompute(r)
	a.valid = false
	most := int(min(r.cullLimit()/jointStride, 1<<31-1)) - len(a.clip.samples)
	k.capacity = min(max(64, 2*k.capacity, len(k.joints)), most)
}

// uploadPacket writes the changed matrices behind the clip.
func (a *posePlayback) uploadPacket(r *Renderer) error {
	k := &a.packets
	from, to := k.from, k.to
	if !a.valid {
		from, to = 0, len(k.joints)
	}
	if from >= to {
		return nil
	}
	data := uploadBytes(k.joints[from:to])
	a.stats.PacketBytes = uint64(len(data))
	return r.dev.WriteBuffer(a.samples, uint64(len(a.clip.samples)+from)*jointStride, data)
}

// putPacket tells the pose pass where the packet's matrices are: in a track's
// third number, counted from one, and for the palettes after the last track
// in one more record. An offset has two parts to stay exact as a float.
func (a *posePlayback) putPacket() {
	k := &a.packets
	tail := 0
	for i, t := range a.tracks {
		at := k.at(i)
		putF32(a.controls[16*(i+1)+8:], float32(at+1))
		if t.Packet {
			tail += a.clip.joints
		}
	}
	base := len(a.clip.samples)
	v := [4]float32{float32(len(a.tracks)), float32(base >> 12), float32(base & (1<<12 - 1)), float32(tail)}
	putFloats(a.controls[16*(len(a.tracks)+1):], v[:])
}
