// Package traverse connects players behind NATs: an introducer tells each
// player the address its NAT shows to the internet and introduces two players
// to each other, who then open a way through their NATs by sending to each
// other at the same time (UDP hole punching). Where that fails, as between
// two NATs that map every destination to another port, the introducer relays
// their datagrams.
//
// A [Client] and a [Server] are both a [netcode.Transport] over another one,
// such as [netcode.UDP]. A session does not notice them: it dials a player at
// the address [Client.Peer] returns, and its datagrams take the way that
// works. The server passes on what is no traffic of its own, so a dedicated
// game server can share its socket with an introducer.
//
// Like the rest of the netcode, both read no clock and start no goroutines:
// the caller passes the time. Only the expiry of a [Token] is in wall time.
//
// # Rooms and tokens
//
// The introducer serves rooms. Whoever runs it holds a secret and hands out a
// [Token] for a room, for instance with an invitation; [IssueToken] makes one.
// A client registers with its token and its netcode identity. Only members of
// the same room see each other, are introduced to each other, and relay to
// each other. A token is a bearer credential: who holds it may join the room
// until it expires. The netcode handshake still decides who plays.
//
// # What the server protects against
//
//   - Spoofed registrations: a client has to return a cookie, an HMAC over
//     its address, before it is a member.
//   - Amplification: to an address that has not returned a cookie, no answer
//     is larger than the datagram it answers.
//   - Floods: every address has a budget of control datagrams a second, and
//     every member one of relayed bytes. Rooms and members are bounded, and
//     members that fall silent expire.
//   - An open relay: relaying is off unless [ServerConfig].Relay is set, and
//     then only between members of one room.
//
// It does not encrypt the control datagrams: an observer sees tokens, keys
// and addresses, and can use a token it saw until it expires. Game datagrams
// are the netcode's, encrypted end to end, through the relay too.
package traverse

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/trogonengine/trogon/network/netcode"
)

// The first byte of a control datagram. The netcode's kinds are 1 to 5.
const (
	ctlRegister   = 0xa0 + iota // client to server
	ctlChallenge                // server to client: return this cookie
	ctlRegistered               // server to client: the client's address
	ctlMembers                  // server to client: the room
	ctlIntroduce                // client to server: introduce me to a member
	ctlPunch                    // server to client: a member wants to talk
	ctlProbe                    // client to client
	ctlRelay                    // client to server: pass this on
	ctlRelayed                  // server to client: passed on
	ctlLast       = ctlRelayed
)

func control(b []byte) bool { return len(b) > 0 && b[0] >= ctlRegister && b[0] <= ctlLast }

const (
	keySize    = len(netcode.PublicKey{})
	addrSize   = 18
	cookieSize = 16
	macSize    = 16
	// RoomSize is the length of a room's name.
	RoomSize = 16
	// TokenSize is the length of a Token.
	TokenSize = RoomSize + 8 + macSize

	registerSize   = 1 + 8 + 8 + cookieSize + TokenSize + keySize
	challengeSize  = 1 + 8 + 8 + cookieSize
	registeredSize = 1 + 8 + addrSize + 4
	memberSize     = keySize + addrSize + 4
	punchSize      = 1 + memberSize
	probeSize      = 1 + keySize
	relayHead      = 1 + 4

	// MaxMembers is the most members a room may have. A list of them fits
	// one datagram.
	MaxMembers = 16
)

// Room names a group of players who may find each other.
type Room [RoomSize]byte

// Token admits a client to a room until it expires.
type Token [TokenSize]byte

// IssueToken makes a token for a room under the server's secret.
func IssueToken(secret []byte, room Room, expires time.Time) (Token, error) {
	if len(secret) < minSecret {
		return Token{}, fmt.Errorf("traverse: a secret of %d bytes, want %d or more", len(secret), minSecret)
	}
	var t Token
	copy(t[:], room[:])
	binary.BigEndian.PutUint64(t[RoomSize:], uint64(expires.Unix()))
	copy(t[RoomSize+8:], tokenMAC(secret, t[:RoomSize+8]))
	return t, nil
}

const minSecret = 16

func tokenMAC(secret, b []byte) []byte {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte("trogon traverse token"))
	m.Write(b)
	return m.Sum(nil)[:macSize]
}

// check returns the token's room if it is good at the time.
func (t Token) check(secret []byte, now time.Time) (Room, error) {
	if !hmac.Equal(t[RoomSize+8:], tokenMAC(secret, t[:RoomSize+8])) {
		return Room{}, errors.New("traverse: forged token")
	}
	if int64(binary.BigEndian.Uint64(t[RoomSize:])) < now.Unix() {
		return Room{}, errors.New("traverse: expired token")
	}
	return Room(t[:RoomSize]), nil
}

func appendAddr(b []byte, a netip.AddrPort) []byte {
	ip := a.Addr().As16()
	return binary.BigEndian.AppendUint16(append(b, ip[:]...), a.Port())
}

func readAddr(b []byte) netip.AddrPort {
	return netip.AddrPortFrom(netip.AddrFrom16([16]byte(b)).Unmap(), binary.BigEndian.Uint16(b[16:]))
}

// Member is another client in the room.
type Member struct {
	Key  netcode.PublicKey
	Addr netip.AddrPort // as the introducer sees it
	id   uint32
}

func (m Member) appendTo(b []byte) []byte {
	b = appendAddr(append(b, m.Key[:]...), m.Addr)
	return binary.BigEndian.AppendUint32(b, m.id)
}

func readMember(b []byte) Member {
	return Member{Key: netcode.PublicKey(b[:keySize]), Addr: readAddr(b[keySize:]), id: binary.BigEndian.Uint32(b[keySize+addrSize:])}
}

// bucket is a budget that refills at rate a second, up to burst.
type bucket struct {
	tokens float64
	at     time.Duration
}

func (k *bucket) take(now time.Duration, n, rate, burst float64) bool {
	if now > k.at {
		k.tokens = min(burst, k.tokens+rate*(now-k.at).Seconds())
		k.at = now
	}
	if k.tokens < n {
		return false
	}
	k.tokens -= n
	return true
}
