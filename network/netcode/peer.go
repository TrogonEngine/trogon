package netcode

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"time"
)

// Why a session ended, as Peer.Err and Event.Err report it.
var (
	ErrClosed    = errors.New("netcode: session closed here")
	ErrPeerLeft  = errors.New("netcode: peer closed the session")
	ErrTimeout   = errors.New("netcode: nothing heard from the peer")
	ErrHandshake = errors.New("netcode: handshake failed: wrong address, identity, secret or protocol, or no answer")
	ErrReplaced  = errors.New("netcode: a newer session with the same identity took over")
	ErrProtocol  = errors.New("netcode: peer broke the protocol")
	ErrExhausted = errors.New("netcode: session used up its packet counters")
)

// ErrNotConnected means the session is not up yet, or no longer.
var ErrNotConnected = errors.New("netcode: not connected")

type peerState uint8

const (
	stateHello   peerState = iota // dialing: asking for a cookie
	stateInit                     // dialing: sent the initiation
	statePending                  // answered an initiation, not confirmed yet
	stateLive
	stateClosed
)

const (
	retryInterval   = 250 * time.Millisecond // between handshake messages
	initPatience    = 3 * time.Second        // then ask for a new cookie
	sendInterval    = 10 * time.Millisecond  // between packets without new commands
	confirmInterval = 100 * time.Millisecond // until the peer was heard
	keepalive       = 500 * time.Millisecond

	packetsPerFlush = 4 // at most, for commands never sent before
	repeatsPerFlush = 2 // at most, for large commands sent before
	closeRepeats    = 3 // a lost close costs the peer a timeout

	// lossyLink is the share of lost packets from which large commands are
	// sent twice.
	lossyLink = 0.005
)

// sessionKeys are apart from the Peer so that fmt, which cannot call Format on
// a Peer in an unexported field, shows an address in their place.
type sessionKeys struct {
	hs  handshake
	out sealer
	in  opener
}

// Peer is the session with one other player. Its methods must be called from
// the goroutine that runs the Endpoint. After the session ends, what had
// arrived can still be taken.
type Peer struct {
	end   *Endpoint
	key   PublicKey
	addr  netip.AddrPort
	state peerState
	err   error

	// What NextEvent still has to report. noted: the divergence was queued.
	announceUp, announceDown, announceDiverged, noted bool

	created     time.Duration
	lastHeard   time.Duration
	heard       bool          // got a data packet
	lastCore    time.Duration // last packet with commands and acknowledgements
	lastAttempt time.Duration // dialing: last handshake message
	initSince   time.Duration
	tried       bool          // dialed: sent an initiation
	triedAt     time.Duration // the first one

	*sessionKeys

	// Handshake.
	nonce      [8]byte              // dialing: names our hello
	initiation [initiationSize]byte // dialing: sent; pending: its noise part received
	response   [responseSize]byte

	// Session.
	localIndex, remoteIndex uint32
	replay                  replayWindow
	counter                 uint64 // last one sent
	received                uint64
	newestAt                time.Duration
	owesAck                 bool

	meter    linkMeter
	commands commandSender
	arrived  commandReceiver
	hashes   hashExchange
	states   stateQueue
	voices   stateQueue
	bulkOut  bulkSender
	bulkIn   bulkReceiver
	pace     pacer
}

// Key returns the peer's identity.
func (p *Peer) Key() PublicKey { return p.key }

// Addr returns the peer's address. It is fixed for the session: a peer whose
// address changes has to connect again.
func (p *Peer) Addr() netip.AddrPort { return p.addr }

// Connected reports whether the session is up.
func (p *Peer) Connected() bool { return p.state == stateLive }

// Err returns why the session ended, nil while it has not.
func (p *Peer) Err() error { return p.err }

// String names the peer by the start of its key and its address.
func (p *Peer) String() string { return fmt.Sprintf("netcode.Peer(%x %v)", p.key[:4], p.addr) }

// Format keeps fmt from walking into the session's keys.
func (p *Peer) Format(s fmt.State, _ rune) { io.WriteString(s, p.String()) }

