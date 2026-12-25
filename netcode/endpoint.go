package netcode

import (
	"bytes"
	"cmp"
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/netip"
	"slices"
	"time"
)

const (
	// DefaultMaxPeers is Config.MaxPeers when it is 0.
	DefaultMaxPeers = 16
	// maxMaxPeers keeps the linear searches over peers cheap.
	maxMaxPeers = 256

	// DefaultTimeout is Config.Timeout when it is 0.
	DefaultTimeout = 10 * time.Second

	maxProtocol = 255

	// cookieLife is how long a cookie is good. A dialer uses one for
	// initPatience at most.
	cookieLife = 10 * time.Second

	// datagramsPerPoll bounds the work of one Poll. The transport keeps or
	// drops the rest.
	datagramsPerPoll = 1024
	// handshakesPerPoll bounds the public key operations of one Poll: this
	// many initiations and as many responses, about 0.1 ms each.
	handshakesPerPoll = 8

	// usedPerPeer is how many used cookies are remembered for each place in
	// MaxPeers, 40 bytes each.
	usedPerPeer = 4
)

// Config describes an Endpoint.
type Config struct {
	// Key is this peer's identity. Required.
	Key PrivateKey
	// Secret, if set, must be the same on both sides.
	Secret Secret
	// Protocol names the game and its build, at most 255 bytes. Peers with
	// different ones cannot connect.
	Protocol string
	// Authorize decides who may connect to this endpoint. It is called
	// before the peer has proved to hold the key, so it must not change
	// anything. Nil refuses everyone; the endpoint can still Dial.
	Authorize func(PublicKey) bool
	// MaxPeers limits the sessions, dialed ones included. 0 means
	// DefaultMaxPeers, the most is 256.
	MaxPeers int
	// BulkRate limits the bulk channel of each peer, in bytes a second. 0
	// means 2 MiB.
	BulkRate int
	// Timeout ends a session in which nothing was heard for so long, and a
	// handshake that takes longer. 0 means DefaultTimeout.
	Timeout time.Duration
}

// EndpointStats counts datagrams. All but Sent and Received were dropped.
type EndpointStats struct {
	Sent, Received uint64 // Received counts authenticated data packets

	SendErrors uint64 // the transport returned an error

	Malformed    uint64 // no datagram of this protocol, or contents no correct peer sends
	Unknown      uint64 // data for no session, or not from the session's address
	Replayed     uint64 // counter seen before, or too old to tell
	Forged       uint64 // did not authenticate
	BadCookie    uint64 // initiation with an expired, foreign or used cookie
	BadHandshake uint64 // handshake message that does not authenticate
	Refused      uint64 // identity not authorized, or no place left
	Throttled    uint64 // handshake messages over the limit of one Poll
}

// Endpoint holds the sessions of one transport address.
//
// Once a frame, call Poll, take events and commands, simulate, queue the new
// commands, and call Flush. An Endpoint is not safe for concurrent use and
// starts no goroutines.
type Endpoint struct {
	transport Transport
	key       *ecdh.PrivateKey
	public    PublicKey
	secret    Secret
	protocol  string
	authorize func(PublicKey) bool
	maxPeers  int
	bulkRate  int
	timeout   time.Duration
	random    io.Reader

	now         time.Duration
	peers       []*Peer // in order of creation; ended ones until announced
	index       map[uint32]*Peer
	initiations int // read in this Poll
	responses   int // read in this Poll
	stats       EndpointStats

	cookies  hash.Hash    // HMAC under a random key only this endpoint knows
	issued   uint64       // stamp of the last cookie
	used     []usedCookie // of fixed capacity
	usedUpTo uint64       // every cookie up to this stamp counts as used
	scratch  [64]byte
	mac      [sha256.Size]byte
	rx       [MTU]byte
	tx       [MTU]byte
	plain    [MTU]byte // decrypted from rx
	draft    [MTU]byte // to be encrypted into tx
	decoded  payload
	greeting [challengeSize]byte
}

// usedCookie is the newest cookie an identity has used. An initiation with
// that cookie or an older one is a copy, or was overtaken by a newer one.
type usedCookie struct {
	key   PublicKey
	stamp uint64
}

