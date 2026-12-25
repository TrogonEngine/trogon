package netcode

import "errors"

const (
	// MaxState is the largest state, in bytes.
	MaxState = MTU - headerSize - tagSize
	// StateWindow is how many states wait for RecvState.
	StateWindow = 64
)

// ErrStateSize means a state that is empty or larger than MaxState.
var ErrStateSize = errors.New("netcode: state is empty or too large")

// SendState sends b at once in a packet of its own. Unlike a command it is sent
// a single time: it can get lost, and it can arrive after a later one, but
// never twice. It has no pace either, so the caller limits how much it sends.
func (p *Peer) SendState(b []byte) error {
	if p.state != stateLive || p.counter >= maxCounter {
		return ErrNotConnected
	}
	if len(b) == 0 || len(b) > MaxState {
		return ErrStateSize
	}
	p.sealAs(kindState, b)
	return nil
}

// RecvState returns the next state that arrived, in the order of arrival. The
// bytes are valid until the next Poll.
func (p *Peer) RecvState() (b []byte, ok bool) { return p.states.take() }

// stateQueue is a ring of states that have arrived.
type stateQueue struct {
	slots       [][MaxState]byte // StateWindow of them, once a state arrives
	sizes       [StateWindow]uint16
	first, size int
}

func (q *stateQueue) push(b []byte) {
	if q.slots == nil {
		q.slots = make([][MaxState]byte, StateWindow)
	}
	if q.size == StateWindow { // the oldest is worth the least
		q.first = (q.first + 1) % StateWindow
		q.size--
	}
	i := (q.first + q.size) % StateWindow
	q.sizes[i] = uint16(copy(q.slots[i][:], b))
	q.size++
}

func (q *stateQueue) take() ([]byte, bool) {
	if q.size == 0 {
		return nil, false
	}
	i := q.first
	q.first = (q.first + 1) % StateWindow
	q.size--
	return q.slots[i][:q.sizes[i]], true
}
