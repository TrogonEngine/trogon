// Package netcode carries the commands of a lockstep simulation between
// peers over a link that loses, repeats, reorders, delays and damages
// datagrams. Every peer runs the same simulation and sends only its own
// commands, one for each tick.
//
// An [Endpoint] holds one [Peer] for every other player and talks through a
// [Transport]: [UDP], or a [Network] that simulates bad links from a seed. A
// session carries four things:
//
//   - Commands: one opaque blob for each tick, handed out once and in order.
//     Every packet repeats the commands the peer has not acknowledged, as far
//     as there is room, so a lost packet costs no round trip. Large commands
//     leave no room: they go again in packets of their own, once their
//     acknowledgement is overdue, and a second time anyway on a link that
//     loses packets.
//   - State hashes: the first tick after which two peers differ is named.
//   - The bulk channel: a reliable stream of bytes, for a checkpoint. It is
//     paced and leaves room for the commands.
//   - States: datagrams that are sent once and may get lost, for a server that
//     owns the world. Package replicate builds on them. Pieces of voice travel
//     the same way beside them, for package voice.
//
// The protocol reads no clock and starts no goroutines: the caller passes
// the time, and one Poll and one Flush a frame do all the work. Only UDP
// touches real time and sockets.
//
// A session joins two peers. More players connect each to each. This package
// does not relay, find addresses or cross NATs: package traverse does, as a
// Transport under the Endpoint.
//
// # Handshake
//
// The handshake is Noise_IKpsk1_25519_AESGCM_SHA256 from the Noise Protocol
// Framework, revision 34, with nothing added to the pattern:
//
//	<- s
//	...
//	-> e, es, s, ss, psk
//	<- e, ee, se
//
// The dialing side knows the other's public key beforehand, for instance from
// an invitation. Its own key travels encrypted. The pre-shared key is
// [Config].Secret, or zeros without one. Two messages come before it. The
// dialing side sends a hello, and the other returns a cookie: an HMAC over the
// sender's address, its nonce and a stamp, good for 10 seconds. The first Noise
// message must come with the cookie, which is also in the prologue together
// with [Config].Protocol. Until that message authenticates, the answering side
// stores nothing about the sender, and no answer is larger than the datagram it
// answers. It then keeps one pending session for the identity, which replaces
// an older session only when a packet under the new keys arrives.
//
// The stamp comes from the answering side and increases with every cookie. That
// side remembers the newest one each identity has used and refuses a first
// message with the same or an older one, so a copy does nothing. No clock or
// counter of the dialing side is involved: a player who starts again gets a
// newer cookie. If the answering side starts again, its cookies have a new key
// and the old ones are void. The memory is four stamps for each place in
// [Config].MaxPeers. When it is full the oldest is dropped, and cookies as old
// as that are refused for everyone, who then ask for new ones.
//
// Packets are AES-256-GCM under the two keys the handshake ends with, one for
// each direction. The nonce is the packet counter. It is sent in the clear,
// authenticated with the rest of the header, and never repeats. After
// [PacketsPerKey] packets both sides step to the next key with the Noise
// REKEY function.
//
// # What it protects against
//
// Someone who can read, change, hold back, repeat and invent datagrams cannot
// read commands, change them, pass as a peer, or make a peer take a packet
// twice. Recorded traffic stays secret if the identity keys leak later. The
// dialing side's identity is not visible, except to someone who has the other
// side's private key.
//
// It does not protect against:
//
//   - Traffic analysis. Sizes, times and addresses are visible, and the size
//     of a packet tells something about the commands in it.
//   - Denial of service by whoever controls the path or fills the line. A
//     flood from others costs one HMAC for each datagram. With an address of
//     their own they can also cause public key operations, for at most 8 first
//     messages and 8 answers in each Poll, which can keep new players out but
//     leaves running sessions alone.
//   - A peer that is authorized and hostile. It cannot crash this side or make
//     it use more memory, but it can send any commands and wrong hashes, and
//     stall the game by sending nothing. The game has to check commands.
//   - A stolen identity key. The thief can pass as its owner until Authorize
//     refuses the key.
//   - A processor without AES instructions, where Go's AES is not constant
//     in time. The standard library exports no ChaCha20-Poly1305.
//
// # Limits
//
// Every length and count from the wire is checked against these before it is
// used:
//
//   - [MTU], 1200 bytes: fits every IPv6 path without fragments.
//   - [MaxCommand], 1056 bytes for a tick, with a length of two bytes. A
//     packet has room for every acknowledgement, the largest command and two
//     hashes, so each packet carries at least one new command of any size.
//     Commands are never split across packets. When a large command leaves
//     no room for the other hashes, a packet of its own carries them.
//   - [CommandWindow], 128 ticks: two seconds at 60 ticks a second. Past it
//     SendCommand returns ErrWindowFull, because the simulation has to wait
//     for the peer anyway.
//   - [CommandBuffer], 64 KiB for the bytes of the commands under way in each
//     direction: the whole window up to 512 bytes a tick, 62 ticks of the
//     largest. A full buffer also makes SendCommand return ErrWindowFull,
//     and the receiver takes no command it has no room for until the
//     application has taken some.
//   - [HashWindow], 128 hashes, as many as there can be ticks under way. 24
//     fit one packet.
//   - [BulkWindow], 512 chunks of 1100 bytes for each direction. It caps the
//     bulk channel at 560 kB for each round trip, 2.8 MB/s at 200 ms.
//   - [MaxState], 1171 bytes for a state, and [StateWindow], 64 states that
//     wait to be taken. A new one then replaces the oldest. [MaxVoice], 512
//     bytes, is the same for a piece of voice.
//   - [ReplayWindow], 1024 packets: how late a packet may be.
//
// A Peer takes about 20 kB, up to [CommandBuffer] more for each direction of
// the commands as their size needs it, 75 kB once states arrive, 33 kB for voice, and 570 kB more for each direction of
// the bulk channel once it is used: under [MaxPeerMemory] in all. Sending and
// receiving packets allocates nothing, apart from the step to the next key
// and the command buffers growing.
package netcode

// MaxPeerMemory is an upper limit for the memory of one Peer, in bytes.
const MaxPeerMemory = 1420 << 10