// NewEndpoint returns an endpoint without sessions. The transport stays the
// caller's to close.
func NewEndpoint(transport Transport, config Config) (*Endpoint, error) {
	return newEndpoint(transport, config, rand.Reader)
}

func newEndpoint(transport Transport, config Config, random io.Reader) (*Endpoint, error) {
	if transport == nil {
		return nil, errors.New("netcode: no transport")
	}
	if config.Key.get == nil {
		return nil, errors.New("netcode: config has no Key")
	}
	if len(config.Protocol) > maxProtocol {
		return nil, fmt.Errorf("netcode: config Protocol has %d bytes, the limit is %d", len(config.Protocol), maxProtocol)
	}
	if config.MaxPeers < 0 || config.MaxPeers > maxMaxPeers {
		return nil, fmt.Errorf("netcode: config MaxPeers is %d, want 0 to %d", config.MaxPeers, maxMaxPeers)
	}
	if config.BulkRate < 0 {
		return nil, fmt.Errorf("netcode: config BulkRate is %d, want 0 or more", config.BulkRate)
	}
	if config.Timeout < 0 {
		return nil, fmt.Errorf("netcode: config Timeout is %v, want 0 or more", config.Timeout)
	}
	maxPeers := cmp.Or(config.MaxPeers, DefaultMaxPeers)
	return &Endpoint{
		transport: transport,
		key:       config.Key.ecdh(),
		public:    config.Key.Public(),
		secret:    config.Secret,
		protocol:  config.Protocol,
		authorize: config.Authorize,
		maxPeers:  maxPeers,
		// Beyond this no pacing is left, and the token arithmetic stays far
		// from overflow.
		bulkRate: min(cmp.Or(config.BulkRate, defaultBulkRate), 1<<30),
		timeout:  cmp.Or(config.Timeout, DefaultTimeout),
		random:   random,
		index:    map[uint32]*Peer{},
		cookies:  hmac.New(sha256.New, randomKey(random)),
		used:     make([]usedCookie, 0, usedPerPeer*maxPeers),
	}, nil
}

// String names the endpoint by its public key.
func (e *Endpoint) String() string { return fmt.Sprintf("netcode.Endpoint(%x)", e.public[:4]) }

// Format keeps fmt from walking into the endpoint's keys.
func (e *Endpoint) Format(s fmt.State, _ rune) { io.WriteString(s, e.String()) }

// PublicKey returns this endpoint's local identity.
func (e *Endpoint) PublicKey() PublicKey { return e.public }

// Stats returns the counters.
func (e *Endpoint) Stats() EndpointStats { return e.stats }

// ErrExists means this endpoint already has a session with the identity or is
// dialing it.
var ErrExists = errors.New("netcode: already a session with this identity")

// Dial starts a session with the peer that has identity key, at address. It
// comes up after two round trips; NextEvent tells. The other side has to
// authorize this one. If both authorize each other, both may dial at the same
// time, and it is enough that one of them gets through: if the other side's
// attempt connects, this one ends with ErrReplaced.
func (e *Endpoint) Dial(now time.Duration, address netip.AddrPort, key PublicKey) (*Peer, error) {
	e.advance(now)
	address = unmap(address)
	if !address.IsValid() || address.Port() == 0 {
		return nil, fmt.Errorf("netcode: cannot dial %v", address)
	}
	if key == e.public {
		return nil, errors.New("netcode: cannot dial this endpoint's own identity")
	}
	remote, err := parsePublic(key[:])
	if err != nil {
		return nil, fmt.Errorf("netcode: cannot dial %v: %w", key, err)
	}
	for _, p := range e.peers {
		// A session the other side asked for does not count before it is
		// confirmed: it may never be.
		if p.key == key && (p.dialing() || p.state == stateLive) {
			return nil, ErrExists
		}
	}
	if !e.room(key) {
		return nil, fmt.Errorf("netcode: already %d peers", e.maxPeers)
	}
	p := e.add(address, key)
	p.hs.rs = remote
	p.lastAttempt = e.now - retryInterval
	e.read(p.nonce[:])
	return p, nil
}

