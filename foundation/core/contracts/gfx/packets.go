package gfx

import "github.com/trogonengine/trogon/foundation/core"

// Packets is the hand-off of frame packets from extraction to rendering:
// two packets, one being filled and one being drawn (§5.2).
//
// The update half writes the back packet: extraction systems in PostUpdate
// fill [Packets.Back], and the last of them calls [Packets.Publish]. The
// draw half reads [Packets.Front], the packet published last. The two never
// share a packet, so a draw that reads the front while an update writes
// the back (as the pipelined loop of Stage B will) reads nothing the update
// is writing. In Stage A's single loop the halves never overlap; the two
// buffers keep the same code correct when they do.
//
// A frame that ran no tick and changed nothing the packet shows skips
// extraction and draws the front packet again (§15.1, "Frames with zero
// ticks"). An extraction system asks [Packets.Extract] first and returns
// at once if it says no; the first call of a frame decides, from the
// frame's ticks and the change sources ([Packets.AddChangeSource]). Publish
// then keeps the front packet. An extraction system that does not ask
// fills the back packet every frame, and a frame where nobody asked is
// published as before; but on a frame another extractor skipped, what it
// wrote is dropped, so an extractor whose output can change without a tick
// (it blends by alpha, say) asks and adds a change source.
//
// A Packets is not synchronized. Stage A's driver orders the halves; Stage
// B adds the ownership token of §5.2. Publish keeps both packets' capacity,
// so steady-state frames allocate nothing.
//
// The zero Packets is ready to use and has nothing published.
type Packets struct {
	buf       [2]FramePacket
	front     int // index of the front packet
	published uint64
	reused    uint64

	sources []func(core.FrameTime) bool
	decided bool   // Extract decided this frame
	frame   uint64 // the frame it decided for
	extract bool   // its answer
	dirty   bool   // Invalidate was called since the last publish
	invalid uint64 // calls of Invalidate
}

// Back returns the packet being filled. Extraction appends to it; it was
// reset by the last Publish.
func (p *Packets) Back() *FramePacket { return &p.buf[1-p.front] }

// AddChangeSource adds fn to the sources [Packets.Extract] asks on a
// frame that ran no tick. fn reports whether something its extractor puts
// in the packet changed since that extractor last filled one; it is called
// at most once a frame, on the frame's goroutine, from inside the first
// extraction system that asks, so it must not touch the world through a
// system context. Add sources before the first frame.
func (p *Packets) AddChangeSource(fn func(core.FrameTime) bool) {
	p.sources = append(p.sources, fn)
}

// Invalidate makes the next frame extract, tick or no tick. A renderer that
// draws on change draws it, even if the packet turns out the same: a plugin
// may change the view or the renderer just before the draw.
func (p *Packets) Invalidate() {
	p.dirty = true
	p.invalid++
}

// Invalidations returns how often [Packets.Invalidate] was called.
func (p *Packets) Invalidations() uint64 { return p.invalid }

// Extract reports whether this frame's extraction runs. The first call of
// a frame decides, and later calls in that frame return the same answer:
// yes when nothing has been published yet, when the frame ran a tick, when
// [Packets.Invalidate] was called since the last publish, or when a change
// source reports a change (sources are asked in order until one does). No
// means the frame draws the front packet again: the caller fills nothing.
func (p *Packets) Extract(t core.FrameTime) bool {
	if p.decided && p.frame == t.Frame {
		return p.extract
	}
	p.decided, p.frame = true, t.Frame
	p.extract = p.published == 0 || t.Ticks > 0 || p.dirty
	for _, src := range p.sources {
		if p.extract {
			break
		}
		p.extract = src(t)
	}
	return p.extract
}

// Publish makes the back packet the front one, and resets the old front
// packet to be filled next. On a frame [Packets.Extract] skipped, it keeps
// the front packet instead and empties the back one.
func (p *Packets) Publish() {
	skip := p.decided && !p.extract
	p.decided = false
	if skip {
		p.buf[1-p.front].Reset()
		p.reused++
		return
	}
	p.dirty = false
	p.front = 1 - p.front
	p.buf[1-p.front].Reset()
	p.published++
}

// Front returns the packet published last. ok is false until the first
// Publish.
func (p *Packets) Front() (pk *FramePacket, ok bool) {
	return &p.buf[p.front], p.published > 0
}

// Published returns how many packets have been published.
func (p *Packets) Published() uint64 { return p.published }

// Reused returns how many frames skipped extraction and kept the front
// packet.
func (p *Packets) Reused() uint64 { return p.reused }