// SendCommand queues this side's command for tick. The first call chooses
// the first tick; after that every tick must follow, an empty command
// included. The command is copied. It leaves with the next Flush and every
// one after it until the peer has it.
//
// Sending a tick again with the same bytes does nothing. Other bytes are a
// mistake in the caller and return ErrChanged; a tick so old that its bytes
// are gone returns ErrTickOrder. ErrWindowFull means the peer is
// CommandWindow ticks behind, or CommandBuffer bytes.
func (p *Peer) SendCommand(tick uint64, command []byte) error {
	if p.state != stateLive {
		return ErrNotConnected
	}
	return p.commands.queue(tick, command)
}

// RecvCommand returns the peer's next command. Every tick comes once and in
// order, from the first one the peer sent. ok is false while the next tick
// is missing. The bytes are valid until the next Poll.
func (p *Peer) RecvCommand() (tick uint64, command []byte, ok bool) { return p.arrived.take() }

// Missing appends the ticks that have not arrived although a later one has.
func (p *Peer) Missing(dst []uint64) []uint64 { return p.arrived.missing(dst) }

// SendHash queues the hash of this side's state after tick, for comparison
// with the peer's. Ticks must increase; they need not follow each other, but
// only ticks both sides hash are compared. Sending a tick again behaves as
// in SendCommand. Send only states that will not be rolled back.
func (p *Peer) SendHash(tick, hash uint64) error {
	if p.state != stateLive {
		return ErrNotConnected
	}
	err := p.hashes.queue(tick, hash)
	p.noteDivergence()
	return err
}

// Divergence is a tick after which two peers were in different states.
type Divergence struct {
	Tick          uint64
	Local, Remote uint64
}

// Diverged returns the first tick whose hashes differ.
func (p *Peer) Diverged() (Divergence, bool) { return p.hashes.first, p.hashes.diverged }

func (p *Peer) noteDivergence() {
	if p.hashes.diverged && !p.noted {
		p.noted, p.announceDiverged = true, true
	}
}

// SendBulk queues bytes on the bulk channel, a reliable stream in order
// beside the commands, and returns how many it took: fewer than len(b) when
// BulkBuffer bytes are waiting. Call it again with the rest after the next
// Poll.
func (p *Peer) SendBulk(b []byte) int {
	if p.state != stateLive {
		return 0
	}
	return p.bulkOut.write(b)
}

// BulkQueued returns how many bytes of the bulk channel the peer has not
// acknowledged yet.
func (p *Peer) BulkQueued() int { return p.bulkOut.queued }

// RecvBulk copies bulk bytes that have arrived into b and returns how many.
// Writes of the sender are not kept apart: send a length first, and check it
// before making room for it. A receiver that stops reading stops the sender.
func (p *Peer) RecvBulk(b []byte) int {
	before := p.bulkIn.read
	n := p.bulkIn.copyTo(b)
	if p.bulkIn.read != before {
		p.owesAck = true // there is room again
	}
	return n
}

// PeerStats describes a session so far.
type PeerStats struct {
	RTT    time.Duration // smoothed round trip, without the peer's frame time
	Jitter time.Duration // its mean deviation
	Loss   float64       // share of our packets that get lost, 0 to 1

	Sent, Received uint64 // data packets
	BulkRate       int    // bytes a second the bulk channel may use now

	// UnmatchedHashes counts the hashes that were never compared because
	// the other side had none for the tick or was HashWindow hashes behind.
	UnmatchedHashes uint64
}

// Stats returns the current estimates and counters.
func (p *Peer) Stats() PeerStats {
	return PeerStats{
		RTT: p.meter.srtt, Jitter: p.meter.rttvar, Loss: p.meter.loss,
		Sent: p.counter, Received: p.received,
		BulkRate: int(p.pace.rate), UnmatchedHashes: p.hashes.unmatched,
	}
}

// Close ends the session and tells the peer. What it has not received yet is
// lost. Closing a session that has ended does nothing.
func (p *Peer) Close() { p.shut(ErrClosed) }