// EventKind says what happened to a session.
type EventKind uint8

const (
	// EventConnected: the session is up and the peer has proved its identity.
	EventConnected EventKind = iota + 1
	// EventDiverged: the peer reported a different state hash. Peer.Diverged
	// has the first tick. It comes at most once for a session.
	EventDiverged
	// EventClosed: the session ended or never came up. Err says why.
	EventClosed
)

// String returns the name of the kind.
func (k EventKind) String() string {
	switch k {
	case EventConnected:
		return "connected"
	case EventDiverged:
		return "diverged"
	case EventClosed:
		return "closed"
	}
	return fmt.Sprintf("EventKind(%d)", uint8(k))
}

// Event is a change of one session.
type Event struct {
	Kind EventKind
	Peer *Peer
	Err  error // for EventClosed
}

// NextEvent returns the next event, until ok is false. A session that ended
// keeps its memory until its event was taken, so take them every frame.
func (e *Endpoint) NextEvent() (event Event, ok bool) {
	for i, p := range e.peers {
		switch {
		case p.announceUp:
			p.announceUp = false
			return Event{Kind: EventConnected, Peer: p}, true
		case p.announceDiverged:
			p.announceDiverged = false
			return Event{Kind: EventDiverged, Peer: p}, true
		case p.announceDown:
			p.announceDown = false
			e.peers = slices.Delete(e.peers, i, i+1)
			return Event{Kind: EventClosed, Peer: p, Err: p.err}, true
		}
	}
	return Event{}, false
}

// Close closes every session.
func (e *Endpoint) Close() {
	for _, p := range slices.Clone(e.peers) {
		p.Close()
	}
}

// Poll takes what has arrived by now and ends sessions that timed out. Time
// counts from any start the caller likes and never runs backwards: an
// earlier now counts as the latest one.
func (e *Endpoint) Poll(now time.Duration) {
	e.advance(now)
	e.initiations, e.responses = 0, 0
	for range datagramsPerPoll {
		n, from, ok := e.transport.Receive(e.now, e.rx[:])
		if !ok {
			break
		}
		e.handle(unmap(from), e.rx[:n])
	}
	for i := 0; i < len(e.peers); {
		p := e.peers[i]
		p.expire()
		if i < len(e.peers) && e.peers[i] == p {
			i++
		}
	}
}

// Flush sends what is due at now. It is cheap to call without need.
func (e *Endpoint) Flush(now time.Duration) {
	e.advance(now)
	for _, p := range e.peers {
		p.flush()
	}
}

func (e *Endpoint) advance(now time.Duration) { e.now = max(e.now, now) }

func (e *Endpoint) read(b []byte) {
	if _, err := io.ReadFull(e.random, b); err != nil {
		panic(errors.Join(errors.New("netcode: no randomness"), err))
	}
}

func (e *Endpoint) ephemeral() *ecdh.PrivateKey {
	k, err := ecdh.X25519().NewPrivateKey(randomKey(e.random))
	if err != nil {
		panic(err) // any 32 bytes are an X25519 key
	}
	return k
}

func (e *Endpoint) send(to netip.AddrPort, b []byte) {
	if err := e.transport.Send(e.now, to, b); err != nil {
		e.stats.SendErrors++
		return
	}
	e.stats.Sent++
}

// pending returns the session with key that was answered but not confirmed.
// There is at most one.
func (e *Endpoint) pending(key PublicKey) *Peer {
	for _, p := range e.peers {
		if p.key == key && p.state == statePending {
			return p
		}
	}
	return nil
}

// room reports whether a session with key may be added. MaxPeers limits the
// identities: one that has a session may set up another, which will replace
// it. The second limit counts ended sessions too, for a caller that takes no
// events.
func (e *Endpoint) room(key PublicKey) bool {
	others := 0
	for _, p := range e.peers {
		if p.key == key || p.state == stateClosed {
			continue
		}
		// Beside a pending session there may be a live one or a dial, and
		// those never come together.
		if p.state != statePending || !slices.ContainsFunc(e.peers, func(q *Peer) bool {
			return q.key == p.key && (q.dialing() || q.state == stateLive)
		}) {
			others++
		}
	}
	return others < e.maxPeers && len(e.peers) < 2*e.maxPeers
}

