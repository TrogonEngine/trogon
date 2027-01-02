package online

import (
	"encoding/binary"
	"errors"
)

// Match holds game-defined compatibility IDs. They are public labels and
// must never be used as credentials. A mismatch rejects the join before
// transmitting a snapshot or accepting any player commands.
type Match struct {
	Build   uint64
	Rules   uint64
	Content uint64
}

var (
	ErrMatchMismatch = errors.New("online: game build, rules or content differ from the host")
	ErrJoinDenied    = errors.New("online: the host denied this player slot")
)

// Why the host rejects a guest, in a rejection.
const (
	expired uint64 = iota + 1
	mismatch
	denied
	forked
	other
)

func (m Match) appendTo(b []byte) []byte {
	b = binary.BigEndian.AppendUint64(b, m.Build)
	b = binary.BigEndian.AppendUint64(b, m.Rules)
	return binary.BigEndian.AppendUint64(b, m.Content)
}

func readMatch(b []byte) Match {
	return Match{binary.BigEndian.Uint64(b), binary.BigEndian.Uint64(b[8:]), binary.BigEndian.Uint64(b[16:])}
}