// shut ends the session for reason and frees its place.
func (p *Peer) shut(reason error) {
	if p.state == stateClosed {
		return
	}
	if p.state == stateLive && reason != ErrPeerLeft && reason != ErrExhausted {
		for range closeRepeats {
			p.seal(p.begin(flagClose))
		}
	}
	// A pending session was never announced, so its end is not either.
	p.announceDown = p.state != statePending
	p.state, p.err = stateClosed, reason
	p.end.forget(p)
}

// start makes the session live with the handshake's keys.
func (p *Peer) start(out, in [keySize]byte, now time.Duration) {
	p.out, p.in = newSealer(out), newOpener(in)
	p.hs = handshake{}
	p.lastHeard = now
	p.pace = newPacer(p.end.bulkRate)
}

// begin starts a payload with its flags and the packet acknowledgement.
func (p *Peer) begin(flags uint8) []byte {
	b := append(p.end.draft[:0], flags)
	b = binary.BigEndian.AppendUint64(b, p.replay.newest)
	b = binary.BigEndian.AppendUint64(b, p.received)
	held := uint64(0)
	if p.received > 0 {
		held = min(uint64(p.end.now-p.newestAt)/delayUnit, 1<<16-1)
	}
	return binary.BigEndian.AppendUint16(b, uint16(held))
}

// seal encrypts a payload and sends it.
func (p *Peer) seal(payload []byte) { p.sealAs(kindData, payload) }

func (p *Peer) sealAs(kind byte, payload []byte) {
	p.counter++
	b := append(p.end.tx[:0], kind)
	b = binary.BigEndian.AppendUint32(b, p.remoteIndex)
	b = binary.BigEndian.AppendUint64(b, p.counter)
	b = p.out.seal(b, p.counter, payload, b)
	p.meter.onSend(p.counter, p.end.now)
	p.end.send(p.addr, b)
}

// sendCore sends one packet with every acknowledgement, the hashes and the
// commands. With hashesFirst the hashes get their room before the commands.
func (p *Peer) sendCore(hashesFirst bool) {
	b := p.begin(0)
	if p.arrived.started {
		b[0] |= flagCommandAck
		next, have := p.arrived.report()
		b = binary.BigEndian.AppendUint64(b, next)
		b = binary.BigEndian.AppendUint64(b, have)
	}
	if p.hashes.remoteEnd > 0 {
		b[0] |= flagHashAck
		b = binary.BigEndian.AppendUint64(b, p.hashes.remoteEnd)
	}
	// Room goes to the acknowledgements, the first command, however large,
	// two hashes, the bulk channel's bits, the other hashes and then more
	// commands, in this order. In the packet the bits come before the
	// commands, the hashes after them.
	first, hashes := p.commands.first(), 0
	if n := min(p.hashes.localEnd-p.hashes.acked, maxHashBatch); n > 0 {
		hashes = sectionHead + int(n)*hashSize
	}
	reserve := min(hashes, minHashRoom)
	if hashesFirst {
		first, reserve = 0, hashes
	}
	if p.bulkIn.slots != nil {
		b[0] |= flagBulkAck
		room := maxPayload-len(b)-bulkAckSize-bulkBitsSize >= first+reserve
		var bits bool
		if b, bits = p.bulkIn.append(b, room); bits {
			b[0] |= flagBulkBits
		}
	}
	free := maxPayload - len(b)
	free -= min(hashes, free-first)
	start := len(b)
	if b = p.commands.append(b, free, p.end.now); len(b) > start {
		b[0] |= flagCommands
	}
	start = len(b)
	if b = p.hashes.append(b, maxPayload-len(b)); len(b) > start {
		b[0] |= flagHashes
	}
	p.seal(b)
	p.lastCore = p.end.now
	p.owesAck = false
}