// use records that key has used the cookie with stamp. False means it used
// that one or a newer one before. Memory is fixed: when it is full the oldest
// cookie is forgotten, and every cookie as old as that counts as used.
func (e *Endpoint) use(key PublicKey, stamp uint64) bool {
	if stamp <= e.usedUpTo {
		return false
	}
	oldest := 0
	for i := range e.used {
		if u := &e.used[i]; u.key == key {
			if stamp <= u.stamp {
				return false
			}
			u.stamp = stamp
			return true
		}
		if e.used[i].stamp < e.used[oldest].stamp {
			oldest = i
		}
	}
	if len(e.used) < cap(e.used) {
		e.used = append(e.used, usedCookie{key, stamp})
		return true
	}
	if stamp < e.used[oldest].stamp {
		return false // this one would be the oldest
	}
	e.usedUpTo = e.used[oldest].stamp
	e.used[oldest] = usedCookie{key, stamp}
	return true
}

// add creates a session with a random index no other one has.
func (e *Endpoint) add(address netip.AddrPort, key PublicKey) *Peer {
	p := &Peer{end: e, key: key, addr: address, created: e.now, sessionKeys: new(sessionKeys)}
	for p.localIndex == 0 || e.index[p.localIndex] != nil {
		var b [4]byte
		e.read(b[:])
		p.localIndex = binary.BigEndian.Uint32(b[:])
	}
	e.index[p.localIndex] = p
	e.peers = append(e.peers, p)
	return p
}

// forget drops a closed session from the index, and altogether unless its
// end has to be announced.
func (e *Endpoint) forget(p *Peer) {
	delete(e.index, p.localIndex)
	if !p.announceDown {
		e.peers = slices.DeleteFunc(e.peers, func(q *Peer) bool { return q == p })
	}
}

// confirm makes a pending session live: the peer has used its keys, so it is
// no replay. Older sessions with the same identity end.
func (e *Endpoint) confirm(p *Peer) {
	for _, q := range slices.Clone(e.peers) {
		if q != p && q.key == p.key {
			q.shut(ErrReplaced)
		}
	}
	p.state = stateLive
	p.announceUp = true
}

func (e *Endpoint) handle(from netip.AddrPort, b []byte) {
	if len(b) == 0 {
		e.stats.Malformed++
		return
	}
	switch kind := b[0]; {
	case kind == kindHello && len(b) == helloSize && b[1] == wireVersion:
		e.onHello(from, b)
	case kind == kindChallenge && len(b) == challengeSize:
		e.onChallenge(from, b)
	case kind == kindInitiation && len(b) == initiationSize:
		e.onInitiation(from, b)
	case kind == kindResponse && len(b) == responseSize:
		e.onResponse(from, b)
	case kind == kindData && len(b) >= minDataSize, (kind == kindState || kind == kindVoice) && len(b) >= minStateSize:
		p := e.index[binary.BigEndian.Uint32(b[1:])]
		if p == nil || p.addr != from || p.state != stateLive && p.state != statePending {
			e.stats.Unknown++
			return
		}
		p.receive(b)
	default:
		e.stats.Malformed++
	}
}

// cookie authenticates nonce and stamp for one address.
func (e *Endpoint) cookie(from netip.AddrPort, nonceStamp []byte) []byte {
	b := append(e.scratch[:0], nonceStamp...)
	ip := from.Addr().As16()
	b = append(b, ip[:]...)
	b = binary.BigEndian.AppendUint16(b, from.Port())
	e.cookies.Reset()
	e.cookies.Write(b)
	return e.cookies.Sum(e.mac[:0])[:16]
}

// onHello answers with a cookie and keeps nothing about the sender. The stamp
// is the time in nanoseconds, moved on where needed so that no two cookies
// have the same one.
func (e *Endpoint) onHello(from netip.AddrPort, b []byte) {
	if e.authorize == nil {
		e.stats.Refused++
		return
	}
	e.issued = max(e.issued+1, uint64(e.now))
	out := append(e.greeting[:0], kindChallenge)
	out = append(out, b[2:10]...)
	out = binary.BigEndian.AppendUint64(out, e.issued)
	out = append(out, e.cookie(from, out[1:17])...)
	e.send(from, out)
}

// prologue is what both sides must agree on before the first key: this
// package's version, the cookie and the application's protocol. With the
// cookie in it, an initiation is worth nothing from another address, after the
// cookie has expired, or after a newer one.
func (e *Endpoint) prologue(cookie []byte) []byte {
	b := append([]byte("trogon netcode "), wireVersion)
	b = append(b, cookie...)
	return append(b, e.protocol...)
}

func (p *Peer) dialing() bool { return p.state == stateHello || p.state == stateInit }

// When two sides dial each other, both must end up with the same session. The
// side with the smaller key decides. Its own attempt has precedence for
// initPatience, counted from its first initiation: until then it does not
// answer the other's (precedes). If it does answer, its own attempt waits as
// long for the answer to be confirmed (yields). The other side always
// answers, goes on dialing, and takes whichever session comes up.

// precedes reports whether this attempt of ours stands against an initiation
// from the peer. A dial that has no cookie yet does not: it may never get one.
func (p *Peer) precedes() bool {
	return p.tried && (p.state == stateInit || p.state == stateLive) &&
		p.end.public.less(p.key) && p.end.now-p.triedAt < initPatience
}

// yields reports whether this dial waits for a session we answered.
func (p *Peer) yields() bool {
	q := p.end.pending(p.key)
	return q != nil && p.end.public.less(p.key) && p.end.now-q.created < initPatience
}

// restart takes a dial back to asking for a cookie. A response to the
// initiation already sent is void from here on.
func (p *Peer) restart() {
	p.state = stateHello
	p.end.read(p.nonce[:])
}

// dial sends the current handshake message again when it is time.
func (p *Peer) dial() {
	now := p.end.now
	if now-p.lastAttempt < retryInterval || p.yields() {
		return
	}
	p.lastAttempt = now
	if p.state == stateInit && now-p.initSince >= initPatience {
		// The cookie may have expired, or the host started again.
		p.restart()
	}
	if p.state == stateInit {
		p.end.send(p.addr, p.initiation[:])
		return
	}
	b := append(p.end.tx[:0], kindHello, wireVersion)
	b = append(b, p.nonce[:]...)
	clear(p.end.tx[len(b):helloSize])
	p.end.send(p.addr, p.end.tx[:helloSize])
}

// onChallenge continues a dial. The nonce is random, so only who saw the
// hello can answer it.
func (e *Endpoint) onChallenge(from netip.AddrPort, b []byte) {
	for _, p := range e.peers {
		if p.state != stateHello || p.addr != from || !bytes.Equal(p.nonce[:], b[1:9]) {
			continue
		}
		if p.yields() {
			return
		}
		cookie := b[1 : 1+cookieSize]
		var index [noisePayload]byte
		binary.BigEndian.PutUint32(index[:], p.localIndex)
		psk := e.secret.key()
		hs, msg, err := writeInitiation(e.prologue(cookie), e.key, e.ephemeral(), p.hs.rs, &psk, index[:])
		if err != nil {
			e.stats.BadHandshake++ // the key we were told to dial is no real key
			p.shut(ErrHandshake)
			return
		}
		p.hs = hs
		p.initiation[0] = kindInitiation
		copy(p.initiation[1:], cookie)
		copy(p.initiation[1+cookieSize:], msg)
		p.state, p.initSince, p.lastAttempt = stateInit, e.now, e.now
		if !p.tried {
			p.tried, p.triedAt = true, e.now
		}
		if q := e.pending(p.key); q != nil && e.public.less(p.key) {
			q.shut(ErrReplaced) // it had its time, now it is our turn
		}
		e.send(p.addr, p.initiation[:])
		return
	}
	e.stats.Unknown++
}