// flush sends what is due.
func (p *Peer) flush() {
	now := p.end.now
	switch p.state {
	case stateHello, stateInit:
		p.dial()
		return
	case stateLive:
	default:
		return
	}
	if p.counter >= maxCounter {
		p.shut(ErrExhausted)
		return
	}
	idle := now - p.lastCore
	unsent := p.commands.sent < p.commands.next
	waiting := p.owesAck || p.commands.base < p.commands.next || p.hashes.acked < p.hashes.localEnd
	if unsent || waiting && idle >= sendInterval || idle >= keepalive || !p.heard && idle >= confirmInterval {
		p.sendCore(false)
		for i := 1; i < packetsPerFlush && p.commands.sent < p.commands.next; i++ {
			p.sendCore(false)
		}
		// Large new commands leave room for few hashes and no repeats. A
		// packet more carries the hashes that did not fit, and a few more
		// repeat commands: what should have been acknowledged by now, and
		// on a link that loses packets everything a second time.
		if p.hashes.short {
			p.sendCore(true)
		}
		again := time.Duration(-1)
		if p.meter.loss >= lossyLink {
			again = now - sendInterval
		}
		for range repeatsPerFlush {
			if !p.commands.overdue(again, now-p.meter.overdue()) {
				break
			}
			p.sendCore(false)
		}
	}
	p.flushBulk()
}

func (p *Peer) flushBulk() {
	if p.bulkOut.base == p.bulkOut.end {
		return
	}
	now := p.end.now
	p.pace.refill(now, p.bulkOut.acked, &p.meter)
	timeout := p.meter.timeout()
	for seq := p.bulkOut.base; p.pace.tokens > 0; seq++ {
		var ok bool
		if seq, ok = p.bulkOut.due(seq, now, timeout); !ok {
			return
		}
		b := p.bulkOut.append(p.begin(flagBulk), seq, now)
		p.seal(b)
		p.pace.tokens -= int64(len(b) + headerSize + tagSize)
	}
}

// receive handles a data packet from the peer's address.
func (p *Peer) receive(b []byte) {
	e := p.end
	counter := binary.BigEndian.Uint64(b[5:])
	if counter > maxCounter || !p.replay.fresh(counter) {
		e.stats.Replayed++
		return
	}
	plain, ok := p.in.open(e.plain[:0], counter, b[headerSize:], b[:headerSize])
	if !ok {
		e.stats.Forged++
		return
	}
	// From here on the packet is the peer's own.
	p.replay.mark(counter)
	if counter == p.replay.newest {
		p.newestAt = e.now
	}
	p.received++
	e.stats.Received++
	p.lastHeard, p.heard = e.now, true
	if p.state == statePending {
		e.confirm(p)
	}
	if b[0] != kindData {
		if p.state == stateLive {
			if b[0] == kindVoice {
				p.voices.push(plain, MaxVoice)
			} else {
				p.states.push(plain, MaxState)
			}
		}
		return
	}
	if !p.apply(plain) {
		e.stats.Malformed++
		p.shut(ErrProtocol)
	}
}

// apply takes the contents of a packet. False means the peer, which holds
// the session's keys, sent something no correct peer sends.
func (p *Peer) apply(plain []byte) bool {
	m := &p.end.decoded
	if m.decode(plain) != nil || m.newest > p.counter {
		return false
	}
	if m.flags&flagClose != 0 {
		p.shut(ErrPeerLeft)
		return true
	}
	p.meter.onAck(p.end.now, p.counter, m)
	if m.flags&flagCommandAck != 0 && !p.commands.acknowledge(m.commandNext, m.commandBits) ||
		m.flags&flagHashAck != 0 && !p.hashes.acknowledge(m.hashNext) ||
		m.flags&flagBulkAck != 0 && !p.bulkOut.acknowledge(m.bulkNext, m.bulkCredit, &m.bulkBits) ||
		m.flags&flagCommands != 0 && !p.arrived.accept(m.commandBase, m.commands) ||
		m.flags&flagHashes != 0 && !p.hashes.accept(m.hashFirst, m.hashes) ||
		m.flags&flagBulk != 0 && !p.bulkIn.accept(m.bulkSeq, m.bulk) {
		return false
	}
	p.noteDivergence()
	if m.flags&(flagCommands|flagHashes|flagBulk) != 0 {
		p.owesAck = true
	}
	return true
}