// onInitiation answers a peer that wants a session. Nothing is kept before
// the peer has shown a cookie, an authorized identity and the secret.
func (e *Endpoint) onInitiation(from netip.AddrPort, b []byte) {
	if e.authorize == nil {
		e.stats.Refused++
		return
	}
	cookie, msg := b[1:1+cookieSize], b[1+cookieSize:]
	stamp := binary.BigEndian.Uint64(cookie[8:])
	if stamp > e.issued || stamp+uint64(cookieLife) < uint64(e.now) || !hmac.Equal(e.cookie(from, cookie[:16]), cookie[16:]) {
		e.stats.BadCookie++
		return
	}
	for _, p := range e.peers {
		if p.addr == from && (p.state == statePending || p.state == stateLive) && bytes.Equal(p.initiation[1+cookieSize:], msg) {
			// Sent again because our answer was lost, or is still under way.
			if p.state == statePending {
				e.send(from, p.response[:])
			}
			return
		}
	}
	if e.initiations >= handshakesPerPoll {
		e.stats.Throttled++
		return
	}
	e.initiations++
	psk := e.secret.key()
	hs, payload, err := readInitiation(e.prologue(cookie), e.key, &psk, msg, func(key PublicKey) bool {
		return key != e.public && e.authorize(key)
	})
	if err != nil || len(payload) != noisePayload {
		if errors.Is(err, errRefused) {
			e.stats.Refused++
		} else {
			e.stats.BadHandshake++
		}
		return
	}
	key := PublicKey(hs.rs.Bytes())
	for _, p := range e.peers {
		if p.key == key && p.precedes() {
			return // the peer will answer ours
		}
	}
	// An authenticated retry replaces an unannounced pending session
	// in place. Its slot is freed below, only after accepting the stamp.
	if e.pending(key) == nil && !e.room(key) {
		e.stats.Refused++
		return
	}
	if !e.use(key, stamp) {
		e.stats.BadCookie++
		return
	}
	if q := e.pending(key); q != nil {
		q.shut(ErrReplaced) // its dialer has started over
	}
	for _, p := range e.peers {
		if p.key == key && p.state == stateInit && e.public.less(key) {
			p.restart()
		}
	}
	var index [noisePayload]byte
	p := e.add(from, key)
	p.state = statePending
	binary.BigEndian.PutUint32(index[:], p.localIndex)
	answer, err := hs.writeResponse(e.ephemeral(), index[:])
	if err != nil {
		e.stats.BadHandshake++
		p.shut(ErrHandshake)
		return
	}
	p.remoteIndex = binary.BigEndian.Uint32(payload)
	copy(p.initiation[:], b)
	p.response[0] = kindResponse
	binary.BigEndian.PutUint32(p.response[1:], p.remoteIndex)
	copy(p.response[5:], answer)
	in, send := hs.split()
	p.start(send, in, e.now)
	e.send(from, p.response[:])
}

// onResponse finishes a dial.
func (e *Endpoint) onResponse(from netip.AddrPort, b []byte) {
	p := e.index[binary.BigEndian.Uint32(b[1:])]
	if p == nil || p.addr != from || p.state != stateInit {
		e.stats.Unknown++
		return
	}
	if e.responses >= handshakesPerPoll {
		e.stats.Throttled++ // the real one is sent again when we ask again
		return
	}
	e.responses++
	hs := p.hs // a forged answer must not spoil the real one
	payload, err := hs.readResponse(b[5:])
	if err != nil || len(payload) != noisePayload {
		e.stats.BadHandshake++
		return
	}
	if q := e.pending(p.key); q != nil {
		q.shut(ErrReplaced) // the peer chose this session by answering
	}
	p.remoteIndex = binary.BigEndian.Uint32(payload)
	send, in := hs.split()
	p.start(send, in, e.now)
	p.state = stateLive
	p.announceUp = true
	p.sendCore(false) // the other side waits for proof that we are no replay
}

// expire ends the session or the handshake when its time is over.
func (p *Peer) expire() {
	now := p.end.now
	switch {
	case p.state == stateLive && now-p.lastHeard >= p.end.timeout:
		p.shut(ErrTimeout)
	case p.state < stateLive && now-p.created >= p.end.timeout:
		p.shut(ErrHandshake)
	}
}

func unmap(a netip.AddrPort) netip.AddrPort {
	return netip.AddrPortFrom(a.Addr().Unmap(), a.Port())
}
